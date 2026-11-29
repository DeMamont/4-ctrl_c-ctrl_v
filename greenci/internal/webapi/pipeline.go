package webapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"greenci/internal/greenci"
)

// input is the shared request shape of every pipeline endpoint.
type input struct {
	Target      string          `json:"target"`
	TargetA     string          `json:"target_a"`
	TargetB     string          `json:"target_b"`
	FailOn      string          `json:"fail_on"`
	Context     *int            `json:"context"`
	Runs        int             `json:"runs"`
	CustomRules json.RawMessage `json:"custom_rules"`
	// RulesLabel names a sandbox rules document so a report can say which one it
	// ran under. It never affects the analysis: the document itself is the rules.
	RulesLabel string `json:"rules_label"`
}

func (in input) contextLines() int {
	if in.Context == nil {
		return 1
	}
	// The CLI accepts any non-negative value; keep the UI honest about its own
	// 0..3 range so a hand-written request cannot blow the response up.
	return min(max(*in.Context, 0), 3)
}

// analysis is one completed pipeline run: everything an endpoint needs,
// produced exclusively by internal/greenci.
type analysis struct {
	Report   greenci.FinalReport
	JSON     []byte
	SHA256   string
	Warnings []string
	Source   string // "engine" | "fixture"
	Rel      string // workspace-relative target path
}

// analyze runs the full chain for one target: engine (or captured fixture),
// a fresh snippet reader, the builder and the canonical JSON.
//
// A fresh reader and fresh engine process per call is what keeps --verify-runs
// honest; nothing is cached between invocations.
func (s *Server) analyze(ctx context.Context, rawTarget string, customRules []byte, contextLines int) (analysis, error) {
	rel, abs, err := s.resolveTarget(rawTarget)
	if err != nil {
		return analysis{}, err
	}

	raw, rulesPath, provenance, err := s.loadRaw(ctx, rel, abs, customRules)
	if err != nil {
		return analysis{}, err
	}
	if rulesPath != "" {
		defer func() { _ = os.RemoveAll(filepath.Dir(rulesPath)) }()
	}

	reader, err := greenci.NewSnippetReader(abs)
	if err != nil {
		return analysis{}, err
	}

	report, warnings := greenci.Build(reader, raw, greenci.BuildOptions{
		DisplayTarget: s.displayTarget(rel),
		ContextLines:  contextLines,
	})
	data, hash, err := reportBytes(report)
	if err != nil {
		return analysis{}, err
	}
	if provenance.Detail != "" {
		warnings = append(warnings, provenance.Detail)
	}
	return analysis{
		Report:   report,
		JSON:     data,
		SHA256:   hash,
		Warnings: warnings,
		Source:   provenance.Source,
		Rel:      rel,
	}, nil
}

// displayTarget is the path echoed into the report. An attached patch is
// addressed by its directory but read as its files, so the report and its
// evidence say `api.ts` instead of the storage path the user never chose.
func (s *Server) displayTarget(rel string) string {
	if attached, ok := s.findUpload(rel); ok {
		return attached.DisplayPath()
	}
	// One file inside an attached directory is one side of a comparison: name
	// that file, not the directory it happens to be stored in.
	if name, ok := s.fileInUpload(rel); ok {
		return name
	}
	return rel
}

// loadRaw prefers the real analyzer and falls back to a captured report when
// the engine cannot produce one for this target on this host.
func (s *Server) loadRaw(ctx context.Context, rel, abs string, customRules []byte) (greenci.RawReport, string, provenance, error) {
	rulesPath, err := s.rulesFile(customRules)
	if err != nil {
		return greenci.RawReport{}, "", provenance{}, err
	}
	discardRules := func() {
		if rulesPath != s.rulesPath {
			_ = os.RemoveAll(filepath.Dir(rulesPath))
		}
	}

	status := s.engineStatus()
	var engineErr error
	if status.Available {
		raw, err := greenci.RunEngine(ctx, s.engineCmd, abs, rulesPath, s.timeout)
		if err == nil {
			discardRules()
			return raw, "", provenance{Source: SourceEngine}, nil
		}
		engineErr = err
	}

	if rawRel, ok := s.fallback[cleanRel(rel)]; ok && rawRel != "" {
		// A captured report was produced by the analyzer with the repository
		// rules. Reusing it under sandbox rules would show a score that those
		// rules never produced, so refuse instead of quietly ignoring them.
		if len(trimmedRules(customRules)) > 0 {
			discardRules()
			return greenci.RawReport{}, "", provenance{}, fmt.Errorf(
				"%w: %s is a captured report built with the repository rules", errFixtureNoRules, rel)
		}
		raw, err := greenci.LoadRawFile(filepath.Join(s.workspace, filepath.FromSlash(rawRel)))
		if err != nil {
			discardRules()
			return greenci.RawReport{}, "", provenance{}, fmt.Errorf("loading captured report %q: %w", rawRel, err)
		}
		discardRules()
		note := fmt.Sprintf("analyzer unavailable; using the captured report %s", rawRel)
		if engineErr != nil {
			note = fmt.Sprintf("analyzer failed (%v); using the captured report %s", engineErr, rawRel)
		}
		return raw, "", provenance{Source: SourceFixture, Detail: note}, nil
	}

	discardRules()
	if engineErr != nil {
		return greenci.RawReport{}, "", provenance{}, fmt.Errorf("analyzer failed for %s: %w", rel, engineErr)
	}
	if !status.Available {
		return greenci.RawReport{}, "", provenance{}, fmt.Errorf("no engine available for %s: %s", rel, status.Detail)
	}
	return greenci.RawReport{}, "", provenance{}, fmt.Errorf(
		"no captured report for %s - run the analyzer on this host to analyze it", rel)
}

var errFixtureNoRules = errors.New("sandbox rules need a live analyzer")

// trimmedRules normalises the raw custom_rules field: absent, empty and JSON
// null all mean "use the repository rules".
func trimmedRules(customRules []byte) string {
	trimmed := strings.TrimSpace(string(customRules))
	if trimmed == "null" {
		return ""
	}
	return trimmed
}

// rulesFile returns the path handed to --rules. A custom rules document is
// written to a private temp file so the repository's rules.json is never
// modified.
func (s *Server) rulesFile(customRules []byte) (string, error) {
	if len(trimmedRules(customRules)) == 0 {
		return s.rulesPath, nil
	}

	var probe map[string]any
	if err := json.Unmarshal(customRules, &probe); err != nil {
		return "", fmt.Errorf("custom_rules must be a JSON object: %w", err)
	}

	dir, err := os.MkdirTemp("", "greenci-rules-")
	if err != nil {
		return "", fmt.Errorf("creating temp rules directory: %w", err)
	}
	path := filepath.Join(dir, "rules.json")
	if err := os.WriteFile(path, customRules, 0o600); err != nil {
		_ = os.RemoveAll(dir)
		return "", fmt.Errorf("writing temp rules: %w", err)
	}
	return path, nil
}

// gate describes the --fail-on decision, computed by greenci's own policy code
// so the UI pill can never disagree with the CLI exit code.
type gate struct {
	FailOn             string `json:"fail_on"`
	GatePassed         bool   `json:"gate_passed"`
	ExitCode           int    `json:"exit_code"`
	Reason             string `json:"reason"`
	EffectiveRiskLevel string `json:"effective_risk_level"`
	EscalatingSeverity string `json:"escalating_severity"`
}

func evaluateGate(report greenci.FinalReport, failOn string) (gate, error) {
	threshold, err := greenci.ParseFailThreshold(failOn)
	if err != nil {
		return gate{}, err
	}

	g := gate{
		FailOn:             threshold.String(),
		GatePassed:         true,
		ExitCode:           0,
		EffectiveRiskLevel: report.EffectiveRiskLevel(),
		EscalatingSeverity: report.EscalatingSeverity(),
	}
	if threshold == greenci.FailNever {
		g.Reason = fmt.Sprintf("no threshold requested: the report is %s (%d/100) and always exits 0",
			report.RiskLevel, report.RiskScore)
		return g, nil
	}
	if !report.ExceedsThreshold(threshold) {
		g.Reason = fmt.Sprintf("risk %s is below --fail-on %s", g.EffectiveRiskLevel, g.FailOn)
		return g, nil
	}

	g.GatePassed = false
	g.ExitCode = 1
	// Mirror the CLI wording: naming only the report-wide level reads like a
	// contradiction when a single finding is what tripped the gate.
	if g.EscalatingSeverity != "" {
		g.Reason = fmt.Sprintf("finding severity %s meets --fail-on %s (report risk %s)",
			g.EscalatingSeverity, g.FailOn, report.RiskLevel)
		return g, nil
	}
	g.Reason = fmt.Sprintf("risk %s meets --fail-on %s", g.EffectiveRiskLevel, g.FailOn)
	return g, nil
}

// reproduceCommand is the one-line command that replays this exact run offline.
// It only carries flags that differ from the CLI defaults, so it stays short.
func reproduceCommand(rel string, contextLines int, failOn string, customRules bool) string {
	parts := []string{
		"docker run --rm --network none -v \"$PWD:/workspace\" greenci",
		"--target " + shellQuote(rel),
	}
	parts = append(parts, rulesArgs(customRules)...)
	if contextLines != 1 {
		parts = append(parts, fmt.Sprintf("--context %d", contextLines))
	}
	if failOn != "none" {
		parts = append(parts, "--fail-on "+failOn)
	}
	return withSandboxNote(strings.Join(parts, " "), customRules)
}

// reproduceCompareCommand replays a side-by-side gate offline.
func reproduceCompareCommand(left, right string, customRules bool, contextLines int) string {
	parts := []string{
		"docker run --rm --network none -v \"$PWD:/workspace\" greenci",
		"--target " + shellQuote(left),
		"--compare " + shellQuote(right),
	}
	parts = append(parts, rulesArgs(customRules)...)
	if contextLines != 1 {
		parts = append(parts, fmt.Sprintf("--context %d", contextLines))
	}
	return withSandboxNote(strings.Join(parts, " "), customRules)
}

// reproduceVerifyCommand replays the determinism proof offline.
func reproduceVerifyCommand(rel string, contextLines, runs int, customRules bool) string {
	parts := []string{
		"docker run --rm --network none -v \"$PWD:/workspace\" greenci",
		"--target " + shellQuote(rel),
		fmt.Sprintf("--verify-runs %d", runs),
	}
	parts = append(parts, rulesArgs(customRules)...)
	if contextLines != 1 {
		parts = append(parts, fmt.Sprintf("--context %d", contextLines))
	}
	return withSandboxNote(strings.Join(parts, " "), customRules)
}

func rulesArgs(customRules bool) []string {
	if !customRules {
		return nil
	}
	return []string{"--rules " + shellQuote(sandboxRulesName)}
}

// withSandboxNote keeps a reproduce command honest when the report was built
// from sandbox rules. Those rules live in a temp file that is deleted with the
// request, so naming the repository rules.json would replay a different report
// than the one being shown.
func withSandboxNote(command string, customRules bool) string {
	if !customRules {
		return command
	}
	return command + "  # sandbox rules: save them from the dashboard as " + sandboxRulesName
}

// sandboxRulesName is the file a reproduce command expects the sandbox rules to
// have been saved as; it is not a file the server writes.
const sandboxRulesName = "custom-rules.json"

// errMissingTarget lets the HTTP layer answer 400 instead of a pipeline error.
var errMissingTarget = errors.New("target is required")

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// provenance says where a report came from. Every response carries it so the
// dashboard can label a fixture-backed report instead of passing it off as a
// live scan.
type provenance struct {
	Source string
	Detail string
}

// SourceEngine and SourceFixture are the two report origins.
const (
	SourceEngine  = "engine"
	SourceFixture = "fixture"
)
