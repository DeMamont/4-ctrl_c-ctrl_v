package webapi

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// repositoryRules reads the rules.json this repository ships, the document the
// dashboard opens on. The schema has to describe exactly this file.
func repositoryRules(t *testing.T) map[string]any {
	t.Helper()
	moduleRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatalf("resolving module root: %v", err)
	}
	raw, err := os.ReadFile(filepath.Join(moduleRoot, "..", "rules.json"))
	if err != nil {
		t.Fatalf("reading rules.json: %v", err)
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("rules.json is not a JSON object: %v", err)
	}
	return doc
}

// leafPaths lists every scalar path in a document, so it can be compared with
// the paths a schema claims to cover.
func leafPaths(doc map[string]any, prefix string) []string {
	var out []string
	for key, value := range doc {
		path := key
		if prefix != "" {
			path = prefix + "." + key
		}
		if nested, ok := value.(map[string]any); ok {
			out = append(out, leafPaths(nested, path)...)
			continue
		}
		out = append(out, path)
	}
	sort.Strings(out)
	return out
}

// TestRulesSchemaCoversRepositoryRules keeps the catalogue honest: every knob
// rules.json sets is described, and every described knob reads back from this
// file as the shipped value. A new key in the file, or a default edited in the
// analyzer without editing the schema, fails here instead of in the browser.
func TestRulesSchemaCoversRepositoryRules(t *testing.T) {
	doc := repositoryRules(t)
	declared := make(map[string]RulesField, len(rulesSchema()))
	for _, field := range rulesSchema() {
		declared[field.Key] = field
	}

	for _, path := range leafPaths(doc, "") {
		if path == "version" {
			continue
		}
		if _, ok := declared[path]; !ok {
			t.Errorf("rules.json sets %q but no schema field describes it; add it to rulesSchema()", path)
		}
	}

	for _, field := range rulesSchema() {
		if field.Key == "thresholds.duplication.min_copies" {
			// A threshold with a floor, not a value this file carries.
			continue
		}
		shipped, ok := lookupRulePath(doc, field.Key)
		if !ok {
			t.Errorf("rules.json does not set %q, so the schema default cannot be pinned", field.Key)
			continue
		}
		if got := effectiveValue(doc, field); !jsonEqual(got, shipped) {
			t.Errorf("%s reads back as %v, but rules.json says %v", field.Key, got, shipped)
		}
	}
}

// TestRulesSchemaDefaultsMatchAnalyzer pins the numbers against the analyzer's
// DEFAULT_RULES_CONFIG, which is what a run with no overrides actually uses.
func TestRulesSchemaDefaultsMatchAnalyzer(t *testing.T) {
	defaults := defaultRulesDocument()
	want := map[string]any{
		"version":                           "1.0.0",
		"min_tokens_for_duplicate":          5,
		"max_allowed_branches":              4,
		"max_allowed_depth":                 3,
		"weights.DUPLICATE_BUSINESS_RULE":   30,
		"weights.HIGH_COMPLEXITY":           15,
		"weights.MAGIC_LITERAL":             8,
		"thresholds.medium":                 25,
		"thresholds.high":                   50,
		"thresholds.duplication.min_copies": 2,
		"safe_literals":                     defaultSafeLiterals,
	}
	for path, expected := range want {
		got, ok := lookupRulePath(defaults, path)
		if !ok {
			t.Errorf("defaultRulesDocument() has no %q", path)
			continue
		}
		if !jsonEqual(got, expected) {
			t.Errorf("%s defaults to %v, want %v", path, got, expected)
		}
	}
	if _, ok := lookupRulePath(defaults, ruleAliasPath); ok {
		t.Errorf("%s is a shortcut, not a default; emitting it would override the token floor", ruleAliasPath)
	}
}

// TestEffectiveRulesDocumentResolvesAliases covers the spellings the loader
// accepts: the deepest one wins, and the result is written under the canonical
// key so the guided editor never has to know about aliases.
func TestEffectiveRulesDocumentResolvesAliases(t *testing.T) {
	file := map[string]any{
		"max_allowed_depth": 3.0,
		"thresholds": map[string]any{
			"max_nesting_depth": 5.0,
			"duplication":       map[string]any{"min_lines": 30.0, "min_copies": 9.0},
		},
		"magic_numbers": map[string]any{"allow": []any{"2", 1000000000.0, "OK"}},
		"risk_levels":   map[string]any{"high": 65.0},
	}
	doc := effectiveRulesDocument(file)

	expects := map[string]any{
		// max_allowed_depth is listed before thresholds.max_nesting_depth in the
		// loader, so the nested spelling wins.
		"max_allowed_depth": 5,
		// 30 lines * 2 tokens per line overrides the token floor.
		"min_tokens_for_duplicate":          60,
		"thresholds.duplication.min_copies": 9,
		"thresholds.high":                   65,
	}
	for path, want := range expects {
		got, ok := lookupRulePath(doc, path)
		if !ok {
			t.Errorf("effective document has no %q", path)
			continue
		}
		if !jsonEqual(got, want) {
			t.Errorf("%s = %v, want %v", path, got, want)
		}
	}

	literals, ok := lookupRulePath(doc, "safe_literals")
	if !ok {
		t.Fatal("effective document has no safe_literals")
	}
	// The engine lower-cases and stringifies each literal before comparing.
	if got, want := literals, []string{"2", "1000000000", "ok"}; !jsonEqual(got, want) {
		t.Errorf("safe_literals = %v, want %v", got, want)
	}
	if _, ok := lookupRulePath(doc, "thresholds.max_nesting_depth"); ok {
		t.Error("effective document keeps an alias, so an edit could be overridden by it")
	}
}

// TestRulesEndpointServesSchemaAndEffective is what the editor relies on: the
// field catalogue, the defaults, and the merged document, together with the
// repository file it opened from.
func TestRulesEndpointServesSchemaAndEffective(t *testing.T) {
	server := testServer(t)
	rec := get(t, server.Handler(), "/api/rules")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
	}

	body := decode[struct {
		Exists          bool           `json:"exists"`
		Valid           bool           `json:"valid"`
		Content         map[string]any `json:"content"`
		DefaultDocument map[string]any `json:"default_document"`
		Effective       map[string]any `json:"effective"`
		Schema          []RulesField   `json:"schema"`
	}](t, rec)

	if !body.Exists || !body.Valid {
		t.Fatalf("exists = %v, valid = %v, want a parsed rules.json", body.Exists, body.Valid)
	}
	if len(body.Schema) == 0 {
		t.Fatal("schema is empty; the rules editor would have nothing to render")
	}
	for _, field := range body.Schema {
		if field.Key == "" || field.Label == "" || field.Kind == "" || field.Effect == "" {
			t.Errorf("incomplete schema field: %+v", field)
		}
		if len(field.Order) == 0 || field.Order[len(field.Order)-1] == "" {
			t.Errorf("%s has no accepted spellings", field.Key)
		}
		if field.Kind != "number" && field.Kind != "strings" {
			t.Errorf("%s has kind %q, want number or strings", field.Key, field.Kind)
		}
	}

	// The shipped file sets every schema default, so both documents must agree.
	if !jsonEqual(body.Effective, body.DefaultDocument) {
		t.Errorf("effective = %v, want the defaults for this checkout", body.Effective)
	}
	// The file is what the editor opens; the effective document is what a run
	// uses. For this checkout they carry the same numbers, so every value the
	// file sets must survive the resolution unchanged.
	for _, path := range leafPaths(body.Content, "") {
		if path == "version" {
			continue
		}
		if _, ok := lookupRulePath(body.Effective, path); !ok {
			t.Errorf("effective document lost %q from the repository file", path)
		}
	}
}

// TestRulesEndpointAbsentStillServesSchema keeps the editor usable in a checkout
// with no rules.json: it edits a document that becomes the file on Apply.
func TestRulesEndpointAbsentStillServesSchema(t *testing.T) {
	root := t.TempDir()
	server, err := New(Options{Workspace: root, RulesPath: "rules.json"})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	body := decode[struct {
		Schema          []RulesField   `json:"schema"`
		DefaultDocument map[string]any `json:"default_document"`
		Effective       map[string]any `json:"effective"`
	}](t, get(t, server.Handler(), "/api/rules"))
	if len(body.Schema) != len(rulesSchema()) {
		t.Errorf("schema has %d fields, want %d", len(body.Schema), len(rulesSchema()))
	}
	if !jsonEqual(body.Effective, body.DefaultDocument) {
		t.Error("effective rules without a file must be the analyzer defaults")
	}
}

// jsonEqual compares decoded JSON trees. Numbers arrive as float64, so the
// comparison normalises both sides through a marshal round-trip.
func jsonEqual(got, want any) bool {
	gotJSON, err := json.Marshal(got)
	if err != nil {
		return false
	}
	wantJSON, err := json.Marshal(want)
	if err != nil {
		return false
	}
	return strings.TrimSpace(string(gotJSON)) == strings.TrimSpace(string(wantJSON))
}
