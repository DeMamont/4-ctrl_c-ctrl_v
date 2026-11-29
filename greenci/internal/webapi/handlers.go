package webapi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"greenci/internal/greenci"
)

// AnalyzeResponse is the payload of a single analysis: the canonical report
// plus the gate decision, provenance and reproduction command.
type AnalyzeResponse struct {
	Report           greenci.FinalReport `json:"report"`
	SHA256           string              `json:"sha256"`
	Source           string              `json:"source"`
	Gate             gate                `json:"gate"`
	ReproduceCommand string              `json:"reproduce_command"`
	Warnings         []string            `json:"warnings"`
}

func (s *Server) handleTargets(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"targets": s.Targets(),
		"engine":  s.engineStatus(),
	})
}

func (s *Server) handleRules(w http.ResponseWriter, _ *http.Request) {
	data, err := os.ReadFile(s.rulesPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			// The analyzer ships defaults when rules.json is absent; say so
			// rather than failing the whole Rules tab.
			writeJSON(w, http.StatusOK, map[string]any{
				"path":     filepath.ToSlash(s.rulesPath),
				"exists":   false,
				"content":  nil,
				"sha256":   "",
				"defaults": true,
				"engine":   s.engineStatus(),
				"note":     "rules.json is not present; the analyzer uses its built-in defaults",
			})
			return
		}
		writeError(w, http.StatusInternalServerError, "reading rules.json", err.Error())
		return
	}

	var decoded map[string]any
	valid := jsonUnmarshal(data, &decoded) == nil
	sum := sha256.Sum256(data)
	writeJSON(w, http.StatusOK, map[string]any{
		"path":     relativeTo(s.workspace, s.rulesPath),
		"exists":   true,
		"valid":    valid,
		"content":  decoded,
		"raw":      string(data),
		"sha256":   hex.EncodeToString(sum[:]),
		"engine":   s.engineStatus(),
		"defaults": false,
	})
}

func (s *Server) handleAnalyze(w http.ResponseWriter, r *http.Request) {
	var in input
	if !decodeBody(w, r, &in) {
		return
	}

	result, gateInfo, err := s.runAnalysis(r.Context(), in, in.Target)
	if err != nil {
		writePipelineError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, AnalyzeResponse{
		Report:           result.Report,
		SHA256:           result.SHA256,
		Source:           result.Source,
		Gate:             gateInfo,
		ReproduceCommand: reproduceCommand(result.Rel, in.contextLines(), gateInfo.FailOn, hasCustomRules(in.CustomRules)),
		Warnings:         nonNil(result.Warnings),
	})
}

// CompareResponse mirrors greenci.ComparisonReport, which is the CLI's own
// comparison contract.
type CompareResponse struct {
	Comparison greenci.ComparisonReport `json:"comparison"`
	Source     struct {
		A string `json:"a"`
		B string `json:"b"`
	} `json:"source"`
	ReproduceCommand string   `json:"reproduce_command"`
	Warnings         []string `json:"warnings"`
}

func (s *Server) handleCompare(w http.ResponseWriter, r *http.Request) {
	var in input
	if !decodeBody(w, r, &in) {
		return
	}
	if strings.TrimSpace(in.TargetA) == "" || strings.TrimSpace(in.TargetB) == "" {
		writeError(w, http.StatusBadRequest, "target_a and target_b are required", "")
		return
	}

	left, _, err := s.runAnalysis(r.Context(), in, in.TargetA)
	if err != nil {
		writePipelineError(w, fmt.Errorf("building %s: %w", in.TargetA, err))
		return
	}
	right, _, err := s.runAnalysis(r.Context(), in, in.TargetB)
	if err != nil {
		writePipelineError(w, fmt.Errorf("building %s: %w", in.TargetB, err))
		return
	}

	comparison := greenci.Comparison{
		Left:   left.Report,
		Right:  right.Report,
		Labels: s.comparisonLabels(left.Rel, right.Rel),
	}

	resp := CompareResponse{
		ReproduceCommand: reproduceCompareCommand(left.Rel, right.Rel, hasCustomRules(in.CustomRules), in.contextLines()),
		Warnings:         nonNil(append(append([]string{}, left.Warnings...), right.Warnings...)),
	}
	resp.Source.A = left.Source
	resp.Source.B = right.Source

	payload, err := comparison.ToJSON()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "rendering comparison", err.Error())
		return
	}
	// Decode the canonical bytes so the response is byte-identical to
	// `--compare --out` instead of a second, hand-built shape.
	if err := jsonUnmarshal(payload, &resp.Comparison); err != nil {
		writeError(w, http.StatusInternalServerError, "decoding comparison", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

// VerifyRun is one iteration of the determinism proof.
type VerifyRun struct {
	Run        int    `json:"run"`
	SHA256     string `json:"sha256"`
	DurationMS int64  `json:"duration_ms"`
}

// VerifyResponse answers "is this reproducible?" with the same rule the CLI
// uses: exit 0 when every hash matches, exit 3 on drift.
type VerifyResponse struct {
	Runs             []VerifyRun `json:"runs"`
	RunsCount        int         `json:"runs_count"`
	Identical        bool        `json:"identical"`
	DistinctHashes   []string    `json:"distinct_hashes"`
	ExitCode         int         `json:"exit_code"`
	Source           string      `json:"source"`
	ReproduceCommand string      `json:"reproduce_command"`
	Warnings         []string    `json:"warnings"`
}

func (s *Server) handleVerify(w http.ResponseWriter, r *http.Request) {
	var in input
	if !decodeBody(w, r, &in) {
		return
	}

	runs := in.Runs
	if runs < 2 {
		runs = 2
	}
	if runs > 10 {
		runs = 10
	}

	resp := VerifyResponse{Runs: make([]VerifyRun, 0, runs), RunsCount: runs, Identical: true, ExitCode: 0}
	seen := make(map[string]struct{}, runs)

	for i := 1; i <= runs; i++ {
		start := time.Now()
		// A brand-new engine process and snippet reader per iteration: nothing
		// from run 1 may leak into run 2.
		result, _, err := s.runAnalysis(r.Context(), in, in.Target)
		if err != nil {
			writePipelineError(w, fmt.Errorf("run %d/%d: %w", i, runs, err))
			return
		}
		elapsed := time.Since(start)

		resp.Runs = append(resp.Runs, VerifyRun{Run: i, SHA256: result.SHA256, DurationMS: elapsed.Milliseconds()})
		resp.Source = result.Source
		resp.Warnings = append(resp.Warnings, result.Warnings...)
		if _, ok := seen[result.SHA256]; !ok {
			seen[result.SHA256] = struct{}{}
		}
	}

	resp.Identical = len(seen) == 1
	resp.ExitCode = 0
	resp.DistinctHashes = make([]string, 0, len(seen))
	for _, run := range resp.Runs {
		if !slices.Contains(resp.DistinctHashes, run.SHA256) {
			resp.DistinctHashes = append(resp.DistinctHashes, run.SHA256)
		}
	}
	if !resp.Identical {
		resp.ExitCode = 3
	}
	resp.ReproduceCommand = reproduceVerifyCommand(in.Target, in.contextLines(), resp.RunsCount, hasCustomRules(in.CustomRules))
	resp.Warnings = nonNil(resp.Warnings)
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleExportMarkdown(w http.ResponseWriter, r *http.Request) {
	var in input
	if !decodeBody(w, r, &in) {
		return
	}
	result, _, err := s.runAnalysis(r.Context(), in, in.Target)
	if err != nil {
		writePipelineError(w, err)
		return
	}

	markdown := greenci.ToMarkdown(result.Report, greenci.MarkdownOptions{
		JSONHash:         result.SHA256,
		ReproduceCommand: reproduceCommand(result.Rel, in.contextLines(), gateFailOn(in), hasCustomRules(in.CustomRules)),
		VerifyRuns:       in.Runs,
	})

	// ?preview=1 returns the comment twice: the exact Markdown GitHub receives
	// and its HTML rendering, which is produced here so the frontend never has
	// to parse Markdown itself.
	if r.URL.Query().Get("preview") != "" {
		writeJSON(w, http.StatusOK, map[string]any{
			"markdown": string(markdown),
			"html":     markdownToHTML(string(markdown)),
			"filename": "review.md",
			"target":   result.Rel,
			"sha256":   result.SHA256,
			"source":   result.Source,
		})
		return
	}
	writeDownload(w, "text/markdown; charset=utf-8", "review.md", markdown)
}

func (s *Server) handleExportSARIF(w http.ResponseWriter, r *http.Request) {
	var in input
	if !decodeBody(w, r, &in) {
		return
	}
	result, _, err := s.runAnalysis(r.Context(), in, in.Target)
	if err != nil {
		writePipelineError(w, err)
		return
	}

	sarif, err := greenci.ToSARIF(result.Report)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "rendering SARIF", err.Error())
		return
	}
	writeDownload(w, "application/json; charset=utf-8", "report.sarif", sarif)
}

func (s *Server) handleExportJSON(w http.ResponseWriter, r *http.Request) {
	var in input
	if !decodeBody(w, r, &in) {
		return
	}
	result, _, err := s.runAnalysis(r.Context(), in, in.Target)
	if err != nil {
		writePipelineError(w, err)
		return
	}
	writeDownload(w, "application/json; charset=utf-8", "report.json", result.JSON)
}

// runAnalysis analyzes in.Target with the request's rules/context and computes
// the gate for in.FailOn.
func (s *Server) runAnalysis(ctx context.Context, in input, target string) (analysis, gate, error) {
	if strings.TrimSpace(target) == "" {
		return analysis{}, gate{}, errMissingTarget
	}
	result, err := s.analyze(ctx, target, in.CustomRules, in.contextLines())
	if err != nil {
		return analysis{}, gate{}, err
	}
	gateInfo, err := evaluateGate(result.Report, in.FailOn)
	if err != nil {
		return analysis{}, gate{}, err
	}
	return result, gateInfo, nil
}

// writePipelineError maps the three failure classes the UI cares about:
// bad input, a target outside the workspace, and a real engine error.
func writePipelineError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, errMissingTarget):
		writeError(w, http.StatusBadRequest, "target is required", "")
	case errors.Is(err, os.ErrNotExist):
		writeError(w, http.StatusNotFound, err.Error(), "")
	case isBadRequest(err):
		writeError(w, http.StatusBadRequest, err.Error(), "")
	default:
		writeError(w, http.StatusUnprocessableEntity, "analysis failed", err.Error())
	}
}

func isBadRequest(err error) bool {
	msg := err.Error()
	for _, fragment := range []string{
		"outside the workspace",
		"is not accessible",
		"is neither a file nor a directory",
		"must be a subdirectory",
		"target is required",
		"custom_rules must be",
		"invalid --fail-on",
		"contains a NUL byte",
	} {
		if strings.Contains(msg, fragment) {
			return true
		}
	}
	return false
}

func writeDownload(w http.ResponseWriter, contentType, filename string, body []byte) {
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Disposition", fmt.Sprintf("inline; filename=%q", filename))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(body)
}

// gateFailOn normalises the request's threshold for the review comment, which
// only needs to know whether a non-default gate was requested.
func gateFailOn(in input) string {
	threshold, err := greenci.ParseFailThreshold(in.FailOn)
	if err != nil || threshold == greenci.FailNever {
		return "none"
	}
	return in.FailOn
}

func hasCustomRules(raw []byte) bool {
	trimmed := strings.TrimSpace(string(raw))
	return trimmed != "" && trimmed != "null"
}

func nonNil(values []string) []string {
	if values == nil {
		return []string{}
	}
	return values
}

func relativeTo(root, p string) string {
	rel, err := filepath.Rel(root, p)
	if err != nil {
		return filepath.ToSlash(p)
	}
	return filepath.ToSlash(rel)
}
