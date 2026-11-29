// Package webapi exposes the greenci pipeline over a small JSON HTTP API.
//
// Every number the dashboard shows comes from this package calling
// internal/greenci (or the real analyzer through greenci.RunEngine). The
// frontend formats, it never computes risk, never sorts findings and never
// renders Markdown/SARIF itself.
package webapi

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"greenci/internal/greenci"
)

// DefaultEngineTimeout bounds one analyzer run. The analyzer parses every file
// in the target, so a cold tree-sitter start deserves more than the CLI default.
const DefaultEngineTimeout = 60 * time.Second

// maxBodyBytes caps request bodies; a rules document is the only sizeable input.
const maxBodyBytes = 1 << 20

// Options configures the dashboard API. Every request path is resolved against
// Workspace, the single root the server may read from.
type Options struct {
	// Workspace is the repository root that targets are resolved against.
	Workspace string
	// RulesPath is the rules config passed to the engine (absolute or
	// workspace-relative). It is never modified by a request.
	RulesPath string
	// EngineCmd is the analyzer command, e.g. "python3 analyzer/main.py".
	EngineCmd string
	// EngineTimeout bounds a single analyzer run.
	EngineTimeout time.Duration
	// Demo lists the bundled patches the dashboard always offers, with the
	// captured report that stands in for a live scan. Optional: the repository
	// layout is used when it is empty.
	Demo []DemoTarget
	// Static serves the dashboard assets. Optional.
	Static http.Handler
}

// DemoTarget is one bundled patch. Fallback names a captured engine report, so
// the patch stays analyzable on a host where the analyzer cannot start.
type DemoTarget struct {
	Path     string
	Label    string
	Fallback string
}

// repositoryDemo is the layout of this repository (and of any checkout).
var repositoryDemo = []DemoTarget{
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
}

// EngineStatus tells the UI whether reports are produced by the real analyzer
// or by a captured fixture, so the interface can be honest about it.
type EngineStatus struct {
	Available bool   `json:"available"`
	Mode      string `json:"mode"` // "engine" | "fixture"
	Command   string `json:"command"`
	Detail    string `json:"detail,omitempty"`
}

// Server is the dashboard API.
type Server struct {
	workspace string
	rulesPath string
	engineCmd string
	timeout   time.Duration
	demo      []DemoTarget
	fallback  map[string]string
	static    http.Handler

	engineOnce sync.Once
	engine     EngineStatus

	// uploads are the files users attached this run, newest first. uploadSeq
	// numbers the directories so re-attaching the same file yields a new path.
	uploadsMu sync.Mutex
	uploads   []upload
	uploadSeq int
}

// New validates the configuration.
func New(opts Options) (*Server, error) {
	if strings.TrimSpace(opts.Workspace) == "" {
		return nil, fmt.Errorf("workspace root is required")
	}
	workspace, err := filepath.Abs(opts.Workspace)
	if err != nil {
		return nil, fmt.Errorf("resolving workspace %q: %w", opts.Workspace, err)
	}
	if resolved, err := filepath.EvalSymlinks(workspace); err == nil {
		workspace = resolved
	}
	info, err := os.Stat(workspace)
	if err != nil {
		return nil, fmt.Errorf("workspace %q is not accessible: %w", workspace, err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("workspace %q is not a directory", workspace)
	}

	rulesPath := strings.TrimSpace(opts.RulesPath)
	if rulesPath == "" {
		rulesPath = "rules.json"
	}
	if !filepath.IsAbs(rulesPath) {
		rulesPath = filepath.Join(workspace, rulesPath)
	}

	timeout := opts.EngineTimeout
	if timeout <= 0 {
		timeout = DefaultEngineTimeout
	}

	demo := opts.Demo
	if len(demo) == 0 {
		demo = repositoryDemo
	}

	fallback := make(map[string]string, len(demo))
	for _, entry := range demo {
		if strings.TrimSpace(entry.Fallback) == "" {
			continue
		}
		fallback[cleanRel(entry.Path)] = cleanRel(entry.Fallback)
	}

	server := &Server{
		workspace: workspace,
		rulesPath: filepath.Clean(rulesPath),
		engineCmd: strings.TrimSpace(opts.EngineCmd),
		timeout:   timeout,
		demo:      demo,
		fallback:  fallback,
		static:    opts.Static,
	}
	// The upload registry lives in memory, so anything on disk is from a dead run.
	server.pruneUploads()
	return server, nil
}

// Handler returns the routed API. Unknown /api/ paths return JSON, so a typo in
// a fetch never yields the SPA fallback HTML.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /api/health", s.handleHealth)
	mux.HandleFunc("GET /api/targets", s.handleTargets)
	mux.HandleFunc("GET /api/rules", s.handleRules)
	mux.HandleFunc("POST /api/analyze", s.handleAnalyze)
	mux.HandleFunc("POST /api/compare", s.handleCompare)
	mux.HandleFunc("POST /api/targets/upload", s.handleUpload)
	mux.HandleFunc("POST /api/verify", s.handleVerify)
	mux.HandleFunc("POST /api/simulate", s.handleSimulate)
	mux.HandleFunc("POST /api/export/markdown", s.handleExportMarkdown)
	mux.HandleFunc("POST /api/export/sarif", s.handleExportSARIF)
	mux.HandleFunc("POST /api/export/json", s.handleExportJSON)
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		writeError(w, http.StatusNotFound, "unknown endpoint", r.Method+" "+r.URL.Path)
	})

	if s.static != nil {
		mux.Handle("/", s.static)
	}
	return s.wrap(mux)
}

// wrap adds the two guarantees every response needs: a panic cannot kill the
// dashboard mid-demo, and no browser ever caches a report.
func (s *Server) wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		defer func() {
			if recovered := recover(); recovered != nil {
				log.Printf("webapi: panic serving %s %s: %v", r.Method, r.URL.Path, recovered)
				writeError(w, http.StatusInternalServerError, "internal error", fmt.Sprint(recovered))
			}
		}()
		next.ServeHTTP(w, r)
	})
}

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"status":    "ok",
		"workspace": s.workspace,
	})
}

func (s *Server) engineStatus() EngineStatus {
	s.engineOnce.Do(func() { s.engine = probeEngine(s.workspace, s.engineCmd) })
	return s.engine
}

// errorBody is the shape of every failed request, so the UI can surface the
// real engine stderr instead of a generic "request failed".
type errorBody struct {
	Error  string `json:"error"`
	Detail string `json:"detail,omitempty"`
}

func writeError(w http.ResponseWriter, status int, message, detail string) {
	writeJSON(w, status, errorBody{Error: message, Detail: detail})
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	body, err := marshal(payload)
	if err != nil {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"error":"encoding response"}`))
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write(body)
}

// marshal mirrors the CLI's JSON rendering (indented, no HTML escaping) so the
// response body is readable and code snippets keep `&&` and `=>`.
func marshal(v any) ([]byte, error) {
	var buf strings.Builder
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return []byte(buf.String()), nil
}

func decodeBody(w http.ResponseWriter, r *http.Request, dst any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	if err := dec.Decode(dst); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON request body", err.Error())
		return false
	}
	return true
}

func hashBytes(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// cleanRel normalises a workspace-relative path to forward slashes.
func cleanRel(p string) string {
	return filepath.ToSlash(filepath.Clean(filepath.FromSlash(strings.TrimSpace(p))))
}

// reportBytes renders the canonical JSON for a report, exactly as the CLI does.
func reportBytes(report greenci.FinalReport) ([]byte, string, error) {
	data, err := greenci.ToJSON(report)
	if err != nil {
		return nil, "", fmt.Errorf("rendering JSON: %w", err)
	}
	return data, hashBytes(data), nil
}
