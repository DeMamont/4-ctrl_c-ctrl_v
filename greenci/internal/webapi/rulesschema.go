package webapi

import (
	"strconv"
	"strings"
)

// This file is the server half of the dashboard's rules editor. It lists the
// knobs analyzer/main.py actually reads, the value each falls back to, and every
// spelling the loader accepts for it — so the UI can render real inputs with
// real defaults and write back a document the engine honours.
//
// It must stay in step with load_rules_config in analyzer/main.py and with
// DEFAULT_RULES_CONFIG in src/engine.py. TestRulesSchemaCoversRepositoryRules
// pins the defaults against the shipped rules.json.

// rulesVersion is the default `version`, echoed back as engine.rules_version.
const rulesVersion = "1.0.0"

// RulesField describes one knob of the rules document.
type RulesField struct {
	// Key is the canonical dot path. Edits are always written there, so the
	// document the dashboard applies is free of aliases.
	Key string `json:"key"`
	// Label is the short name shown next to the input.
	Label string `json:"label"`
	// Kind picks the input: "number" or "strings".
	Kind string `json:"kind"`
	// Default is the value the analyzer uses when every spelling is absent.
	Default any `json:"default"`
	// Min and Max bound the number input. The analyzer clamps Min itself, so a
	// smaller number typed here would not reach the engine.
	Min *int `json:"min,omitempty"`
	Max *int `json:"max,omitempty"`
	// Unit says what the number counts.
	Unit string `json:"unit,omitempty"`
	// Effect is what moving this value does to a report, in one sentence.
	Effect string `json:"effect"`
	// Advanced fields are real but rarely touched; the UI hides them behind a
	// disclosure so the knobs that matter stay readable.
	Advanced bool `json:"advanced,omitempty"`
	// Order lists every accepted spelling in the order load_rules_config
	// assigns them: the last one present in a document wins. Key is always in
	// here, so a document using an alias still reads back correctly.
	Order []string `json:"order"`
}

func bound(v int) *int { return &v }

// defaultSafeLiterals is the allow-list the analyzer ships with. The entries are
// strings because the engine lower-cases each literal before comparing it.
var defaultSafeLiterals = []string{`""`, `''`, "-1", "0", "1", "false", "none", "null", "true"}

// rulesSchema is the catalogue the dashboard renders. The Order of each field
// mirrors load_rules_config exactly, comment by comment.
func rulesSchema() []RulesField {
	return []RulesField{
		{
			Key:     "min_tokens_for_duplicate",
			Label:   "min tokens for a duplicate",
			Kind:    "number",
			Default: 5,
			Min:     bound(1),
			Unit:    "tokens",
			Effect:  "Expressions with fewer canonical AST tokens are skipped by duplicate detection. Raising it hides trivial one-liners such as x => x.id.",
			Order: []string{
				"min_tokens_for_duplicate",
				"thresholds.min_tokens_for_duplicate",
				"thresholds.duplication.min_lines",
			},
		},
		{
			Key:     "max_allowed_branches",
			Label:   "max branches per function",
			Kind:    "number",
			Default: 4,
			Min:     bound(1),
			Unit:    "branches",
			Effect:  "Decision points (if, else, loops, &&, ||, !) a function may hold before HIGH_COMPLEXITY is raised; every excess point adds the complexity weight.",
			Order:   []string{"max_allowed_branches", "thresholds.max_allowed_branches"},
		},
		{
			Key:     "max_allowed_depth",
			Label:   "max nesting depth",
			Kind:    "number",
			Default: 3,
			Min:     bound(1),
			Unit:    "levels",
			Effect:  "Deepest if/loop chain a function may reach. Lowering it turns ordinary handlers into deeply nested code.",
			Order: []string{
				"max_allowed_depth",
				"thresholds.max_nesting_depth",
				"thresholds.max_allowed_depth",
			},
		},
		{
			Key:     "safe_literals",
			Label:   "allowed literals",
			Kind:    "strings",
			Default: defaultSafeLiterals,
			Effect:  "Literals never reported as MAGIC_LITERAL. Matching is case-insensitive and stringified, so 0 and 1000000000 are literals while true and \"\" are not.",
			Order:   []string{"safe_literals", "magic_numbers.allow"},
		},
		{
			Key:     "weights.DUPLICATE_BUSINESS_RULE",
			Label:   "weight · duplicated rule",
			Kind:    "number",
			Default: 30,
			Min:     bound(0),
			Max:     bound(100),
			Unit:    "points",
			Effect:  "Score for a rule defined n times: round(w × (n−1)^1.3). At 30 that is 30 points for 2 copies, 74 for 3 and the 100 cap for 4.",
			Order:   []string{"weights.duplicated_business_rule", "weights.DUPLICATE_BUSINESS_RULE"},
		},
		{
			Key:     "weights.HIGH_COMPLEXITY",
			Label:   "weight · complexity",
			Kind:    "number",
			Default: 15,
			Min:     bound(0),
			Max:     bound(100),
			Unit:    "points",
			Effect:  "Points added per decision point above max_allowed_branches.",
			Order:   []string{"weights.deep_nesting", "weights.HIGH_COMPLEXITY"},
		},
		{
			Key:     "weights.MAGIC_LITERAL",
			Label:   "weight · magic literal",
			Kind:    "number",
			Default: 8,
			Min:     bound(0),
			Max:     bound(100),
			Unit:    "points",
			Effect:  "Points added per hardcoded literal inside a condition, comparison or arithmetic expression.",
			Order:   []string{"weights.magic_numbers", "weights.MAGIC_LITERAL"},
		},
		{
			Key:     "thresholds.medium",
			Label:   "MEDIUM from",
			Kind:    "number",
			Default: 25,
			Min:     bound(0),
			Max:     bound(100),
			Unit:    "score",
			Effect:  "A score at or above this is reported as MEDIUM.",
			Order:   []string{"thresholds.medium", "risk_levels.medium"},
		},
		{
			Key:     "thresholds.high",
			Label:   "HIGH from",
			Kind:    "number",
			Default: 50,
			Min:     bound(0),
			Max:     bound(100),
			Unit:    "score",
			Effect:  "A score at or above this is reported as HIGH — the level --fail-on high trips on.",
			Order:   []string{"thresholds.high", "risk_levels.high"},
		},
		{
			Key:      "thresholds.duplication.min_copies",
			Label:    "min copies of one rule",
			Kind:     "number",
			Default:  2,
			Min:      bound(2),
			Unit:     "copies",
			Advanced: true,
			Effect:   "How many definitions make a duplicate cluster. Two is the floor: a single definition is never a duplicate.",
			Order:    []string{"thresholds.duplication.min_copies"},
		},
	}
}

// ruleAliasPath is the one spelling that is a shortcut for another knob rather
// than a value of its own: min_lines is multiplied by two to become a token
// count. It is offered as its own field so an edit can clear it.
const ruleAliasPath = "thresholds.duplication.min_lines"

// ruleAliasField is that shortcut, kept out of rulesSchema so the guided editor
// never emits it: writing it would override whatever min tokens the user typed.
var ruleAliasField = RulesField{
	Key:      ruleAliasPath,
	Label:    "min lines of a duplicate",
	Kind:     "number",
	Default:  nil,
	Min:      bound(1),
	Unit:     "lines",
	Advanced: true,
	Effect:   "Shortcut that sets min tokens to twice this value (at least 3) and overrides the token floor. Absent until you set it.",
	Order:    []string{ruleAliasPath},
}

// advancedRulesSchema is rulesSchema plus the shortcut, for the UI's disclosure.
func advancedRulesSchema() []RulesField {
	return append(rulesSchema(), ruleAliasField)
}

func lookupRulePath(doc map[string]any, path string) (any, bool) {
	var current any = doc
	for _, part := range strings.Split(path, ".") {
		object, ok := current.(map[string]any)
		if !ok {
			return nil, false
		}
		current, ok = object[part]
		if !ok {
			return nil, false
		}
	}
	return current, true
}

// setRulePath writes value at a dot path, creating intermediate objects.
func setRulePath(doc map[string]any, path string, value any) {
	parts := strings.Split(path, ".")
	current := doc
	for _, part := range parts[:len(parts)-1] {
		next, ok := current[part].(map[string]any)
		if !ok {
			next = map[string]any{}
			current[part] = next
		}
		current = next
	}
	current[parts[len(parts)-1]] = value
}

// effectiveValue resolves one field the way load_rules_config would: every
// spelling is read in Order and the last one present wins, then the value is
// coerced to what the engine stores.
func effectiveValue(doc map[string]any, field RulesField) any {
	var value any
	found := false
	for _, path := range field.Order {
		raw, ok := lookupRulePath(doc, path)
		if !ok {
			continue
		}
		if path == ruleAliasPath {
			// The shortcut becomes a token count: 2 tokens per line, floor of 3.
			lines, ok := numberOf(raw)
			if !ok {
				continue
			}
			value, found = max(3, lines*2), true
			continue
		}
		value, found = raw, true
	}
	if !found {
		return field.Default
	}
	return normalise(field, value)
}

// normalise coerces a document value into the shape the field renders.
func normalise(field RulesField, raw any) any {
	if field.Kind == "strings" {
		// The engine lower-cases each entry, so the editor shows what it compares.
		values, ok := raw.([]any)
		if !ok {
			return field.Default
		}
		out := make([]string, 0, len(values))
		for _, value := range values {
			out = append(out, strings.ToLower(strings.TrimSpace(toString(value))))
		}
		return out
	}
	number, ok := numberOf(raw)
	if !ok {
		return field.Default
	}
	if field.Min != nil && number < *field.Min {
		return *field.Min
	}
	if field.Max != nil && number > *field.Max {
		return *field.Max
	}
	return number
}

// numberOf reads an integer out of a decoded JSON value. The loader calls int()
// on these directly, so a numeric string is accepted here as well.
func numberOf(raw any) (int, bool) {
	switch value := raw.(type) {
	case float64:
		return int(value), true
	case int:
		return value, true
	case string:
		parsed, err := strconv.Atoi(strings.TrimSpace(value))
		return parsed, err == nil
	}
	return 0, false
}

// toString stringifies a decoded JSON scalar the way Python's str() would for
// the literal forms an allow-list holds.
func toString(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(typed)
	case nil:
		return "none"
	}
	return ""
}

// defaultRulesDocument is the document the analyzer would use with no
// rules.json at all: the schema's defaults, laid out by dot path.
func defaultRulesDocument() map[string]any {
	doc := map[string]any{"version": rulesVersion}
	for _, field := range rulesSchema() {
		setRulePath(doc, field.Key, field.Default)
	}
	return doc
}

// effectiveRulesDocument is what a run observes: every field resolved through
// its aliases and written under the canonical key. Values a run cannot see —
// unknown keys, aliases, the min_lines shortcut — are dropped, because the UI
// rebuilds the document from these inputs.
func effectiveRulesDocument(file map[string]any) map[string]any {
	doc := map[string]any{"version": rulesVersion}
	if version, ok := file["version"]; ok {
		doc["version"] = version
	} else if version, ok := file["rules_version"]; ok {
		doc["version"] = version
	}
	for _, field := range rulesSchema() {
		setRulePath(doc, field.Key, effectiveValue(file, field))
	}
	return doc
}
