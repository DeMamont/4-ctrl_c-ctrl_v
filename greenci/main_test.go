package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"greenci/internal/greenci"
)

// buildDemo is the shared build closure for the committed Patch B fixture.
func buildDemo(t *testing.T) func() (greenci.FinalReport, []byte, []string, error) {
	t.Helper()

	target := filepath.Join("testdata", "patch_b")
	rawPath := filepath.Join("testdata", "raw_report_b.json")

	return func() (greenci.FinalReport, []byte, []string, error) {
		raw, err := greenci.LoadRawFile(rawPath)
		if err != nil {
			return greenci.FinalReport{}, nil, nil, err
		}
		reader, err := greenci.NewSnippetReader(target)
		if err != nil {
			return greenci.FinalReport{}, nil, nil, err
		}
		report, warnings := greenci.Build(reader, raw, greenci.BuildOptions{
			DisplayTarget: target,
			ContextLines:  1,
		})
		data, err := greenci.ToJSON(report)
		if err != nil {
			return greenci.FinalReport{}, nil, nil, err
		}
		return report, data, warnings, nil
	}
}

func TestDemoFixtureBuildsCompleteReport(t *testing.T) {
	report, data, warnings, err := buildDemo(t)()
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	if len(warnings) != 0 {
		t.Fatalf("unexpected warnings: %v", warnings)
	}

	if report.RiskLevel != "HIGH" || report.RiskScore != 84 {
		t.Errorf("risk = %s/%d, want HIGH/84", report.RiskLevel, report.RiskScore)
	}
	if len(report.Findings) != 2 {
		t.Fatalf("findings = %d, want 2", len(report.Findings))
	}

	var fragmentation *greenci.FinalFinding
	for i := range report.Findings {
		if report.Findings[i].RuleID == "RULE_FRAGMENTATION" {
			fragmentation = &report.Findings[i]
		}
	}
	if fragmentation == nil {
		t.Fatal("missing RULE_FRAGMENTATION finding")
	}
	if fragmentation.RuleDefinitions != 3 {
		t.Errorf("rule_definitions = %d, want 3", fragmentation.RuleDefinitions)
	}
	if got := strings.Join(fragmentation.EntryPoints, ","); got != "api,batch,portal" {
		t.Errorf("entry_points = %q, want api,batch,portal", got)
	}
	if len(fragmentation.Evidence.Lines) == 0 || len(fragmentation.RelatedLocations) != 2 {
		t.Errorf("evidence incomplete: %d lines, %d related", len(fragmentation.Evidence.Lines), len(fragmentation.RelatedLocations))
	}

	var decoded greenci.FinalReport
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("report JSON is invalid: %v", err)
	}
}

func TestDemoFixtureSARIFLoads(t *testing.T) {
	report, _, _, err := buildDemo(t)()
	if err != nil {
		t.Fatalf("build: %v", err)
	}

	data, err := greenci.ToSARIF(report)
	if err != nil {
		t.Fatalf("ToSARIF: %v", err)
	}

	var log struct {
		Version string `json:"version"`
		Runs    []struct {
			Results []struct {
				Level     string `json:"level"`
				Locations []struct {
					PhysicalLocation struct {
						ArtifactLocation struct {
							URI string `json:"uri"`
						} `json:"artifactLocation"`
						Region struct {
							StartLine int `json:"startLine"`
						} `json:"region"`
					} `json:"physicalLocation"`
				} `json:"locations"`
			} `json:"results"`
		} `json:"runs"`
	}
	if err := json.Unmarshal(data, &log); err != nil {
		t.Fatalf("SARIF is invalid JSON: %v", err)
	}
	if log.Version != "2.1.0" {
		t.Errorf("version = %q, want 2.1.0", log.Version)
	}
	if len(log.Runs[0].Results) != 2 {
		t.Fatalf("results = %d, want 2", len(log.Runs[0].Results))
	}

	for _, result := range log.Runs[0].Results {
		loc := result.Locations[0].PhysicalLocation
		if strings.Contains(loc.ArtifactLocation.URI, "\\") || filepath.IsAbs(loc.ArtifactLocation.URI) {
			t.Errorf("SARIF URI must be relative and slash-separated: %q", loc.ArtifactLocation.URI)
		}
		if loc.Region.StartLine < 1 {
			t.Errorf("SARIF startLine must be >= 1: %d", loc.Region.StartLine)
		}
		// URIs are relative to the working directory (the module dir here), so
		// clicking one in VS Code resolves from the repository root.
		if _, err := os.Stat(loc.ArtifactLocation.URI); err != nil {
			t.Errorf("SARIF points at a file that does not exist: %v", err)
		}
	}
}

func TestVerifyDeterminismPassesForStableBuild(t *testing.T) {
	if err := verifyDeterminism(buildDemo(t), 5); err != nil {
		t.Fatalf("verifyDeterminism: %v", err)
	}
}

func TestVerifyDeterminismDetectsDrift(t *testing.T) {
	calls := 0
	build := func() (greenci.FinalReport, []byte, []string, error) {
		calls++
		payload := []byte(`{"run":1}`)
		if calls > 1 {
			payload = []byte(`{"run":2}`)
		}
		return greenci.FinalReport{}, payload, nil, nil
	}

	err := verifyDeterminism(build, 3)
	if !errors.Is(err, errDeterminism) {
		t.Fatalf("expected errDeterminism, got: %v", err)
	}
	if got := exitCode(err); got != exitDeterminism {
		t.Errorf("exit code = %d, want %d", got, exitDeterminism)
	}
}

func TestExitCodes(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want int
	}{
		{"success", nil, exitOK},
		{"risk threshold", fmt.Errorf("%w: HIGH", errRiskThreshold), exitRiskThreshold},
		{"determinism", fmt.Errorf("%w: drift", errDeterminism), exitDeterminism},
		{"operational", errors.New("boom"), exitFailure},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := exitCode(tc.err); got != tc.want {
				t.Errorf("exit code = %d, want %d", got, tc.want)
			}
		})
	}
}

// countingEngine writes an executable engine stub that increments a counter on
// every invocation, so a test can prove --verify-runs re-runs the real engine
// instead of caching the first RawReport.
func countingEngine(t *testing.T) (script, counter string) {
	t.Helper()

	dir := t.TempDir()
	counter = filepath.Join(dir, "calls")
	script = filepath.Join(dir, "engine.sh")

	content := `#!/bin/sh
n=$(cat "$GREENCI_TEST_COUNTER" 2>/dev/null || echo 0)
printf '%s' "$((n + 1))" > "$GREENCI_TEST_COUNTER"
printf '%s' '{"risk_score": 10, "risk_level": "LOW", "findings": [{"rule_id": "R1", "severity": "LOW", "location": {"file": "src/a.ts", "start_line": 1, "end_line": 1}}]}'
`
	if err := os.WriteFile(script, []byte(content), 0o755); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	t.Setenv("GREENCI_TEST_COUNTER", counter)
	return script, counter
}

func engineCalls(t *testing.T, counter string) int {
	t.Helper()

	data, err := os.ReadFile(counter)
	if err != nil {
		t.Fatalf("engine was never invoked: %v", err)
	}
	calls, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil {
		t.Fatalf("counter %q is not a number: %v", data, err)
	}
	return calls
}

func TestVerifyRunsCallsEngineEveryIteration(t *testing.T) {
	script, counter := countingEngine(t)
	target := t.TempDir()
	if err := os.MkdirAll(filepath.Join(target, "src"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(target, "src", "a.ts"), []byte("let a = 1;\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	err := run([]string{
		"--engine", script,
		"--target", target,
		"--rules", "rules.json",
		"--format", "json",
		"--verify-runs", "4",
	})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if got := engineCalls(t, counter); got != 4 {
		t.Errorf("engine invocations = %d, want 4 (one per --verify-runs iteration)", got)
	}
}

func TestSingleRunCallsEngineOnce(t *testing.T) {
	script, counter := countingEngine(t)
	target := t.TempDir()
	if err := os.MkdirAll(filepath.Join(target, "src"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(target, "src", "a.ts"), []byte("let a = 1;\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := run([]string{"--engine", script, "--target", target, "--format", "none"}); err != nil {
		t.Fatalf("run: %v", err)
	}
	if got := engineCalls(t, counter); got != 1 {
		t.Errorf("engine invocations = %d, want 1", got)
	}
}

func TestRunFailOnPolicy(t *testing.T) {
	base := []string{
		"--from-raw", filepath.Join("testdata", "raw_report_b.json"),
		"--target", filepath.Join("testdata", "patch_b"),
		"--format", "none",
	}

	if err := run(base); err != nil {
		t.Fatalf("default run at HIGH risk must succeed, got: %v", err)
	}

	err := run(append(append([]string{}, base...), "--fail-on", "high"))
	if !errors.Is(err, errRiskThreshold) {
		t.Fatalf("expected errRiskThreshold, got: %v", err)
	}
	if got := exitCode(err); got != exitRiskThreshold {
		t.Errorf("exit code = %d, want %d", got, exitRiskThreshold)
	}
}

func TestRunRejectsUnknownFailOn(t *testing.T) {
	err := run([]string{
		"--from-raw", filepath.Join("testdata", "raw_report_b.json"),
		"--target", filepath.Join("testdata", "patch_b"),
		"--fail-on", "bogus",
	})
	if err == nil {
		t.Fatal("expected an error for an unknown --fail-on value")
	}
	if got := exitCode(err); got != exitFailure {
		t.Errorf("exit code = %d, want %d", got, exitFailure)
	}
}

// TestFailOnNamesEscalatingFinding covers a report whose risk_level is lower
// than one of its findings: the message must say which finding tripped the gate
// instead of the self-contradictory "risk MEDIUM meets --fail-on high".
func TestFailOnNamesEscalatingFinding(t *testing.T) {
	base := []string{
		"--from-raw", filepath.Join("testdata", "raw_report_engine.json"),
		"--target", filepath.Join("testdata", "patch_b"),
		"--format", "none",
	}

	if err := run(base); err != nil {
		t.Fatalf("MEDIUM report must pass without --fail-on, got: %v", err)
	}

	err := run(append(append([]string{}, base...), "--fail-on", "high"))
	if !errors.Is(err, errRiskThreshold) {
		t.Fatalf("expected errRiskThreshold, got: %v", err)
	}
	msg := err.Error()
	if !strings.Contains(msg, "finding severity HIGH") {
		t.Errorf("message must name the escalating severity, got: %s", msg)
	}
	if !strings.Contains(msg, "report risk MEDIUM") {
		t.Errorf("message must keep the report-wide level, got: %s", msg)
	}
	if got := exitCode(err); got != exitRiskThreshold {
		t.Errorf("exit code = %d, want %d", got, exitRiskThreshold)
	}
}

// TestCompareRejectsContradictoryFlags keeps `--compare` honest: a single
// captured report cannot describe both sides, and a comparison is a review
// artefact rather than a JSON document.
func TestCompareRejectsContradictoryFlags(t *testing.T) {
	base := []string{
		"--target", filepath.Join("testdata", "patch_a"),
		"--compare", filepath.Join("testdata", "patch_b"),
	}

	cases := map[string][]string{
		"--from-raw": {"--from-raw", filepath.Join("testdata", "raw_report_b.json")},
		"--format":   {"--format", "json"},
	}
	for name, extra := range cases {
		err := run(append(append([]string{}, base...), extra...))
		if err == nil {
			t.Errorf("%s combined with --compare must be rejected", name)
			continue
		}
		if got := exitCode(err); got != exitFailure {
			t.Errorf("%s: exit code = %d, want %d", name, got, exitFailure)
		}
	}
}

// TestCompareBuildsBothTargets proves --compare runs the builder once per side
// instead of reusing one report for both columns.
func TestCompareBuildsBothTargets(t *testing.T) {
	// runCompare validates that both targets exist, so use real directories.
	left := filepath.Join("testdata", "patch_a")
	right := filepath.Join("testdata", "patch_b")

	var seen []string
	buildOne := func(target, _ string) (greenci.FinalReport, []byte, []string, error) {
		seen = append(seen, target)
		if target == left {
			return greenci.FinalReport{TargetPath: left, RiskLevel: "LOW"}, []byte("{}"), nil, nil
		}
		return greenci.FinalReport{
			TargetPath: right, RiskLevel: "HIGH", RiskScore: 74,
			Findings: []greenci.FinalFinding{{RuleID: "DUPLICATE_BUSINESS_RULE", RuleDefinitions: 3}},
		}, []byte("{}"), nil, nil
	}

	if err := runCompare(context.Background(), buildOne, left, right, "none", "", "", true); err != nil {
		t.Fatalf("runCompare: %v", err)
	}
	if len(seen) != 2 || seen[0] != left || seen[1] != right {
		t.Errorf("builder called with %v, want [%s %s]", seen, left, right)
	}
}
