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
	Rules            rulesOrigin         `json:"rules"`
	ReproduceCommand string              `json:"reproduce_command"`
	Warnings         []string            `json:"warnings"`
}

// rulesOrigin says which document produced a report, so the dashboard can name
// the rules next to the score instead of only showing a hash.
type rulesOrigin struct {
	// Custom reports whether a sandbox document was sent with the request.
	Custom bool `json:"custom"`
	// Label names that document; the frontend supplies it, the server echoes it.
	Label string `json:"label,omitempty"`
	// Path is the repository file in effect when no document was sent.
	Path string `json:"path,omitempty"`
}

func (s *Server) handleTargets(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"targets": s.Targets(),
		"engine":  s.engineStatus(),
	})
}

// rulesPayload is the answer of GET /api/rules: the repository document as it
// is on disk, plus everything the dashboard needs to edit it — the defaults the
// analyzer would use without it, the effective document a run would see, and the
// catalogue of knobs that actually change a score.
type rulesPayload struct {
	Path string `json:"path"`
	// Exists reports whether rules.json is in this checkout.
	Exists bool `json:"exists"`
	// Valid is false when the file is not a JSON object; the analyzer then
	// silently falls back to its defaults, which is worth showing.
	Valid bool `json:"valid"`
	// Content is the parsed file, nil when absent or unparseable.
	Content map[string]any `json:"content"`
	// Raw is the file verbatim, the sandbox editor's starting text.
	Raw string `json:"raw"`
	// SHA256 is the hash of the bytes on disk.
	SHA256 string `json:"sha256"`
	// Defaults is true when nothing on disk is in effect.
	Defaults bool `json:"defaults"`
	// DefaultDocument is the rules document the analyzer uses when a key is
	// absent: the schema's defaults laid out by dot path.
	DefaultDocument map[string]any `json:"default_document"`
	// Effective is the value every field takes in a run: the file's value,
	// resolved through its aliases, or the default when it sets nothing. The
	// guided editor seeds itself from this, so an alias cannot make an input lie.
	Effective map[string]any `json:"effective"`
	Schema    []RulesField   `json:"schema"`
	Engine    EngineStatus   `json:"engine"`
	Note      string         `json:"note,omitempty"`
	Warnings  []string       `json:"warnings,omitempty"`
}

func (s *Server) handleRules(w http.ResponseWriter, _ *http.Request) {
	defaults := defaultRulesDocument()
	schema := rulesSchema()
	data, err := os.ReadFile(s.rulesPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			// The analyzer ships defaults when rules.json is absent; say so
			// rather than failing the whole Rules tab.
			writeJSON(w, http.StatusOK, rulesPayload{
				Path:            filepath.ToSlash(s.rulesPath),
				Exists:          false,
				Content:         nil,
				SHA256:          "",
				Defaults:        true,
				DefaultDocument: defaults,
				Effective:       defaults,
				Schema:          schema,
				Engine:          s.engineStatus(),
				Note:            "rules.json is not present; the analyzer uses its built-in defaults",
			})
			return
		}
		writeError(w, http.StatusInternalServerError, "reading rules.json", err.Error())
		return
	}

	var decoded map[string]any
	valid := jsonUnmarshal(data, &decoded) == nil
	if !valid {
		// A malformed file makes the analyzer fall back to its defaults with a
		// warning on stderr. Say it here instead of showing an editor that
		// pretends these values are in force.
		decoded = nil
	}
	sum := sha256.Sum256(data)
	payload := rulesPayload{
		Path:            relativeTo(s.workspace, s.rulesPath),
		Exists:          true,
		Valid:           valid,
		Content:         decoded,
		Raw:             string(data),
		SHA256:          hex.EncodeToString(sum[:]),
		Defaults:        false,
		DefaultDocument: defaults,
		Effective:       effectiveRulesDocument(decoded),
		Schema:          schema,
		Engine:          s.engineStatus(),
	}
	if !valid {
		payload.Warnings = []string{
			"rules.json is not a JSON object; the analyzer falls back to its built-in defaults for this run.",
		}
	}
	writeJSON(w, http.StatusOK, payload)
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
		Rules:            s.rulesOrigin(in),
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

// rulesOrigin describes the document a request ran under.
func (s *Server) rulesOrigin(in input) rulesOrigin {
	if hasCustomRules(in.CustomRules) {
		return rulesOrigin{Custom: true, Label: strings.TrimSpace(in.RulesLabel)}
	}
	return rulesOrigin{Path: relativeTo(s.workspace, s.rulesPath)}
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
