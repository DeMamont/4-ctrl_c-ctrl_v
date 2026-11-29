package greenci

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// SnippetReader cuts evidence snippets out of the analyzed target.
//
// Files are read once and cached, so a patch with three findings in the same
// file does not hit the disk three times.
type SnippetReader struct {
	baseDir string
	cache   map[string][]string
}

func NewSnippetReader(baseDir string) (*SnippetReader, error) {
	abs, err := filepath.Abs(baseDir)
	if err != nil {
		return nil, fmt.Errorf("resolving base directory %q: %w", baseDir, err)
	}
	// A single file can be the analyzed target on its own. The analyzer reports
	// locations as the bare file name in that case, so the file's directory is
	// what those names resolve against.
	if info, statErr := os.Stat(abs); statErr == nil && info.Mode().IsRegular() {
		abs = filepath.Dir(abs)
	}
	return &SnippetReader{baseDir: abs, cache: make(map[string][]string)}, nil
}

// Extract returns the requested lines plus contextLines of surrounding context.
//
// Line numbers are clamped to the bounds of the file, so a location that points
// at line 0, at the last line, or past the end of the file never panics. On a
// read error the returned snippet still carries the (relative) file path and the
// clamped range, so the report stays usable while the error surfaces upstream.
func (r *SnippetReader) Extract(loc Location, contextLines int) (EvidenceSnippet, error) {
	relPath, fullPath, err := r.resolve(loc.File)
	if err != nil {
		return EvidenceSnippet{
			File:      filepath.ToSlash(filepath.Clean(loc.File)),
			StartLine: max(1, loc.StartLine),
			EndLine:   max(1, loc.StartLine, loc.EndLine),
			Lines:     make([]Line, 0),
		}, err
	}

	allLines, err := r.lines(fullPath)
	if err != nil {
		return EvidenceSnippet{
			File:      relPath,
			StartLine: max(1, loc.StartLine),
			EndLine:   max(1, loc.StartLine, loc.EndLine),
			Lines:     make([]Line, 0),
		}, fmt.Errorf("reading %s: %w", relPath, err)
	}

	start := clamp(loc.StartLine, 1, len(allLines))
	end := clamp(loc.EndLine, start, len(allLines))

	from := max(1, start-contextLines)
	to := min(len(allLines), end+contextLines)

	lines := make([]Line, 0, max(0, to-from+1))
	for lineNum := from; lineNum <= to; lineNum++ {
		lines = append(lines, Line{
			Number:      lineNum,
			Content:     allLines[lineNum-1],
			Highlighted: lineNum >= start && lineNum <= end,
		})
	}

	return EvidenceSnippet{
		File:      relPath,
		StartLine: start,
		EndLine:   end,
		Lines:     lines,
	}, nil
}

// resolve turns a location path into a clean, relative, forward-slash report
// path and the absolute path used for reading. Locations that escape the target
// directory are rejected.
func (r *SnippetReader) resolve(file string) (relPath, fullPath string, err error) {
	if strings.TrimSpace(file) == "" {
		return "", "", errors.New("empty file path in finding location")
	}

	fullPath = file
	if !filepath.IsAbs(fullPath) {
		fullPath = filepath.Join(r.baseDir, file)
	}
	fullPath = filepath.Clean(fullPath)

	relPath, err = filepath.Rel(r.baseDir, fullPath)
	if err != nil {
		return "", "", fmt.Errorf("resolving %q against %q: %w", file, r.baseDir, err)
	}
	relPath = filepath.ToSlash(relPath)
	if relPath == ".." || strings.HasPrefix(relPath, "../") {
		return "", "", fmt.Errorf("location %q is outside the target directory %q", file, r.baseDir)
	}
	return relPath, fullPath, nil
}

func (r *SnippetReader) lines(fullPath string) ([]string, error) {
	if cached, ok := r.cache[fullPath]; ok {
		return cached, nil
	}

	rawBytes, err := os.ReadFile(fullPath)
	if err != nil {
		return nil, err
	}

	// Normalise CRLF so output is identical on Windows and Linux.
	text := strings.ReplaceAll(string(rawBytes), "\r\n", "\n")
	text = strings.TrimSuffix(text, "\n")

	allLines := strings.Split(text, "\n")
	r.cache[fullPath] = allLines
	return allLines, nil
}

func clamp(v, lo, hi int) int {
	return min(max(v, lo), hi)
}
