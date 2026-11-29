package greenci

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestNormalizeReportIsDeterministic(t *testing.T) {
	findings := []RawFinding{
		{
			RuleID: "DUPLICATE_LOGIC", Severity: "HIGH", Weight: 40, Message: "b",
			EntryPoints: []string{"portal", "api"},
			Location:    Location{File: "src/b.ts", StartLine: 10, EndLine: 10},
		},
		{
			RuleID: "DUPLICATE_LOGIC", Severity: "HIGH", Weight: 40, Message: "a",
			EntryPoints: []string{"api", "batch", "api"},
			Location:    Location{File: "src/a.ts", StartLine: 4, EndLine: 4},
			RelatedLocations: []Location{
				{File: "src/c.ts", StartLine: 7, EndLine: 7},
				{File: "src/b.ts", StartLine: 2, EndLine: 2},
			},
		},
	}

	var want string
	for i := 0; i < 10; i++ {
		// Shuffle the input order on every run: the output must not depend on it.
		shuffled := append([]RawFinding{}, findings...)
		if i%2 == 1 {
			shuffled[0], shuffled[1] = shuffled[1], shuffled[0]
		}

		reader, err := NewSnippetReader(t.TempDir())
		if err != nil {
			t.Fatalf("NewSnippetReader: %v", err)
		}
		report, _ := Build(reader, RawReport{RiskScore: 40, RiskLevel: "MEDIUM", Findings: shuffled},
			BuildOptions{DisplayTarget: ".", ContextLines: 1})

		data, err := ToJSON(report)
		if err != nil {
			t.Fatalf("ToJSON: %v", err)
		}
		sum := sha256.Sum256(data)
		got := hex.EncodeToString(sum[:])

		if i == 0 {
			want = got
			continue
		}
		if got != want {
			t.Fatalf("run %d hash %s differs from run 0 hash %s", i, got, want)
		}
	}
}

func TestSnippetBounds(t *testing.T) {
	dir := t.TempDir()
	writeFileT(t, dir, "src/one.go", "line1\nline2\nline3\n")

	reader, err := NewSnippetReader(dir)
	if err != nil {
		t.Fatalf("NewSnippetReader: %v", err)
	}

	cases := []struct {
		name      string
		loc       Location
		context   int
		wantFirst int
		wantLast  int
	}{
		{"start of file", Location{File: "src/one.go", StartLine: 1, EndLine: 1}, 1, 1, 2},
		{"end of file", Location{File: "src/one.go", StartLine: 3, EndLine: 3}, 1, 2, 3},
		{"line zero", Location{File: "src/one.go", StartLine: 0, EndLine: 0}, 0, 1, 1},
		{"past end", Location{File: "src/one.go", StartLine: 99, EndLine: 120}, 2, 1, 3},
		{"inverted range", Location{File: "src/one.go", StartLine: 3, EndLine: 1}, 0, 3, 3},
		{"no context", Location{File: "src/one.go", StartLine: 2, EndLine: 2}, 0, 2, 2},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			snippet, err := reader.Extract(tc.loc, tc.context)
			if err != nil {
				t.Fatalf("Extract: %v", err)
			}
			if len(snippet.Lines) == 0 {
				t.Fatal("expected lines, got none")
			}
			if got, want := snippet.Lines[0].Number, tc.wantFirst; got != want {
				t.Errorf("first line = %d, want %d", got, want)
			}
			if got, want := snippet.Lines[len(snippet.Lines)-1].Number, tc.wantLast; got != want {
				t.Errorf("last line = %d, want %d", got, want)
			}
			if snippet.Lines == nil {
				t.Error("Lines must be a non-nil slice so it never serialises as null")
			}
		})
	}
}

func TestSnippetReaderCachesFiles(t *testing.T) {
	dir := t.TempDir()
	writeFileT(t, dir, "src/cache.go", "a\nb\nc\n")

	reader, err := NewSnippetReader(dir)
	if err != nil {
		t.Fatalf("NewSnippetReader: %v", err)
	}

	first, err := reader.Extract(Location{File: "src/cache.go", StartLine: 2, EndLine: 2}, 0)
	if err != nil {
		t.Fatalf("Extract: %v", err)
	}

	// Overwrite the file; a cached reader must keep serving the original lines.
	writeFileT(t, dir, "src/cache.go", "z\nz\nz\n")
	second, err := reader.Extract(Location{File: "src/cache.go", StartLine: 2, EndLine: 2}, 0)
	if err != nil {
		t.Fatalf("Extract: %v", err)
	}

	if first.Lines[0].Content != second.Lines[0].Content {
		t.Errorf("file re-read despite cache: %q vs %q", first.Lines[0].Content, second.Lines[0].Content)
	}
}

func TestExtractRejectsPathOutsideTarget(t *testing.T) {
	reader, err := NewSnippetReader(t.TempDir())
	if err != nil {
		t.Fatalf("NewSnippetReader: %v", err)
	}
	if _, err := reader.Extract(Location{File: "../secret.txt", StartLine: 1, EndLine: 1}, 0); err == nil {
		t.Fatal("expected an error for a path outside the target directory")
	}
}

func TestJSONDoesNotEscapeHTML(t *testing.T) {
	reader, err := NewSnippetReader(t.TempDir())
	if err != nil {
		t.Fatalf("NewSnippetReader: %v", err)
	}

	report, warnings := Build(reader, RawReport{
		Findings: []RawFinding{{
			RuleID:       "RULE",
			BusinessRule: "o => o.ready && !o.hold",
			Location:     Location{File: "x.ts", StartLine: 1, EndLine: 1},
		}},
	}, BuildOptions{DisplayTarget: "."})
	if len(warnings) == 0 {
		t.Fatal("expected a warning for the unreadable evidence file")
	}

	data, err := ToJSON(report)
	if err != nil {
		t.Fatalf("ToJSON: %v", err)
	}

	jsonText := string(data)
	for _, forbidden := range []string{`\u003e`, `\u0026`} {
		if strings.Contains(jsonText, forbidden) {
			t.Errorf("JSON must not escape HTML: found %s in %s", forbidden, jsonText)
		}
	}
	if !strings.Contains(jsonText, "o => o.ready && !o.hold") {
		t.Error("business rule must be preserved verbatim in JSON")
	}

	// Empty collections must serialise as [] rather than null.
	var decoded FinalReport
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if !strings.Contains(jsonText, `"lines": []`) {
		t.Errorf("expected an empty array for missing snippets, got: %s", jsonText)
	}
}

func TestToSARIF(t *testing.T) {
	report := FinalReport{
		RiskScore: 84,
		RiskLevel: "HIGH",
		Findings: []FinalFinding{
			{
				RuleID: "RULE_FRAGMENTATION", Severity: "HIGH", Weight: 45,
				Message:         "dup",
				RuleDefinitions: 3,
				EntryPoints:     []string{"api", "portal"},
				Evidence:        EvidenceSnippet{File: `src\portal.ts`, StartLine: 0, EndLine: 0},
				RelatedLocations: []EvidenceSnippet{
					{File: "src/api.ts", StartLine: 4, EndLine: 5},
				},
			},
			{
				RuleID: "RULE_FRAGMENTATION", Severity: "HIGH", Weight: 45,
				Message:  "dup again",
				Evidence: EvidenceSnippet{File: "./src/batch.ts", StartLine: 2, EndLine: 2},
			},
		},
	}

	data, err := ToSARIF(report)
	if err != nil {
		t.Fatalf("ToSARIF: %v", err)
	}

	var log sarifLog
	if err := json.Unmarshal(data, &log); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}

	if log.Version != "2.1.0" {
		t.Errorf("version = %q, want 2.1.0", log.Version)
	}
	if len(log.Runs) != 1 {
		t.Fatalf("runs = %d, want 1", len(log.Runs))
	}

	run := log.Runs[0]
	if len(run.Results) != 2 {
		t.Fatalf("results = %d, want 2", len(run.Results))
	}
	if len(run.Tool.Driver.Rules) != 1 {
		t.Errorf("rules = %d, want 1 (deduplicated by rule id)", len(run.Tool.Driver.Rules))
	}
	if run.Results[0].RuleIndex != run.Results[1].RuleIndex {
		t.Error("both results must reference the same rule index")
	}

	first := run.Results[0].Locations[0].PhysicalLocation
	if first.ArtifactLocation.URI != "src/portal.ts" {
		t.Errorf("URI = %q, want src/portal.ts", first.ArtifactLocation.URI)
	}
	if first.Region.StartLine < 1 {
		t.Errorf("startLine = %d, want >= 1", first.Region.StartLine)
	}
	if run.Results[0].Level != "error" {
		t.Errorf("level = %q, want error", run.Results[0].Level)
	}
	if got := run.Results[1].Locations[0].PhysicalLocation.ArtifactLocation.URI; got != "src/batch.ts" {
		t.Errorf("URI = %q, want src/batch.ts", got)
	}
	if len(run.Results[0].RelatedLocations) != 1 {
		t.Errorf("relatedLocations = %d, want 1", len(run.Results[0].RelatedLocations))
	}
}

func TestRunEngineSeparatesStderr(t *testing.T) {
	script := writeScript(t, "#!/bin/sh\necho boom >&2\nexit 3\n")

	_, err := RunEngine(context.Background(), script, "target", "rules.json", 5*time.Second)
	if err == nil {
		t.Fatal("expected an error")
	}
	if !strings.Contains(err.Error(), "boom") {
		t.Errorf("error must surface engine stderr, got: %v", err)
	}
}

func TestRunEngineParsesStdout(t *testing.T) {
	script := writeScript(t, `#!/bin/sh
echo '{"risk_score":10,"risk_level":"LOW","findings":[]}'
`)

	raw, err := RunEngine(context.Background(), script, "target", "rules.json", 5*time.Second)
	if err != nil {
		t.Fatalf("RunEngine: %v", err)
	}
	if raw.RiskScore != 10 || raw.RiskLevel != "LOW" {
		t.Errorf("unexpected report: %+v", raw)
	}
}

func TestRunEnginePassesTargetAndRules(t *testing.T) {
	script := writeScript(t, `#!/bin/sh
echo "{\"risk_score\":1,\"risk_level\":\"LOW\",\"findings\":[],\"target_path\":\"$*\"}"
`)

	raw, err := RunEngine(context.Background(), script, "./benchmarks/patch_b", "rules.json", 5*time.Second)
	if err != nil {
		t.Fatalf("RunEngine: %v", err)
	}
	if want := "--target ./benchmarks/patch_b --rules rules.json"; raw.TargetPath != want {
		t.Errorf("engine args = %q, want %q", raw.TargetPath, want)
	}
}

func TestRunEngineRejectsInvalidJSON(t *testing.T) {
	script := writeScript(t, "#!/bin/sh\necho 'not json'\n")

	_, err := RunEngine(context.Background(), script, "target", "rules.json", 5*time.Second)
	if err == nil || !strings.Contains(err.Error(), "invalid JSON") {
		t.Fatalf("expected an invalid JSON error, got: %v", err)
	}
}

func TestRunEngineTimesOut(t *testing.T) {
	script := writeScript(t, "#!/bin/sh\nsleep 5\n")

	start := time.Now()
	_, err := RunEngine(context.Background(), script, "target", "rules.json", 100*time.Millisecond)
	if err == nil {
		t.Fatal("expected a timeout error")
	}
	if !strings.Contains(err.Error(), "timed out") {
		t.Errorf("expected a timeout error, got: %v", err)
	}
	if elapsed := time.Since(start); elapsed > 3*time.Second {
		t.Errorf("RunEngine ignored its timeout: took %s", elapsed)
	}
}

func TestValidateRawRejectsBadReports(t *testing.T) {
	cases := map[string]RawReport{
		"score out of range": {RiskScore: 101},
		"missing rule id":    {Findings: []RawFinding{{Location: Location{File: "a.ts"}}}},
		"missing location":   {Findings: []RawFinding{{RuleID: "RULE"}}},
	}
	for name, raw := range cases {
		t.Run(name, func(t *testing.T) {
			if err := validateRaw(raw); err == nil {
				t.Fatal("expected a validation error")
			}
		})
	}
}

func TestPrintTerminalWithoutColour(t *testing.T) {
	reader, err := NewSnippetReader(t.TempDir())
	if err != nil {
		t.Fatalf("NewSnippetReader: %v", err)
	}

	report, _ := Build(reader, RawReport{
		RiskScore: 84, RiskLevel: "HIGH",
		Findings: []RawFinding{{
			RuleID: "RULE_FRAGMENTATION", Severity: "HIGH", Weight: 45,
			Message:         "dup",
			BusinessRule:    "o => o.ready && !o.hold",
			RuleDefinitions: 3,
			EntryPoints:     []string{"api", "batch", "portal"},
			Location:        Location{File: "x.ts", StartLine: 1, EndLine: 1},
		}},
	}, BuildOptions{DisplayTarget: "."})

	var buf strings.Builder
	PrintTerminal(&buf, report, NewPalette(false))
	out := buf.String()

	if strings.Contains(out, "\x1b[") {
		t.Error("colour was disabled but ANSI escapes are present")
	}
	for _, want := range []string{
		"GREEN CI LIES — ARCHITECTURAL RISK REPORT",
		"Sites needed to update this rule: 3",
		"Affected Entry Points: api, batch, portal",
		"Change Amplification",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output is missing %q:\n%s", want, out)
		}
	}
}

func writeScript(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "engine.sh")
	if err := os.WriteFile(path, []byte(content), 0o755); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	return path
}

func writeFileT(t *testing.T, dir, name, content string) {
	t.Helper()
	full := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
}

func TestParseFailThreshold(t *testing.T) {
	cases := map[string]FailThreshold{
		"":         FailNever,
		"none":     FailNever,
		"NEVER":    FailNever,
		"low":      FailOnLow,
		"medium":   FailOnMedium,
		" High ":   FailOnHigh,
		"critical": FailOnCritical,
	}
	for value, want := range cases {
		got, err := ParseFailThreshold(value)
		if err != nil {
			t.Errorf("ParseFailThreshold(%q): %v", value, err)
			continue
		}
		if got != want {
			t.Errorf("ParseFailThreshold(%q) = %v, want %v", value, got, want)
		}
	}

	if _, err := ParseFailThreshold("bogus"); err == nil {
		t.Error("expected an error for an unknown threshold")
	}
}

func TestExceedsThreshold(t *testing.T) {
	highRisk := FinalReport{
		RiskLevel: "HIGH",
		Findings:  []FinalFinding{{Severity: "LOW"}},
	}

	cases := []struct {
		name      string
		report    FinalReport
		threshold FailThreshold
		want      bool
	}{
		{"no threshold never fails", highRisk, FailNever, false},
		{"high meets high", highRisk, FailOnHigh, true},
		{"high exceeds medium", highRisk, FailOnMedium, true},
		{"high does not meet critical", highRisk, FailOnCritical, false},
		{
			"finding severity raises effective risk",
			FinalReport{RiskLevel: "LOW", Findings: []FinalFinding{{Severity: "HIGH"}}},
			FailOnHigh, true,
		},
		{
			"missing risk level is not automatically fatal",
			FinalReport{}, FailOnLow, false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.report.ExceedsThreshold(tc.threshold); got != tc.want {
				t.Errorf("ExceedsThreshold = %v, want %v", got, tc.want)
			}
		})
	}
}

// TestEngineReportContractCompatibility pins the real report shape emitted by
// the analyzer engine (Participants 1 & 2): a `target` key instead of
// `target_path`, extra top-level fields we ignore, and optional metadata.
func TestEngineReportContractCompatibility(t *testing.T) {
	raw, err := LoadRawFile("../../testdata/raw_report_engine.json")
	if err != nil {
		t.Fatalf("LoadRawFile: %v", err)
	}

	if raw.TargetPath != "testdata/patch_b" {
		t.Errorf("target_path alias not honoured, got %q", raw.TargetPath)
	}
	if raw.RiskLevel != "MEDIUM" || raw.RiskScore != 49 {
		t.Errorf("risk = %s/%d, want MEDIUM/49", raw.RiskLevel, raw.RiskScore)
	}
	if raw.Metadata == nil {
		t.Fatal("metadata dropped")
	}
	if raw.Metadata.RulesHash != "dab990149f3862fd" {
		t.Errorf("rules_hash = %q", raw.Metadata.RulesHash)
	}
	if len(raw.Metadata.LanguagesDetected) != 1 || raw.Metadata.LanguagesDetected[0] != "typescript" {
		t.Errorf("languages_detected = %v", raw.Metadata.LanguagesDetected)
	}
	if len(raw.Findings) != 1 {
		t.Fatalf("findings = %d, want 1", len(raw.Findings))
	}
	if got := raw.Findings[0].RuleDefinitions; got != 3 {
		t.Errorf("rule_definitions = %d, want 3", got)
	}
}

// TestBuildCarriesEngineProvenance keeps the engine metadata attached to the
// final report, so a finding can be traced to the rules hash that produced it.
func TestBuildCarriesEngineProvenance(t *testing.T) {
	raw, err := LoadRawFile("../../testdata/raw_report_engine.json")
	if err != nil {
		t.Fatalf("LoadRawFile: %v", err)
	}
	reader, err := NewSnippetReader("../../testdata/patch_b")
	if err != nil {
		t.Fatalf("NewSnippetReader: %v", err)
	}

	report, _ := Build(reader, raw, BuildOptions{DisplayTarget: "patch_b", ContextLines: 1})
	if report.Engine == nil || report.Engine.RulesHash != "dab990149f3862fd" {
		t.Fatalf("engine provenance lost: %+v", report.Engine)
	}

	data, err := ToJSON(report)
	if err != nil {
		t.Fatalf("ToJSON: %v", err)
	}
	if !bytes.Contains(data, []byte(`"rules_hash": "dab990149f3862fd"`)) {
		t.Errorf("rules_hash missing from JSON output:\n%s", data)
	}
}

// TestBuildWithoutMetadataOmitsEngine keeps the field out of the output when the
// engine reports no provenance, so the report does not grow a `null` engine.
func TestBuildWithoutMetadataOmitsEngine(t *testing.T) {
	raw, err := LoadRawFile("../../testdata/raw_report_b.json")
	if err != nil {
		t.Fatalf("LoadRawFile: %v", err)
	}
	reader, err := NewSnippetReader("../../testdata/patch_b")
	if err != nil {
		t.Fatalf("NewSnippetReader: %v", err)
	}

	report, _ := Build(reader, raw, BuildOptions{DisplayTarget: "patch_b", ContextLines: 1})
	data, err := ToJSON(report)
	if err != nil {
		t.Fatalf("ToJSON: %v", err)
	}
	if bytes.Contains(data, []byte(`"engine"`)) {
		t.Errorf("unexpected engine field in output:\n%s", data)
	}
}

// TestEscalatingSeverity explains a --fail-on trip caused by one finding rather
// than the report-wide level.
func TestEscalatingSeverity(t *testing.T) {
	escalated := FinalReport{RiskLevel: "MEDIUM", Findings: []FinalFinding{{Severity: "HIGH"}}}
	if got := escalated.EscalatingSeverity(); got != "HIGH" {
		t.Errorf("EscalatingSeverity = %q, want HIGH", got)
	}
	if got := escalated.EffectiveRiskLevel(); got != "HIGH" {
		t.Errorf("EffectiveRiskLevel = %q, want HIGH", got)
	}

	aligned := FinalReport{RiskLevel: "HIGH", Findings: []FinalFinding{{Severity: "HIGH"}}}
	if got := aligned.EscalatingSeverity(); got != "" {
		t.Errorf("EscalatingSeverity = %q, want empty when the report itself is HIGH", got)
	}
}

// TestChangeAmplificationNamesStaleSites pins the wording: if exactly one site is
// updated the other N-1 keep the old behaviour, so the sentence must not claim
// every entry point goes stale.
func TestChangeAmplificationNamesStaleSites(t *testing.T) {
	got := changeAmplification(FinalFinding{
		RuleDefinitions: 3,
		EntryPoints:     []string{"batch", "submitApi", "submitPortal"},
	})
	want := "If a new requirement lands and only batch is updated, the other 2 entry points (submitApi, submitPortal) silently keep the old behaviour."
	if !strings.Contains(got, want) {
		t.Errorf("change amplification wording is wrong:\n got: %s\nwant: %s", got, want)
	}
	if strings.Contains(got, "silently keep the old behaviour") && strings.Contains(got, "batch, submitApi, submitPortal silently") {
		t.Error("every entry point is described as stale, but one was just updated")
	}

	single := changeAmplification(FinalFinding{
		RuleDefinitions: 2,
		EntryPoints:     []string{"api", "portal"},
	})
	if !strings.Contains(single, "only api is updated, portal silently keeps") {
		t.Errorf("singular wording is wrong: %s", single)
	}
}

// TestSARIFURIsResolveFromWorkingDirectory guards the VS Code trap: a bare
// src/api.ts resolves against the repository root, which now really contains an
// unrelated src/ directory. The URI must carry the target prefix.
func TestSARIFURIsResolveFromWorkingDirectory(t *testing.T) {
	raw, err := LoadRawFile("../../testdata/raw_report_engine.json")
	if err != nil {
		t.Fatalf("LoadRawFile: %v", err)
	}
	reader, err := NewSnippetReader("../../testdata/patch_b")
	if err != nil {
		t.Fatalf("NewSnippetReader: %v", err)
	}
	// Exactly how the CLI builds it: --target greenci/testdata/patch_b
	report, _ := Build(reader, raw, BuildOptions{
		DisplayTarget: "greenci/testdata/patch_b",
		ContextLines:  1,
	})

	data, err := ToSARIF(report)
	if err != nil {
		t.Fatalf("ToSARIF: %v", err)
	}

	var log struct {
		Runs []struct {
			Results []struct {
				Locations []struct {
					PhysicalLocation struct {
						ArtifactLocation struct {
							URI string `json:"uri"`
						} `json:"artifactLocation"`
					} `json:"physicalLocation"`
				} `json:"locations"`
				RelatedLocations []struct {
					PhysicalLocation struct {
						ArtifactLocation struct {
							URI string `json:"uri"`
						} `json:"artifactLocation"`
					} `json:"physicalLocation"`
				} `json:"relatedLocations"`
			} `json:"results"`
		} `json:"runs"`
	}
	if err := json.Unmarshal(data, &log); err != nil {
		t.Fatalf("SARIF is invalid JSON: %v", err)
	}

	var uris []string
	for _, result := range log.Runs[0].Results {
		for _, loc := range result.Locations {
			uris = append(uris, loc.PhysicalLocation.ArtifactLocation.URI)
		}
		for _, loc := range result.RelatedLocations {
			uris = append(uris, loc.PhysicalLocation.ArtifactLocation.URI)
		}
	}
	if len(uris) == 0 {
		t.Fatal("no SARIF locations produced")
	}

	for _, uri := range uris {
		if filepath.IsAbs(uri) || strings.HasPrefix(uri, "/") {
			t.Errorf("URI must stay relative to the working directory: %q", uri)
		}
		if !strings.HasPrefix(uri, "greenci/testdata/patch_b/") {
			t.Errorf("URI lost the target prefix and would resolve against the repo root: %q", uri)
		}
		// go test runs in greenci/internal/greenci, so the repo root is three up.
		if _, err := os.Stat(filepath.Join("..", "..", "..", uri)); err != nil {
			t.Errorf("SARIF URI does not resolve to a real file: %q (%v)", uri, err)
		}
	}
}

// TestSARIFBaseDirRejectsUnsafePrefixes keeps machine-specific or escaping
// targets from turning into absolute or parent-traversing URIs.
func TestSARIFBaseDirRejectsUnsafePrefixes(t *testing.T) {
	cases := map[string]string{
		"":                                "",
		".":                               "",
		"benchmarks/patch_b":              "benchmarks/patch_b",
		"./benchmarks/patch_b/":           "benchmarks/patch_b",
		"/abs/patch_b":                    "",
		"../outside":                      "",
		"C:/Users/erik/Downloads/patch_b": "C:/Users/erik/Downloads/patch_b",
	}
	for target, want := range cases {
		if got := sarifBaseDir(FinalReport{TargetPath: target}); got != want {
			t.Errorf("sarifBaseDir(%q) = %q, want %q", target, got, want)
		}
	}
}

// TestSARIFSingleFileTargetIsNotDoubled guards the uploaded-patch shape: when
// the target is one file, the engine reports evidence by bare file name, and
// prefixing it with the target used to produce `patch.ts/patch.ts` — a URI that
// resolves to nothing in VS Code.
func TestSARIFSingleFileTargetIsNotDoubled(t *testing.T) {
	report := FinalReport{
		TargetPath: "risky_patch.ts",
		RiskLevel:  "LOW",
		Findings: []FinalFinding{{
			RuleID:   "MAGIC_LITERAL",
			Severity: "LOW",
			Message:  "Hardcoded literal in condition",
			Evidence: EvidenceSnippet{File: "risky_patch.ts", StartLine: 4, EndLine: 4},
		}},
	}

	data, err := ToSARIF(report)
	if err != nil {
		t.Fatalf("ToSARIF: %v", err)
	}
	var log struct {
		Runs []struct {
			Results []struct {
				Locations []struct {
					PhysicalLocation struct {
						ArtifactLocation struct {
							URI string `json:"uri"`
						} `json:"artifactLocation"`
					} `json:"physicalLocation"`
				} `json:"locations"`
			} `json:"results"`
		} `json:"runs"`
	}
	if err := json.Unmarshal(data, &log); err != nil {
		t.Fatalf("SARIF is invalid JSON: %v", err)
	}

	got := log.Runs[0].Results[0].Locations[0].PhysicalLocation.ArtifactLocation.URI
	if want := "risky_patch.ts"; got != want {
		t.Errorf("single-file target URI = %q, want %q", got, want)
	}
}
