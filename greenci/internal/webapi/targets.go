package webapi

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Target is one analyzable directory the dashboard offers.
type Target struct {
	// Path is the workspace-relative, forward-slash path used in every request.
	Path string `json:"path"`
	// Label is the short name shown in the UI.
	Label string `json:"label"`
	// Kind groups the target: "benchmark", "fixture" or "upload".
	Kind string `json:"kind"`
	// EngineReady reports whether the real analyzer can run on this target;
	// otherwise a captured fixture report is used.
	EngineReady bool `json:"engine_ready"`
	// Files names the stored files behind an attached target: one for a normal
	// analysis, two when the attach was meant to be compared. Empty for the
	// bundled patches, which are directories.
	Files []string `json:"files,omitempty"`
}

// IsComparison reports whether this target holds the two files of a comparison.
func (t Target) IsComparison() bool {
	return len(t.Files) == 2
}

// fixtureTargets are the committed demo patches with their captured reports.
// They are always offered, so the whole dashboard stays usable air-gapped.
func (s *Server) demoTargets() []DemoTarget {
	return s.demo
}

// Targets lists the analyzable directories, preferring benchmarks/* when the
// analyzer branch is checked out next to ours.
func (s *Server) Targets() []Target {
	status := s.engineStatus()
	seen := make(map[string]struct{})

	addTarget := func(out []Target, target Target) []Target {
		if _, ok := seen[target.Path]; ok {
			return out
		}
		seen[target.Path] = struct{}{}
		target.EngineReady = target.Kind == "upload" || status.Available
		return append(out, target)
	}

	// Attached files come first: they are what the user is actually looking at.
	// The whole target is copied, not rebuilt: the file list is what tells the
	// dashboard that one attachment carries a second file to compare.
	var out []Target
	for _, attached := range s.registeredUploads() {
		out = addTarget(out, attached.Target)
	}
	for _, dir := range s.benchmarkDirs() {
		out = addTarget(out, Target{Path: dir, Label: "benchmark / " + strings.TrimPrefix(dir, "benchmarks/"), Kind: "benchmark"})
	}
	for _, fixture := range s.demoTargets() {
		if s.isDir(fixture.Path) {
			out = addTarget(out, Target{Path: cleanRel(fixture.Path), Label: fixture.Label, Kind: "fixture"})
		}
	}
	if out == nil {
		out = []Target{}
	}
	return out
}

// benchmarkDirs finds the benchmark patches. A benchmark case is a directory
// holding patch_* variants next to its tests (benchmarks/01-order-dispatch/
// patch_a); each variant is offered on its own, so the analyzer never scans a
// case's tests or both variants at once. A benchmarks/<dir> without patch_*
// children is offered as-is, which keeps a flat benchmarks/patch_a working.
func (s *Server) benchmarkDirs() []string {
	root := filepath.Join(s.workspace, "benchmarks")
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil
	}
	var dirs []string
	for _, entry := range entries {
		name := entry.Name()
		if !entry.IsDir() || strings.HasPrefix(name, ".") || name == "node_modules" {
			continue
		}
		patches := patchDirs(filepath.Join(root, name))
		if len(patches) == 0 {
			dirs = append(dirs, "benchmarks/"+name)
			continue
		}
		for _, patch := range patches {
			dirs = append(dirs, "benchmarks/"+name+"/"+patch)
		}
	}
	sort.Strings(dirs)
	return dirs
}

// patchDirs lists the patch_* subdirectories of one benchmark case.
func patchDirs(dir string) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []string
	for _, entry := range entries {
		if entry.IsDir() && strings.HasPrefix(entry.Name(), "patch_") {
			out = append(out, entry.Name())
		}
	}
	return out
}

func (s *Server) isDir(rel string) bool {
	info, err := os.Stat(filepath.Join(s.workspace, filepath.FromSlash(rel)))
	return err == nil && info.IsDir()
}

// resolveTarget maps a request path onto an absolute path inside the workspace,
// either a directory to scan or one file to read on its own. Anything that
// escapes the root is rejected: the server must never read outside the checkout.
func (s *Server) resolveTarget(raw string) (rel string, abs string, err error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", "", errors.New("target is required")
	}
	if strings.ContainsRune(trimmed, '\x00') {
		return "", "", errors.New("target contains a NUL byte")
	}

	candidate := filepath.FromSlash(trimmed)
	if !filepath.IsAbs(candidate) {
		candidate = filepath.Join(s.workspace, candidate)
	}
	candidate = filepath.Clean(candidate)
	if resolved, err := filepath.EvalSymlinks(candidate); err == nil {
		candidate = resolved
	}

	relPath, err := filepath.Rel(s.workspace, candidate)
	if err != nil {
		return "", "", fmt.Errorf("resolving target %q: %w", trimmed, err)
	}
	if relPath == "." {
		// Analyzing the whole checkout would pull in vendor code and the
		// analyzer's own sources; require an explicit subdirectory.
		return "", "", errors.New("target must be a subdirectory of the workspace root")
	}
	if relPath == ".." || strings.HasPrefix(relPath, ".."+string(filepath.Separator)) {
		return "", "", fmt.Errorf("target %q is outside the workspace", trimmed)
	}

	info, err := os.Stat(candidate)
	if err != nil {
		return "", "", fmt.Errorf("target %q is not accessible: %w", trimmed, err)
	}
	if !info.IsDir() && !info.Mode().IsRegular() {
		return "", "", fmt.Errorf("target %q is neither a file nor a directory", trimmed)
	}

	return filepath.ToSlash(relPath), candidate, nil
}

// probeEngine reports whether the analyzer can actually start. It never runs a
// real scan: `--help` proves the runtime and the tree-sitter grammars load,
// which is exactly the failure mode an air-gapped demo hits.
func probeEngine(workspace, engineCmd string) EngineStatus {
	status := EngineStatus{Command: engineCmd, Mode: "fixture"}

	parts := strings.Fields(engineCmd)
	if len(parts) == 0 {
		status.Detail = "no analyzer command configured"
		return status
	}

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	cmd := exec.CommandContext(ctx, parts[0], append(append([]string{}, parts[1:]...), "--help")...)
	cmd.Dir = workspace
	var stderr strings.Builder
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		status.Detail = strings.TrimSpace(stderr.String())
		if status.Detail == "" {
			status.Detail = fmt.Sprintf("%s --help failed: %v", engineCmd, err)
		}
		status.Detail = truncate(status.Detail, 800)
		return status
	}

	status.Available = true
	status.Mode = "engine"
	return status
}

func truncate(s string, limit int) string {
	runes := []rune(strings.TrimSpace(s))
	if len(runes) <= limit {
		return string(runes)
	}
	return string(runes[:limit]) + "…"
}
