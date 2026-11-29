package webapi

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// testWorkspace mirrors the repository layout in a temp directory: the module's
// testdata under greenci/testdata plus the repository rules.json. A test may
// then analyze, reject and even try to rewrite files without touching the real
// checkout.
func testWorkspace(t *testing.T) string {
	t.Helper()
	moduleRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatalf("resolving module root: %v", err)
	}

	root := t.TempDir()
	copyTree(t, filepath.Join(moduleRoot, "testdata"), filepath.Join(root, "greenci", "testdata"))
	copyFile(t, filepath.Join(moduleRoot, "..", "rules.json"), filepath.Join(root, "rules.json"))
	return root
}

func copyTree(t *testing.T, from, to string) {
	t.Helper()
	err := filepath.WalkDir(from, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(from, path)
		if err != nil {
			return err
		}
		target := filepath.Join(to, rel)
		if entry.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, 0o644)
	})
	if err != nil {
		t.Fatalf("copying %s: %v", from, err)
	}
}

func copyFile(t *testing.T, from, to string) {
	t.Helper()
	data, err := os.ReadFile(from)
	if err != nil {
		t.Fatalf("reading %s: %v", from, err)
	}
	if err := os.WriteFile(to, data, 0o644); err != nil {
		t.Fatalf("writing %s: %v", to, err)
	}
}

// testServer builds a server over a throwaway workspace with the engine
// disabled, so every test takes the captured-fixture path: no Python, no
// network, no timing dependence.
func testServer(t *testing.T) *Server {
	t.Helper()
	root := testWorkspace(t)
	server, err := New(Options{
		Workspace: root,
		RulesPath: "rules.json",
		EngineCmd: "",
		Demo: []DemoTarget{
			{
				Path:     "greenci/testdata/patch_a",
				Label:    "Patch A (clean)",
				Fallback: "greenci/testdata/raw_report_a.json",
			},
			{
				Path:     "greenci/testdata/patch_b",
				Label:    "Patch B (risky)",
				Fallback: "greenci/testdata/raw_report_b_engine.json",
			},
		},
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return server
}

func post(t *testing.T, handler http.Handler, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var payload []byte
	switch value := body.(type) {
	case nil:
	case string:
		payload = []byte(value)
	default:
		encoded, err := json.Marshal(value)
		if err != nil {
			t.Fatalf("marshalling request: %v", err)
		}
		payload = encoded
	}
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(string(payload)))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

func get(t *testing.T, handler http.Handler, path string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

func decode[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var out T
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decoding %s: %v\nbody: %s", rec.Header().Get("Content-Type"), err, rec.Body.String())
	}
	return out
}

func TestAnalyzeReturnsCanonicalReport(t *testing.T) {
	server := testServer(t)
	handler := server.Handler()

	rec := post(t, handler, "/api/analyze", map[string]any{
		"target":  "greenci/testdata/patch_b",
		"fail_on": "none",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
	}

	var resp AnalyzeResponse
	body := decode[struct {
		Report   json.RawMessage `json:"report"`
		SHA256   string          `json:"sha256"`
		Source   string          `json:"source"`
		Gate     gate            `json:"gate"`
		Repro    string          `json:"reproduce_command"`
		Warnings []string        `json:"warnings"`
	}](t, rec)
	if err := json.Unmarshal(body.Report, &resp.Report); err != nil {
		t.Fatalf("decoding report: %v", err)
	}

	if got, want := resp.Report.RiskScore, 74; got != want {
		t.Errorf("risk_score = %d, want %d", got, want)
	}
	if got, want := resp.Report.TargetPath, "greenci/testdata/patch_b"; got != want {
		t.Errorf("target_path = %q, want %q", got, want)
	}
	if body.Source != SourceFixture {
		t.Errorf("source = %q, want %q (no engine configured)", body.Source, SourceFixture)
	}
	if len(body.Warnings) == 0 {
		t.Error("fixture fallback must be reported as a warning, not passed off as a live scan")
	}
	if len(body.SHA256) != 64 {
		t.Errorf("sha256 = %q, want 64 hex characters", body.SHA256)
	}
	if !body.Gate.GatePassed || body.Gate.ExitCode != 0 {
		t.Errorf("gate = %+v, want passed with exit 0 for --fail-on none", body.Gate)
	}
	if !strings.Contains(body.Gate.Reason, "no threshold requested") {
		t.Errorf("gate reason = %q, want it to name the absent threshold", body.Gate.Reason)
	}
	if !strings.Contains(body.Repro, "--target 'greenci/testdata/patch_b'") {
		t.Errorf("reproduce_command = %q, want it to replay the target", body.Repro)
	}
}

// TestAnalyzeSHA256MatchesJSONExport pins the frontend's promise that the hash
// on screen is computed over the bytes it can download.
func TestAnalyzeSHA256MatchesJSONExport(t *testing.T) {
	server := testServer(t)
	handler := server.Handler()

	analyzed := decode[struct {
		SHA256 string `json:"sha256"`
	}](t, post(t, handler, "/api/analyze", map[string]any{"target": "greenci/testdata/patch_b"}))

	export := post(t, handler, "/api/export/json", map[string]any{"target": "greenci/testdata/patch_b"})
	if export.Code != http.StatusOK {
		t.Fatalf("export status = %d: %s", export.Code, export.Body.String())
	}
	exported := decode[struct {
		RiskScore int `json:"risk_score"`
	}](t, export)

	if exported.RiskScore != 74 {
		t.Errorf("exported risk_score = %d, want 74", exported.RiskScore)
	}
	if hashBytes(export.Body.Bytes()) != analyzed.SHA256 {
		// The export is the same report handed to writeDownload, so a mismatch
		// means the two endpoints render the report differently.
		t.Errorf("export sha256 = %q, analyze sha256 = %q",
			hashBytes(export.Body.Bytes()), analyzed.SHA256)
	}
}

func TestGateMatchesCLIExitCodes(t *testing.T) {
	server := testServer(t)
	handler := server.Handler()

	for _, tc := range []struct {
		failOn   string
		wantPass bool
		wantExit int
	}{
		{"none", true, 0},
		{"low", false, 1},
		{"medium", false, 1},
		{"high", false, 1},
		{"critical", true, 0},
	} {
		t.Run(tc.failOn, func(t *testing.T) {
			rec := post(t, handler, "/api/analyze", map[string]any{
				"target":  "greenci/testdata/patch_b",
				"fail_on": tc.failOn,
			})
			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
			}
			body := decode[struct {
				Gate gate `json:"gate"`
			}](t, rec)
			if body.Gate.GatePassed != tc.wantPass || body.Gate.ExitCode != tc.wantExit {
				t.Errorf("--fail-on %s: gate = %+v, want passed=%v exit=%d",
					tc.failOn, body.Gate, tc.wantPass, tc.wantExit)
			}
		})
	}
}

func TestInvalidFailOnIsBadRequest(t *testing.T) {
	server := testServer(t)
	rec := post(t, server.Handler(), "/api/analyze", map[string]any{
		"target":  "greenci/testdata/patch_b",
		"fail_on": "sometimes",
	})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400: %s", rec.Code, rec.Body.String())
	}
}

func TestCompareMatchesCLIContract(t *testing.T) {
	server := testServer(t)
	handler := server.Handler()

	rec := post(t, handler, "/api/compare", map[string]any{
		"target_a": "greenci/testdata/patch_a",
		"target_b": "greenci/testdata/patch_b",
		"fail_on":  "none",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}

	body := decode[struct {
		Comparison struct {
			SchemaVersion string `json:"schema_version"`
			Verdict       string `json:"verdict"`
			Preferred     string `json:"preferred"`
			A             struct {
				RiskScore int `json:"risk_score"`
			} `json:"a"`
			B struct {
				RiskScore int `json:"risk_score"`
			} `json:"b"`
		} `json:"comparison"`
		Reproduce string `json:"reproduce_command"`
	}](t, rec)

	if body.Comparison.A.RiskScore != 0 || body.Comparison.B.RiskScore != 74 {
		t.Errorf("scores = %d/%d, want 0/74", body.Comparison.A.RiskScore, body.Comparison.B.RiskScore)
	}
	if !strings.Contains(body.Comparison.Verdict, "prefer") {
		t.Errorf("verdict = %q, want it to prefer the clean patch", body.Comparison.Verdict)
	}
	if body.Comparison.Preferred != "greenci/testdata/patch_a" {
		t.Errorf("preferred = %q, want testdata/patch_a", body.Comparison.Preferred)
	}
	if !strings.Contains(body.Reproduce, "--compare") {
		t.Errorf("reproduce_command = %q, want a --compare invocation", body.Reproduce)
	}
}

func TestCompareRequiresBothTargets(t *testing.T) {
	server := testServer(t)
	rec := post(t, server.Handler(), "/api/compare", map[string]any{"target_a": "greenci/testdata/patch_a"})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400: %s", rec.Code, rec.Body.String())
	}
}

func TestVerifyClampsRunCount(t *testing.T) {
	server := testServer(t)
	handler := server.Handler()

	for _, tc := range []struct{ requested, want int }{{1, 2}, {99, 10}, {3, 3}} {
		rec := post(t, handler, "/api/verify", map[string]any{
			"target": "greenci/testdata/patch_b",
			"runs":   tc.requested,
		})
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
		}
		body := decode[VerifyResponse](t, rec)
		if body.RunsCount != tc.want {
			t.Errorf("runs %d -> runs_count %d, want %d", tc.requested, body.RunsCount, tc.want)
		}
		if len(body.Runs) != tc.want {
			t.Errorf("runs %d -> %d iterations, want %d", tc.requested, len(body.Runs), tc.want)
		}
	}
}

func TestVerifyProvesIdenticalBytes(t *testing.T) {
	server := testServer(t)
	rec := post(t, server.Handler(), "/api/verify", map[string]any{
		"target": "greenci/testdata/patch_b",
		"runs":   3,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}

	body := decode[VerifyResponse](t, rec)
	if !body.Identical || body.ExitCode != 0 {
		t.Errorf("identical = %v, exit = %d, want true/0", body.Identical, body.ExitCode)
	}
	if len(body.DistinctHashes) != 1 {
		t.Errorf("distinct_hashes = %v, want one hash", body.DistinctHashes)
	}
	if !strings.Contains(body.ReproduceCommand, "--verify-runs 3") {
		t.Errorf("reproduce_command = %q, want --verify-runs 3", body.ReproduceCommand)
	}
}

func TestSimulatePairsEntryPointsWithSites(t *testing.T) {
	server := testServer(t)
	handler := server.Handler()

	pending := decode[SimulateResponse](t, post(t, handler, "/api/simulate", map[string]any{
		"target": "greenci/testdata/patch_b",
	}))
	if !pending.Available {
		t.Fatalf("simulator unavailable: %s", pending.Reason)
	}
	if pending.SitesTotal != 3 {
		t.Fatalf("sites_total = %d, want 3", pending.SitesTotal)
	}
	for _, site := range pending.Sites {
		if site.Verdict != verdictPending {
			t.Errorf("site %s verdict = %s, want PENDING before a selection", site.EntryPoint, site.Verdict)
		}
	}

	chosen := decode[SimulateResponse](t, post(t, handler, "/api/simulate", map[string]any{
		"target":      "greenci/testdata/patch_b",
		"entry_point": "submitPortal",
	}))
	if chosen.DriftCount != 2 {
		t.Errorf("drift_count = %d, want 2 stale sites", chosen.DriftCount)
	}

	// The whole point of the simulator: each entry point must be paired with the
	// file that actually defines it, not with an arbitrary row of the list.
	byEntryPoint := make(map[string]string, len(chosen.Sites))
	for _, site := range chosen.Sites {
		byEntryPoint[site.EntryPoint] = site.File
		if site.EntryPoint == "submitPortal" && site.Verdict != verdictPass {
			t.Errorf("submitPortal verdict = %s, want PASS", site.Verdict)
		}
	}
	for entryPoint, wantFile := range map[string]string{
		"submitApi":    "src/api.ts",
		"batch":        "src/batch.ts",
		"submitPortal": "src/portal.ts",
	} {
		if got := byEntryPoint[entryPoint]; got != wantFile {
			t.Errorf("entry point %s paired with %q, want %q", entryPoint, got, wantFile)
		}
	}
}

func TestSimulateReportsNothingToDrift(t *testing.T) {
	server := testServer(t)
	body := decode[SimulateResponse](t, post(t, server.Handler(), "/api/simulate", map[string]any{
		"target": "greenci/testdata/patch_a",
	}))
	if body.Available {
		t.Error("the clean patch has no duplicated rule, so the simulator must stay unavailable")
	}
	if body.Summary == "" {
		t.Error("summary must explain why there is nothing to simulate")
	}
	if len(body.Sites) != 0 {
		t.Errorf("sites = %d, want 0", len(body.Sites))
	}
}

func TestMarkdownPreviewRendersHTMLServerSide(t *testing.T) {
	server := testServer(t)
	rec := post(t, server.Handler(), "/api/export/markdown?preview=1", map[string]any{
		"target": "greenci/testdata/patch_b",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}

	body := decode[struct {
		Markdown string `json:"markdown"`
		HTML     string `json:"html"`
		SHA256   string `json:"sha256"`
	}](t, rec)

	if !strings.Contains(body.Markdown, "DUPLICATE_BUSINESS_RULE") {
		t.Error("markdown preview does not carry the finding")
	}
	if !strings.Contains(body.HTML, "<table") || !strings.Contains(body.HTML, "<blockquote>") {
		t.Error("html preview must render the tables and the summary blockquote")
	}
	if strings.Contains(body.HTML, "## ") {
		t.Error("html preview still contains raw markdown headings")
	}
	if len(body.SHA256) != 64 {
		t.Errorf("sha256 = %q, want 64 hex characters", body.SHA256)
	}
}

func TestExportsSetDownloadHeaders(t *testing.T) {
	server := testServer(t)
	handler := server.Handler()

	for _, tc := range []struct{ path, filename, contentType string }{
		{"/api/export/markdown", "review.md", "text/markdown"},
		{"/api/export/sarif", "report.sarif", "application/json"},
		{"/api/export/json", "report.json", "application/json"},
	} {
		t.Run(tc.filename, func(t *testing.T) {
			rec := post(t, handler, tc.path, map[string]any{"target": "greenci/testdata/patch_b"})
			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
			}
			if got := rec.Header().Get("Content-Type"); !strings.HasPrefix(got, tc.contentType) {
				t.Errorf("content-type = %q, want %q", got, tc.contentType)
			}
			if got := rec.Header().Get("Content-Disposition"); !strings.Contains(got, tc.filename) {
				t.Errorf("content-disposition = %q, want it to name %q", got, tc.filename)
			}
			if rec.Body.Len() == 0 {
				t.Error("empty export body")
			}
		})
	}
}

func TestSARIFExportIsValidSARIF(t *testing.T) {
	server := testServer(t)
	rec := post(t, server.Handler(), "/api/export/sarif", map[string]any{"target": "greenci/testdata/patch_b"})
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	body := decode[struct {
		Version string `json:"version"`
		Runs    []struct {
			Results []struct {
				RuleID string `json:"ruleId"`
			} `json:"results"`
		} `json:"runs"`
	}](t, rec)

	if body.Version != "2.1.0" {
		t.Errorf("version = %q, want 2.1.0", body.Version)
	}
	if len(body.Runs) != 1 || len(body.Runs[0].Results) != 1 {
		t.Fatalf("runs = %d, results = %d, want 1/1", len(body.Runs), len(body.Runs[0].Results))
	}
	if body.Runs[0].Results[0].RuleID != "DUPLICATE_BUSINESS_RULE" {
		t.Errorf("ruleId = %q", body.Runs[0].Results[0].RuleID)
	}
}

// TestCustomRulesDoNotTouchRepository proves the sandbox is really a sandbox.
func TestCustomRulesDoNotTouchRepository(t *testing.T) {
	// A captured report was built with the repository rules and is refused under
	// sandbox rules (TestSandboxRulesRefusedOnCapturedReports), so the sandbox
	// itself can only be observed through a live analyzer.
	server := engineServer(t)
	handler := server.Handler()

	before, err := os.ReadFile(filepath.Join(server.workspace, "rules.json"))
	if err != nil {
		t.Fatalf("reading rules.json: %v", err)
	}

	custom := customRules()

	rec := post(t, handler, "/api/analyze", map[string]any{
		"target":       "greenci/testdata/patch_b",
		"custom_rules": custom,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	body := decode[struct {
		Reproduce string `json:"reproduce_command"`
		Source    string `json:"source"`
	}](t, rec)
	// A fixture-backed answer would mean the sandbox rules never reached an
	// analyzer, which is exactly what this test must not accept.
	if body.Source != SourceEngine {
		t.Errorf("source = %q, want %q: sandbox rules need a live analyzer run", body.Source, SourceEngine)
	}
	if !strings.Contains(body.Reproduce, "--rules 'custom-rules.json'") {
		t.Errorf("reproduce_command = %q, want it to name the sandbox rules file", body.Reproduce)
	}
	// Naming the repository rules.json would replay a different report than the
	// one on screen, because the sandbox document is thrown away with the request.
	if strings.Contains(body.Reproduce, "--rules 'rules.json'") {
		t.Errorf("reproduce_command = %q, want it not to point at the repository rules", body.Reproduce)
	}

	after, err := os.ReadFile(filepath.Join(server.workspace, "rules.json"))
	if err != nil {
		t.Fatalf("re-reading rules.json: %v", err)
	}
	if string(before) != string(after) {
		t.Error("a custom rules document modified the repository rules.json")
	}
}

// TestAnalyzeNamesTheRulesItRan requires every report to say which rules
// document produced it, so the dashboard can show "repository" or "sandbox"
// next to the score instead of leaving the reader to guess.
func TestAnalyzeNamesTheRulesItRan(t *testing.T) {
	server := testServer(t)
	handler := server.Handler()

	rec := post(t, handler, "/api/analyze", map[string]any{
		"target": "greenci/testdata/patch_b",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	body := decode[struct {
		Rules rulesOrigin `json:"rules"`
	}](t, rec)
	if body.Rules.Custom {
		t.Error("rules.custom = true, want false without a sandbox document")
	}
	if got, want := body.Rules.Path, "rules.json"; got != want {
		t.Errorf("rules.path = %q, want %q", got, want)
	}
}

func TestAnalyzeEchoesTheSandboxRulesLabel(t *testing.T) {
	handler := engineServer(t).Handler()

	rec := post(t, handler, "/api/analyze", map[string]any{
		"target":       "greenci/testdata/patch_b",
		"custom_rules": customRules(),
		"rules_label":  "sandbox",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	body := decode[struct {
		Rules rulesOrigin `json:"rules"`
	}](t, rec)
	if !body.Rules.Custom {
		t.Error("rules.custom = false, want true for a sandbox document")
	}
	if got, want := body.Rules.Label, "sandbox"; got != want {
		t.Errorf("rules.label = %q, want %q", got, want)
	}
	if body.Rules.Path != "" {
		t.Errorf("rules.path = %q, want it empty when a sandbox document ran", body.Rules.Path)
	}
}

func TestCustomRulesMustBeAnObject(t *testing.T) {
	server := testServer(t)
	rec := post(t, server.Handler(), "/api/analyze", `{"target":"greenci/testdata/patch_b","custom_rules":[1,2,3]}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400: %s", rec.Code, rec.Body.String())
	}
}

func TestTargetsListsFixtures(t *testing.T) {
	server := testServer(t)
	rec := get(t, server.Handler(), "/api/targets")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	body := decode[struct {
		Targets []Target `json:"targets"`
	}](t, rec)
	if len(body.Targets) < 2 {
		t.Fatalf("targets = %d, want the two demo patches", len(body.Targets))
	}
	for _, target := range body.Targets {
		if strings.HasPrefix(target.Path, "/") || strings.HasPrefix(target.Path, "..") {
			t.Errorf("target path %q is not workspace-relative", target.Path)
		}
		if target.Label == "" {
			t.Errorf("target %q has no label", target.Path)
		}
	}
}

func TestTargetsListsBenchmarkPatches(t *testing.T) {
	server := testServer(t)
	for _, dir := range []string{
		"benchmarks/01-order-dispatch/patch_a",
		"benchmarks/01-order-dispatch/patch_b",
		"benchmarks/01-order-dispatch/tests",
		"benchmarks/flat",
		"benchmarks/node_modules/pkg",
	} {
		if err := os.MkdirAll(filepath.Join(server.workspace, filepath.FromSlash(dir)), 0o755); err != nil {
			t.Fatalf("creating %s: %v", dir, err)
		}
	}

	got := server.benchmarkDirs()
	want := []string{
		"benchmarks/01-order-dispatch/patch_a",
		"benchmarks/01-order-dispatch/patch_b",
		"benchmarks/flat",
	}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("benchmarkDirs = %v, want %v", got, want)
	}

	for _, target := range server.Targets() {
		if target.Path == "benchmarks/01-order-dispatch/patch_b" {
			if target.Label != "benchmark / 01-order-dispatch/patch_b" {
				t.Errorf("label = %q, want the case name in it", target.Label)
			}
			return
		}
	}
	t.Error("Targets() does not offer benchmarks/01-order-dispatch/patch_b")
}

func TestRulesEndpointReportsAbsence(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "testdata", "patch_b"), 0o755); err != nil {
		t.Fatalf("creating workspace: %v", err)
	}
	server, err := New(Options{Workspace: root, RulesPath: "rules.json"})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	rec := get(t, server.Handler(), "/api/rules")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 even without rules.json: %s", rec.Code, rec.Body.String())
	}
	body := decode[struct {
		Exists   bool `json:"exists"`
		Defaults bool `json:"defaults"`
	}](t, rec)
	if body.Exists {
		t.Error("exists = true for a checkout without rules.json")
	}
	if !body.Defaults {
		t.Error("defaults = false; the analyzer falls back to built-in rules")
	}
}

func TestUnknownEndpointIsJSON404(t *testing.T) {
	server := testServer(t)
	rec := get(t, server.Handler(), "/api/nope")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
	if got := rec.Header().Get("Content-Type"); !strings.HasPrefix(got, "application/json") {
		t.Errorf("content-type = %q, want JSON so a typo never yields HTML", got)
	}
}

func TestTargetEscapingWorkspaceIsRejected(t *testing.T) {
	server := testServer(t)
	handler := server.Handler()

	// A regular file inside the workspace is a valid target (that is how one side
	// of a two-file comparison is addressed), so it is not in this list.
	for _, target := range []string{
		"../etc",
		"testdata/../../..",
		"/etc",
		".",
		"",
	} {
		t.Run(target, func(t *testing.T) {
			rec := post(t, handler, "/api/analyze", map[string]any{"target": target})
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("target %q: status = %d, want 400: %s", target, rec.Code, rec.Body.String())
			}
			body := decode[struct {
				Error string `json:"error"`
			}](t, rec)
			if body.Error == "" {
				t.Error("a rejected target must explain itself")
			}
		})
	}
}

func TestTargetWithNULByteIsRejected(t *testing.T) {
	server := testServer(t)
	rec := post(t, server.Handler(), "/api/analyze", "{\"target\":\"testdata/patch\\u0000b\"}")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400: %s", rec.Code, rec.Body.String())
	}
}

// TestMissingTargetIsNotFound keeps the two rejections distinct: escaping the
// workspace is a bad request the caller can correct, a missing directory is a
// 404 the UI can show as "no such target".
func TestMissingTargetIsNotFound(t *testing.T) {
	server := testServer(t)
	rec := post(t, server.Handler(), "/api/analyze", map[string]any{"target": "greenci/testdata/does-not-exist"})
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404: %s", rec.Code, rec.Body.String())
	}
}

func TestMalformedBodyIsBadRequest(t *testing.T) {
	server := testServer(t)
	rec := post(t, server.Handler(), "/api/analyze", "{not json")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400: %s", rec.Code, rec.Body.String())
	}
	var body errorBody
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("error body is not JSON: %v", err)
	}
	if body.Error == "" {
		t.Error("error body must carry a message")
	}
}

func TestContextLinesAreClamped(t *testing.T) {
	if got := (input{Context: intPtr(-5)}).contextLines(); got != 0 {
		t.Errorf("negative context = %d, want 0", got)
	}
	if got := (input{Context: intPtr(99)}).contextLines(); got != 3 {
		t.Errorf("context 99 = %d, want the 3-line ceiling", got)
	}
	if got := (input{}).contextLines(); got != 1 {
		t.Errorf("default context = %d, want 1", got)
	}
}

func TestResponsesAreNotCached(t *testing.T) {
	server := testServer(t)
	for _, path := range []string{"/api/health", "/api/targets"} {
		rec := get(t, server.Handler(), path)
		if got := rec.Header().Get("Cache-Control"); got != "no-store" {
			t.Errorf("%s cache-control = %q, want no-store", path, got)
		}
	}
}

func TestMarkdownHTMLEscapesInput(t *testing.T) {
	html := markdownToHTML("# <script>alert(1)</script>\n\n<img src=x onerror=alert(1)>")

	if strings.Contains(html, "<script>") {
		t.Error("html renderer emitted an executable script tag")
	}
	if strings.Contains(html, "<img") {
		t.Error("html renderer emitted raw html")
	}
	if !strings.Contains(html, "&lt;script&gt;") {
		t.Error("html renderer must escape, not drop, the content")
	}
}

func TestMarkdownHTMLRendersStructure(t *testing.T) {
	html := markdownToHTML(strings.Join([]string{
		"# Title",
		"",
		"> quoted summary",
		"",
		"| Field | Value |",
		"| --- | --- |",
		"| Severity | `HIGH` |",
		"",
		"- first",
		"- second",
		"",
		"```",
		"raw block",
		"```",
	}, "\n"))

	for _, want := range []string{"<h2", "<blockquote", "<table", "<th", "<td", "<ul", "<li", "<pre", "<code"} {
		if !strings.Contains(html, want) {
			t.Errorf("rendered html is missing %s:\n%s", want, html)
		}
	}
}

// TestMarkdownHTMLHandlesManyCodeSpans guards the placeholder scheme in inline():
// an earlier rune-based scheme collided past 26 spans.
func TestMarkdownHTMLHandlesManyCodeSpans(t *testing.T) {
	spans := make([]string, 0, 40)
	for i := 0; i < 40; i++ {
		spans = append(spans, "`code"+string(rune('a'+i%26))+string(rune('a'+i/26))+"`")
	}
	html := markdownToHTML(strings.Join(spans, " "))
	if strings.Contains(html, "\x00") {
		t.Error("html renderer leaked a code placeholder")
	}
	if got, want := strings.Count(html, "<code>"), 40; got != want {
		t.Errorf("code spans = %d, want %d", got, want)
	}
}

func TestShellQuoteRoundTrips(t *testing.T) {
	for _, value := range []string{"plain", "with space", "it's", `a"b`} {
		quoted := shellQuote(value)
		if !strings.HasPrefix(quoted, "'") || !strings.HasSuffix(quoted, "'") {
			t.Errorf("shellQuote(%q) = %q, want single quotes", value, quoted)
		}
	}
	if got, want := shellQuote("it's"), `'it'\''s'`; got != want {
		t.Errorf("shellQuote(\"it's\") = %q, want %q", got, want)
	}
}

func intPtr(v int) *int { return &v }

// customRules is a valid rules document that changes one weight, so a report
// built with it is distinguishable from the repository rules.
func customRules() map[string]any {
	return map[string]any{
		"version":                  "1.0.0",
		"min_tokens_for_duplicate": 5,
		"max_allowed_branches":     4,
		"max_allowed_depth":        3,
		"safe_literals":            []string{`""`, "''", "-1", "0", "1", "false", "none", "null", "true"},
		"weights":                  map[string]int{"DUPLICATE_BUSINESS_RULE": 10, "HIGH_COMPLEXITY": 15, "MAGIC_LITERAL": 8},
		"thresholds":               map[string]int{"medium": 25, "high": 50},
	}
}

// TestSandboxRulesReachEveryReproduceCommand guards the honesty of the replay
// hint: a report built from sandbox rules must not tell the reviewer to replay
// it with the repository rules.json, which would print a different score.
func TestSandboxRulesReachEveryReproduceCommand(t *testing.T) {
	// A live engine is required now that captured reports refuse sandbox rules.
	handler := engineServer(t).Handler()

	cases := []struct {
		name string
		path string
		body map[string]any
	}{
		{"analyze", "/api/analyze", map[string]any{"target": "greenci/testdata/patch_b"}},
		{"export-markdown", "/api/export/markdown?preview=1", map[string]any{"target": "greenci/testdata/patch_b"}},
		{"compare", "/api/compare", map[string]any{
			"target_a": "greenci/testdata/patch_a",
			"target_b": "greenci/testdata/patch_b",
		}},
		{"verify", "/api/verify", map[string]any{"target": "greenci/testdata/patch_b", "runs": 2}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			body := tc.body
			body["custom_rules"] = customRules()
			rec := post(t, handler, tc.path, body)
			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
			}
			payload := decode[struct {
				Reproduce string `json:"reproduce_command"`
				Markdown  string `json:"markdown"`
			}](t, rec)

			command := payload.Reproduce
			if tc.name == "export-markdown" {
				command = payload.Markdown
			}
			if !strings.Contains(command, "--rules 'custom-rules.json'") {
				t.Errorf("%s: command = %q, want the sandbox rules file", tc.name, command)
			}
			if strings.Contains(command, "--rules 'rules.json'") {
				t.Errorf("%s: command = %q, must not replay with the repository rules", tc.name, command)
			}
		})
	}
}

// fakeEngineScript is a stand-in analyzer: it answers --help so the server can
// probe it, and otherwise prints a report whose content depends on the rules file
// it was handed. That makes "did these rules reach the engine?" observable
// without Python.
const fakeEngineScript = `#!/bin/sh
for arg in "$@"; do
	if [ "$arg" = "--help" ]; then
		echo "fake analyzer"
		exit 0
	fi
done

rules=""
previous=""
for arg in "$@"; do
	if [ "$previous" = "--rules" ]; then
		rules="$arg"
	fi
	previous="$arg"
done

if [ -n "$rules" ] && grep -q '"duplicate"[[:space:]]*:[[:space:]]*false' "$rules" 2>/dev/null; then
	cat <<'JSON'
{"risk_score":0,"risk_level":"LOW","metrics":{},"findings":[]}
JSON
	exit 0
fi

cat <<'JSON'
{"risk_score":74,"risk_level":"HIGH","metrics":{"duplication_count":1},"findings":[
{"rule_id":"DUPLICATE_BUSINESS_RULE","rule_hash":"9ebed29e074609a4","severity":"HIGH","weight":74,
 "message":"Duplicated business rule (2 definitions)","business_rule":"(LOGIC_OP:&&)",
 "rule_definitions":2,"entry_points":["batch","submitApi"],
 "location":{"file":"src/api.ts","start_line":4,"end_line":4},
 "related_locations":[{"file":"src/batch.ts","start_line":2,"end_line":2}]}]}
JSON
`

// engineServer is testServer with a live (fake) analyzer, so requests take the
// engine path instead of the captured-fixture fallback.
func engineServer(t *testing.T) *Server {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the fake engine is a POSIX shell script")
	}

	root := testWorkspace(t)
	script := filepath.Join(root, "fake-engine.sh")
	if err := os.WriteFile(script, []byte(fakeEngineScript), 0o755); err != nil {
		t.Fatalf("writing fake engine: %v", err)
	}

	server, err := New(Options{
		Workspace: root,
		RulesPath: "rules.json",
		EngineCmd: script,
		Demo: []DemoTarget{
			{Path: "greenci/testdata/patch_a", Label: "Patch A (clean)"},
			{Path: "greenci/testdata/patch_b", Label: "Patch B (risky)"},
		},
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if status := server.engineStatus(); !status.Available {
		t.Fatalf("fake engine not available: %s", status.Detail)
	}
	return server
}

func verifyHashes(t *testing.T, handler http.Handler, body map[string]any) (bool, []string) {
	t.Helper()
	rec := post(t, handler, "/api/verify", body)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	payload := decode[struct {
		Identical bool `json:"identical"`
		Runs      []struct {
			SHA256 string `json:"sha256"`
		} `json:"runs"`
	}](t, rec)

	hashes := make([]string, 0, len(payload.Runs))
	for _, run := range payload.Runs {
		hashes = append(hashes, run.SHA256)
	}
	return payload.Identical, hashes
}

// TestVerifyHashesTheSandboxRules proves the determinism tab re-runs the chain
// that is on screen. A verifier that ignored custom_rules would report a green
// N/N for a report nobody produced.
func TestVerifyHashesTheSandboxRules(t *testing.T) {
	handler := engineServer(t).Handler()

	plainIdentical, plain := verifyHashes(t, handler, map[string]any{
		"target": "greenci/testdata/patch_b",
		"runs":   2,
	})
	if !plainIdentical {
		t.Error("the same rules must verify deterministically")
	}

	sandboxIdentical, custom := verifyHashes(t, handler, map[string]any{
		"target":       "greenci/testdata/patch_b",
		"runs":         2,
		"custom_rules": map[string]any{"duplicate": false},
	})
	if !sandboxIdentical {
		t.Error("sandbox rules must verify deterministically too")
	}
	if len(plain) == 0 || len(custom) == 0 {
		t.Fatal("expected hashes for both rule sets")
	}
	if plain[0] == custom[0] {
		t.Errorf("both rule sets hashed to %s, want the sandbox run to hash differently", plain[0])
	}
}

// TestSimulateUsesSandboxRules proves the change simulator answers for the rules
// the session is running rather than quietly re-reading rules.json.
func TestSimulateUsesSandboxRules(t *testing.T) {
	handler := engineServer(t).Handler()

	rec := post(t, handler, "/api/simulate", map[string]any{"target": "greenci/testdata/patch_b"})
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	if plain := decode[struct {
		Available bool `json:"available"`
	}](t, rec); !plain.Available {
		t.Fatal("baseline rules should find the duplicated rule")
	}

	rec = post(t, handler, "/api/simulate", map[string]any{
		"target":       "greenci/testdata/patch_b",
		"custom_rules": map[string]any{"duplicate": false},
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	custom := decode[struct {
		Available bool   `json:"available"`
		Summary   string `json:"summary"`
	}](t, rec)
	if custom.Available {
		t.Errorf("simulator still found a rule (%q); it must use the sandbox rules", custom.Summary)
	}
}

// TestSandboxRulesRefusedOnCapturedReports pins the honesty rule for fixture
// mode: a captured report was produced with the repository rules, so reusing it
// under different rules would display a score those rules never produced.
// Every endpoint that accepts custom_rules must enforce it, otherwise a route
// could quietly replay repository-rule bytes under a sandbox label.
func TestSandboxRulesRefusedOnCapturedReports(t *testing.T) {
	handler := testServer(t).Handler()

	cases := []struct {
		name string
		path string
		body map[string]any
	}{
		{"analyze", "/api/analyze", map[string]any{}},
		{"compare", "/api/compare", map[string]any{"target_b": "greenci/testdata/patch_a"}},
		{"verify", "/api/verify", map[string]any{"runs": 2}},
		{"simulate", "/api/simulate", map[string]any{}},
		{"export-markdown", "/api/export/markdown?preview=1", map[string]any{}},
		{"export-sarif", "/api/export/sarif", map[string]any{}},
		{"export-json", "/api/export/json", map[string]any{}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Only patch_b has a captured report, so compare puts it on the
			// left: the guard must trip on the first analysis, not halfway.
			rec := post(t, handler, tc.path, mergeBody(tc.body, map[string]any{
				"target":       "greenci/testdata/patch_b",
				"target_a":     "greenci/testdata/patch_b",
				"custom_rules": customRules(),
			}))
			if rec.Code != http.StatusUnprocessableEntity {
				t.Fatalf("status = %d, want 422: %s", rec.Code, rec.Body.String())
			}
			body := decode[struct {
				Error  string `json:"error"`
				Detail string `json:"detail"`
			}](t, rec)
			if !strings.Contains(body.Detail, "captured report") {
				t.Errorf("detail = %q, want it to name the captured report", body.Detail)
			}
			if !strings.Contains(body.Detail, "live analyzer") {
				t.Errorf("detail = %q, want it to say a live analyzer is required", body.Detail)
			}
		})
	}
}

// TestSandboxRulesAllowedOnLiveAnalyzer is the other half of the guard: the
// same request must succeed when the analyzer is live, so the 422 can never be
// satisfied by refusing sandbox rules outright.
func TestSandboxRulesAllowedOnLiveAnalyzer(t *testing.T) {
	handler := engineServer(t).Handler()

	rec := post(t, handler, "/api/analyze", map[string]any{
		"target":       "greenci/testdata/patch_b",
		"custom_rules": customRules(),
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	body := decode[struct {
		Source   string   `json:"source"`
		Warnings []string `json:"warnings"`
	}](t, rec)
	if body.Source != SourceEngine {
		t.Errorf("source = %q, want %q", body.Source, SourceEngine)
	}
	for _, warning := range body.Warnings {
		if strings.Contains(warning, "captured report") {
			t.Errorf("warning = %q, want no fixture fallback under a live analyzer", warning)
		}
	}
}

// uploadRequest is the multipart attach request the dashboard sends.
func uploadRequest(t *testing.T, handler http.Handler, files map[string]string, origin string) *httptest.ResponseRecorder {
	t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	for name, content := range files {
		part, err := writer.CreateFormFile("file", name)
		if err != nil {
			t.Fatalf("building multipart part: %v", err)
		}
		if _, err := part.Write([]byte(content)); err != nil {
			t.Fatalf("writing multipart part: %v", err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("closing multipart writer: %v", err)
	}

	req := httptest.NewRequest(http.MethodPost, "/api/targets/upload", &body)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

func uploadOne(t *testing.T, handler http.Handler, name, content string) UploadResponse {
	t.Helper()
	rec := uploadRequest(t, handler, map[string]string{name: content}, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("upload status = %d: %s", rec.Code, rec.Body.String())
	}
	return decode[UploadResponse](t, rec)
}

// TestUploadRunsTheWholePipeline is the point of the feature: a file the user
// attaches becomes a target the entire pipeline can run on, and the report names
// that file rather than the storage directory.
func TestUploadRunsTheWholePipeline(t *testing.T) {
	handler := engineServer(t).Handler()

	uploaded := uploadOne(t, handler, "api.ts", "export const rate = a * b;\n")
	if uploaded.Target.Kind != "upload" {
		t.Errorf("kind = %q, want upload", uploaded.Target.Kind)
	}
	if uploaded.Target.Label != "api.ts" {
		t.Errorf("label = %q, want the attached file name", uploaded.Target.Label)
	}
	if len(uploaded.Files) != 1 || uploaded.Files[0] != "api.ts" {
		t.Errorf("files = %v, want [api.ts]", uploaded.Files)
	}

	rec := post(t, handler, "/api/analyze", map[string]any{"target": uploaded.Target.Path})
	if rec.Code != http.StatusOK {
		t.Fatalf("analyze status = %d: %s", rec.Code, rec.Body.String())
	}
	analysis := decode[AnalyzeResponse](t, rec)
	if analysis.Source != SourceEngine {
		t.Errorf("source = %q, want engine", analysis.Source)
	}
	if analysis.Report.TargetPath != "api.ts" {
		t.Errorf("target_path = %q, want the file name", analysis.Report.TargetPath)
	}

	// Every consumer must answer for the attached patch, not just analyze.
	for _, endpoint := range []string{"/api/export/sarif", "/api/export/json", "/api/export/markdown", "/api/simulate"} {
		if got := post(t, handler, endpoint, map[string]any{"target": uploaded.Target.Path}); got.Code != http.StatusOK {
			t.Errorf("%s status = %d: %s", endpoint, got.Code, got.Body.String())
		}
	}

	compare := post(t, handler, "/api/compare", map[string]any{
		"target_a": uploaded.Target.Path,
		"target_b": "greenci/testdata/patch_b",
	})
	if compare.Code != http.StatusOK {
		t.Fatalf("compare status = %d: %s", compare.Code, compare.Body.String())
	}
}

// TestUploadListsTargetAndInvalidatesOnReattach pins the two behaviours the UI
// leans on: the new target is listed, and attaching the same file again yields a
// different path so no cached report can survive it.
func TestUploadListsTargetAndInvalidatesOnReattach(t *testing.T) {
	handler := engineServer(t).Handler()

	first := uploadOne(t, handler, "batch.ts", "const x = 1;\n")
	second := uploadOne(t, handler, "batch.ts", "const x = 1;\n")

	if first.Target.Path == second.Target.Path {
		t.Fatalf("re-attaching reused the path %q; every cached report would survive it", first.Target.Path)
	}

	listed := decode[struct {
		Targets []Target `json:"targets"`
	}](t, get(t, handler, "/api/targets"))
	if len(listed.Targets) == 0 {
		t.Fatal("GET /api/targets returned nothing")
	}
	if listed.Targets[0].Path != second.Target.Path {
		t.Errorf("first target = %q, want the newest attachment %q", listed.Targets[0].Path, second.Target.Path)
	}

	found := false
	for _, target := range listed.Targets {
		if target.Path == first.Target.Path {
			found = true
		}
	}
	if !found {
		t.Errorf("the first attachment %q disappeared from the list", first.Target.Path)
	}
}

// TestUploadAcceptsOneOrTwoFiles pins the contract the dashboard relies on: one
// file is one patch, two files are one patch made of two files (the comparison
// the dashboard offers). A third file is refused rather than silently widening
// what the report is about.
func TestUploadAcceptsOneOrTwoFiles(t *testing.T) {
	handler := engineServer(t).Handler()

	rec := uploadRequest(t, handler, map[string]string{"api.ts": "const x = 1;\n", "batch.ts": "const y = 2;\n"}, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("two-file upload status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	uploaded := decode[UploadResponse](t, rec)
	if len(uploaded.Files) != 2 {
		t.Errorf("files = %v, want both stored names", uploaded.Files)
	}
	if len(uploaded.Target.Files) != 2 {
		t.Errorf("target.files = %v, want the list to survive the round-trip", uploaded.Target.Files)
	}
	if uploaded.Target.Label != uploaded.Files[0]+" +1" {
		t.Errorf("label = %q, want %q", uploaded.Target.Label, uploaded.Files[0]+" +1")
	}

	rec = uploadRequest(t, handler, map[string]string{
		"a.ts": "const a = 1;\n", "b.ts": "const b = 2;\n", "c.ts": "const c = 3;\n",
	}, "")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("three-file upload status = %d, want 400: %s", rec.Code, rec.Body.String())
	}
	if body := decode[errorBody](t, rec); !strings.Contains(body.Error, "too many files") {
		t.Errorf("error = %q, want it to explain the two-file limit", body.Error)
	}
}

// TestTwoFileAttachReportsCrossFileDuplicates is what the combined mode of the
// dashboard shows: one analysis over both attached files, so a rule duplicated
// between them is one cluster rather than two clean files.
func TestTwoFileAttachReportsCrossFileDuplicates(t *testing.T) {
	server := engineServer(t)
	handler := server.Handler()

	rec := uploadRequest(t, handler, map[string]string{"api.ts": "const x = 1;\n", "batch.ts": "const y = 2;\n"}, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("upload status = %d: %s", rec.Code, rec.Body.String())
	}
	uploaded := decode[UploadResponse](t, rec)
	if !uploaded.Target.IsComparison() {
		t.Fatalf("target.files = %v, want a two-file target", uploaded.Target.Files)
	}

	// The report names both files instead of the storage directory, because the
	// storage directory is not something the user can act on.
	if got := server.displayTarget(uploaded.Target.Path); got != uploaded.Files[0]+" + "+uploaded.Files[1] {
		t.Errorf("displayTarget = %q, want both file names", got)
	}

	// One side of the comparison is one file inside the attached directory.
	side := uploaded.Target.Path + "/" + uploaded.Files[0]
	analyzed := post(t, handler, "/api/analyze", map[string]any{"target": side})
	if analyzed.Code != http.StatusOK {
		t.Fatalf("analyze one side status = %d: %s", analyzed.Code, analyzed.Body.String())
	}
	if got := decode[AnalyzeResponse](t, analyzed).Report.TargetPath; got != uploaded.Files[0] {
		t.Errorf("target_path = %q, want the single file name", got)
	}

	if got := server.comparisonLabels(side, uploaded.Target.Path+"/"+uploaded.Files[1]); got != [2]string{uploaded.Files[0], uploaded.Files[1]} {
		t.Errorf("labels = %v, want the two attached file names", got)
	}
}

func TestUploadRejectsUnsupportedTypes(t *testing.T) {
	handler := engineServer(t).Handler()

	rec := uploadRequest(t, handler, map[string]string{"notes.txt": "hello"}, "")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400: %s", rec.Code, rec.Body.String())
	}
	if body := decode[errorBody](t, rec); !strings.Contains(body.Detail, "accepted") {
		t.Errorf("detail = %q, want it to list the accepted extensions", body.Detail)
	}
}

func TestUploadRejectsCrossOriginRequests(t *testing.T) {
	handler := engineServer(t).Handler()

	rec := uploadRequest(t, handler, map[string]string{"api.ts": "x"}, "http://evil.example")
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403: %s", rec.Code, rec.Body.String())
	}
}

// TestUploadNeedsLiveAnalyzer keeps the failure honest: a file that was never
// analyzed has no captured report, so fixture mode cannot pretend to run it.
func TestUploadNeedsLiveAnalyzer(t *testing.T) {
	handler := testServer(t).Handler()

	rec := uploadRequest(t, handler, map[string]string{"api.ts": "x"}, "")
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want 422: %s", rec.Code, rec.Body.String())
	}
	if body := decode[errorBody](t, rec); !strings.Contains(body.Error, "live analyzer") {
		t.Errorf("error = %q, want it to explain the analyzer requirement", body.Error)
	}
}

func TestComparisonNamesColumnsAfterTheComparedPatches(t *testing.T) {
	handler := engineServer(t).Handler()

	uploaded := uploadOne(t, handler, "risk.ts", "const x = 1;\n")
	rec := post(t, handler, "/api/compare", map[string]any{
		"target_a": uploaded.Target.Path,
		"target_b": "greenci/testdata/patch_b",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}

	payload := decode[struct {
		Comparison struct {
			Verdict string `json:"verdict"`
		} `json:"comparison"`
	}](t, rec)
	if strings.TrimSpace(payload.Comparison.Verdict) == "" {
		t.Fatal("verdict is empty")
	}
	// The comparison must describe the patches that were compared. The fake
	// engine returns the same report for both sides, so the verdict is the
	// "equivalent" branch; what matters here is that it never names a bundled
	// demo the user is not looking at.
	if strings.Contains(payload.Comparison.Verdict, "Patch A") {
		t.Errorf("verdict = %q, still names the bundled Patch A", payload.Comparison.Verdict)
	}
}

// TestComparisonLabelsUseTheAttachedFileName pins the naming rule directly: it
// is the only thing that decides whether a verdict says "prefer api.ts" or
// "prefer Patch A".
func TestComparisonLabelsUseTheAttachedFileName(t *testing.T) {
	server := engineServer(t)
	attached := uploadOne(t, server.Handler(), "api.ts", "const x = 1;\n")

	if got := server.displayName(attached.Target.Path); got != "api.ts" {
		t.Errorf("displayName(upload) = %q, want the file name", got)
	}
	// engineServer's demo targets carry labels, exactly as the repository's do.
	if got := server.displayName("greenci/testdata/patch_b"); got != "Patch B (risky)" {
		t.Errorf("displayName(labelled fixture) = %q, want the demo label", got)
	}

	labels := server.comparisonLabels(attached.Target.Path, "greenci/testdata/patch_b")
	// The bundled label trims to "Patch B", which is also the column heading, so
	// a mixed comparison names both sides unambiguously instead.
	if labels != [2]string{"api.ts", "patch_b"} {
		t.Errorf("labels = %v, want the attached name and the patch directory", labels)
	}

	if got := server.comparisonLabels("greenci/testdata/patch_a", "greenci/testdata/patch_b"); got != [2]string{"Patch A (clean)", "Patch B (risky)"} {
		t.Errorf("labels = %v, want the bundled demo labels", got)
	}
	// Same file attached twice: indistinguishable by name, so the columns fall
	// back to their headings rather than showing a verdict about "api.ts".
	other := uploadOne(t, server.Handler(), "api.ts", "const y = 2;\n")
	if got := server.comparisonLabels(attached.Target.Path, other.Target.Path); got != [2]string{"Patch A", "Patch B"} {
		t.Errorf("labels = %v, want the fallback headings for two attachments", got)
	}
}

// TestUploadSlugifiesDirectory keeps the storage path a plain workspace path: a
// file name can never introduce a separator or a traversal.
func TestUploadSlugifiesDirectory(t *testing.T) {
	handler := engineServer(t).Handler()

	uploaded := uploadOne(t, handler, "my ..patch.ts", "const x = 1;\n")
	if strings.Contains(uploaded.Target.Path, "..") {
		t.Errorf("path = %q, must not contain a traversal", uploaded.Target.Path)
	}
	if !strings.HasPrefix(uploaded.Target.Path, uploadsDir+"/") {
		t.Errorf("path = %q, want it under %s", uploaded.Target.Path, uploadsDir)
	}
}

func TestUploadIsRemovedOnClose(t *testing.T) {
	server := engineServer(t)
	uploaded := uploadOne(t, server.Handler(), "api.ts", "const x = 1;\n")

	root := filepath.Join(server.workspace, filepath.FromSlash(uploadsDir))
	if _, err := os.Stat(root); err != nil {
		t.Fatalf("attachment directory missing before Close: %v", err)
	}
	if err := server.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if _, err := os.Stat(filepath.Join(server.workspace, filepath.FromSlash(uploaded.Target.Path))); !os.IsNotExist(err) {
		t.Errorf("attachment %q survived Close", uploaded.Target.Path)
	}
}

// mergeBody returns base with overlay applied, without mutating the table entry
// (subtests run sequentially but a shared map would leak between them).
func mergeBody(base, overlay map[string]any) map[string]any {
	merged := make(map[string]any, len(base)+len(overlay))
	for key, value := range base {
		merged[key] = value
	}
	for key, value := range overlay {
		merged[key] = value
	}
	return merged
}
