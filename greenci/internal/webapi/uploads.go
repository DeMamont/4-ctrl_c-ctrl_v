package webapi

import (
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// Attaching a file is the only request that writes to disk. A user drops their
// own source file in as the analyzed patch and the whole pipeline then runs on
// it exactly as it does on a bundled patch: engine, evidence, determinism,
// exports and the simulator.
//
// Files land inside the workspace, so resolveTarget keeps its containment
// guarantee and the snippet reader can read the evidence back. Every attach
// creates a new directory, which is what makes re-attaching the same file a new
// target and therefore a new report everywhere in the UI.
const (
	// maxUploadBytes caps one attach request. A patch is small; anything past
	// this is a mistake, not a patch.
	maxUploadBytes = 8 << 20
	// maxUploadFiles caps how many files one attach may carry. One file is a
	// single-patch analysis; two files are the side-by-side comparison the
	// dashboard offers. Past two the report stops having one obvious meaning, so
	// the request is refused rather than guessed at.
	maxUploadFiles = 2
	// uploadsDir is where attachments live, relative to the workspace. It is
	// cleared on start and on shutdown, because the registry is in memory.
	uploadsDir = ".greenci/uploads"
)

// sourceExtensions mirrors the analyzer's language table. A file outside it
// parses to zero findings, which would look like a clean patch instead of an
// unsupported one, so it is refused up front.
var sourceExtensions = []string{
	".js", ".jsx", ".mjs", ".ts", ".tsx", ".py", ".go", ".java", ".cs",
	".cpp", ".cc", ".c", ".h", ".rs", ".rb", ".php",
}

var (
	errUploadNeedsEngine = errors.New("attaching a file needs a live analyzer")
	errUnsupportedUpload = errors.New("unsupported file type")
	errCrossOriginUpload = errors.New("cross-origin uploads are refused")
)

// upload is one attached patch: the directory the API addresses, plus the files
// inside it.
type upload struct {
	Target Target
	// Files are the stored file names, in attach order.
	Files []string
}

// DisplayPath is the path echoed into the report. It names the files the user
// attached rather than the storage directory the server chose for them, because
// that directory is an implementation detail nobody can act on. The API still
// addresses the directory.
func (u upload) DisplayPath() string {
	if len(u.Files) == 0 {
		return u.Target.Path
	}
	return strings.Join(u.Files, " + ")
}

// UploadResponse is what an attach returns: the new target plus the stored names.
type UploadResponse struct {
	Target Target   `json:"target"`
	Files  []string `json:"files"`
	Note   string   `json:"note,omitempty"`
}

func (s *Server) handleUpload(w http.ResponseWriter, r *http.Request) {
	// A browser can post multipart cross-site without a CORS preflight, and this
	// endpoint writes files: refuse anything that is not the page this server
	// served. A request without an Origin (curl, a test) cannot be forged by a
	// third-party page and is allowed.
	if !sameOrigin(r) {
		writeError(w, http.StatusForbidden, errCrossOriginUpload.Error(), "Origin: "+r.Header.Get("Origin"))
		return
	}

	// There is no captured report for a file that has never been analyzed, so an
	// upload without an analyzer could only fail later. Say so before writing.
	if status := s.engineStatus(); !status.Available {
		writeError(w, http.StatusUnprocessableEntity, errUploadNeedsEngine.Error(), status.Detail)
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxUploadBytes)
	// Keep the in-memory budget small: attachments are streamed to disk.
	if err := r.ParseMultipartForm(512 << 10); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			writeError(w, http.StatusRequestEntityTooLarge, "the attachment is too large",
				fmt.Sprintf("one patch may carry at most %d MiB", maxUploadBytes>>20))
			return
		}
		writeError(w, http.StatusBadRequest, "expected a multipart/form-data upload", err.Error())
		return
	}
	defer func() { _ = r.MultipartForm.RemoveAll() }()

	files := r.MultipartForm.File["file"]
	switch {
	case len(files) == 0:
		writeError(w, http.StatusBadRequest, "no file uploaded", `send one part named "file"`)
		return
	case len(files) > maxUploadFiles:
		writeError(w, http.StatusBadRequest, "too many files in one attach",
			fmt.Sprintf("attach one file to analyze it, or two to compare them (max %d)", maxUploadFiles))
		return
	}

	attached, err := s.storeUpload(files)
	if err != nil {
		if errors.Is(err, errUnsupportedUpload) {
			writeError(w, http.StatusBadRequest, errUnsupportedUpload.Error(), err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, "storing the attachment failed", err.Error())
		return
	}

	writeJSON(w, http.StatusOK, UploadResponse{
		Target: attached.Target,
		Files:  attached.Files,
		Note:   "attached; every report now re-runs against these files",
	})
}

// storeUpload writes every part into a fresh directory and registers the result
// as a target.
func (s *Server) storeUpload(files []*multipart.FileHeader) (upload, error) {
	for _, header := range files {
		if !isSourceFile(header.Filename) {
			return upload{}, fmt.Errorf("%w: %q (accepted: %s)",
				errUnsupportedUpload, header.Filename, strings.Join(sourceExtensions, " "))
		}
	}

	rel, abs, err := s.newUploadDir(files[0].Filename)
	if err != nil {
		return upload{}, err
	}

	stored := make([]string, 0, len(files))
	for _, header := range files {
		name := uploadName(header.Filename, stored)
		if err := writeUpload(filepath.Join(abs, name), header); err != nil {
			_ = os.RemoveAll(abs)
			return upload{}, err
		}
		stored = append(stored, name)
	}

	attached := upload{
		Target: Target{
			Path:        rel,
			Label:       uploadLabel(stored),
			Kind:        "upload",
			EngineReady: true,
			Files:       stored,
		},
		Files: stored,
	}

	s.uploadsMu.Lock()
	s.uploads = append([]upload{attached}, s.uploads...)
	s.uploadsMu.Unlock()

	return attached, nil
}

func uploadLabel(stored []string) string {
	if len(stored) == 1 {
		return stored[0]
	}
	return fmt.Sprintf("%s +%d", stored[0], len(stored)-1)
}

// newUploadDir creates the directory that holds one attached patch. The sequence
// number keeps two attaches of the same file apart.
func (s *Server) newUploadDir(first string) (rel, abs string, err error) {
	s.uploadsMu.Lock()
	s.uploadSeq++
	seq := s.uploadSeq
	s.uploadsMu.Unlock()

	name := fmt.Sprintf("%d-%s", seq, slugify(first))
	abs = filepath.Join(s.uploadRoot(), name)
	if err := os.MkdirAll(abs, 0o755); err != nil {
		return "", "", fmt.Errorf("creating the upload directory: %w", err)
	}
	return uploadsDir + "/" + name, abs, nil
}

func (s *Server) uploadRoot() string {
	return filepath.Join(s.workspace, filepath.FromSlash(uploadsDir))
}

// fileInUpload names a single stored file addressed inside an attached
// directory, which is how one side of a two-file comparison is requested.
func (s *Server) fileInUpload(rel string) (string, bool) {
	for _, attached := range s.registeredUploads() {
		prefix := attached.Target.Path + "/"
		name, ok := strings.CutPrefix(rel, prefix)
		if ok && name != "" && !strings.Contains(name, "/") {
			return name, true
		}
	}
	return "", false
}

// registeredUploads is a copy of the attached patches, newest first.
func (s *Server) registeredUploads() []upload {
	s.uploadsMu.Lock()
	defer s.uploadsMu.Unlock()
	return append([]upload(nil), s.uploads...)
}

// findUpload returns the attached patch addressed by rel, if any.
func (s *Server) findUpload(rel string) (upload, bool) {
	want := cleanRel(rel)
	for _, attached := range s.registeredUploads() {
		if attached.Target.Path == want {
			return attached, true
		}
	}
	return upload{}, false
}

// pruneUploads drops attachments left behind by an earlier run: the registry is
// in memory, so a directory nobody lists would only leak disk.
func (s *Server) pruneUploads() {
	s.removeUploads()
}

// Close releases the attachments this process created.
func (s *Server) Close() error {
	s.removeUploads()
	return nil
}

// removeUploads deletes the attachment directory and, when nothing else is in
// it, the `.greenci` parent the user never asked for.
func (s *Server) removeUploads() {
	if err := os.RemoveAll(s.uploadRoot()); err != nil {
		return
	}
	// os.Remove fails when the directory is not empty, which is exactly right:
	// a user file next to our attachments must survive.
	_ = os.Remove(filepath.Join(s.workspace, ".greenci"))
}

// displayName is the short human name of a target: the attached file name, the
// bundled patch label, or the last path element.
func (s *Server) displayName(rel string) string {
	rel = cleanRel(rel)
	for _, attached := range s.registeredUploads() {
		if attached.Target.Path == rel {
			return attached.Target.Label
		}
	}
	if name, ok := s.fileInUpload(rel); ok {
		return name
	}
	for _, demo := range s.demo {
		if cleanRel(demo.Path) == rel && strings.TrimSpace(demo.Label) != "" {
			return demo.Label
		}
	}
	if base := path.Base(rel); base != "." && base != "/" && base != "" {
		return base
	}
	return ""
}

// comparisonLabels names the two columns after the patches actually compared, so
// the verdict reads "prefer api.ts" instead of naming a bundled demo the user is
// not looking at.
func (s *Server) comparisonLabels(left, right string) [2]string {
	leftAttached, rightAttached := s.isUpload(left), s.isUpload(right)

	leftName, rightName := s.displayName(left), s.displayName(right)
	if leftAttached || rightAttached {
		// The bundled labels are "Patch A (clean)" and "Patch B (risky)", which
		// trim to the words the columns are already called. Next to an attached
		// file, "prefer Patch A" would not say which column is meant, so a mixed
		// comparison names both sides by what they are: the file, or the patch
		// directory.
		leftName, rightName = s.patchName(left), s.patchName(right)
	}

	// Two patches of the same file are indistinguishable by name; fall back to
	// the column headings so the verdict stays unambiguous.
	if leftName != "" && leftName != rightName {
		return [2]string{leftName, rightName}
	}
	return [2]string{"Patch A", "Patch B"}
}

func (s *Server) isUpload(rel string) bool {
	_, ok := s.findUpload(rel)
	return ok
}

// patchName is the unambiguous name of one side of a comparison.
func (s *Server) patchName(rel string) string {
	if attached, ok := s.findUpload(rel); ok {
		if len(attached.Files) == 1 {
			return attached.Files[0]
		}
		return attached.Target.Label
	}
	if name, ok := s.fileInUpload(rel); ok {
		return name
	}
	if base := path.Base(cleanRel(rel)); base != "." && base != "/" {
		return base
	}
	return ""
}

func isSourceFile(name string) bool {
	ext := strings.ToLower(path.Ext(path.Base(forwardSlash(name))))
	for _, known := range sourceExtensions {
		if ext == known {
			return true
		}
	}
	return false
}

func forwardSlash(p string) string {
	return strings.ReplaceAll(p, "\\", "/")
}

// uploadName keeps the file's own name, so evidence paths read like the file the
// user attached, and suffixes duplicates rather than overwriting them.
func uploadName(raw string, taken []string) string {
	base := uploadSafeName(path.Base(forwardSlash(raw)))
	ext := path.Ext(base)
	stem := strings.TrimSuffix(base, ext)

	name := base
	for i := 2; containsName(taken, name); i++ {
		name = fmt.Sprintf("%s-%d%s", stem, i, ext)
	}
	return name
}

// uploadSafeName strips anything that could escape or confuse a path (separators,
// control characters, leading dots) and caps the length.
func uploadSafeName(base string) string {
	base = strings.Map(func(r rune) rune {
		if r == '/' || r == '\\' || r == 0 || r < 0x20 {
			return -1
		}
		return r
	}, base)
	base = strings.TrimSpace(base)
	for strings.HasPrefix(base, ".") {
		base = base[1:]
	}
	if base == "" {
		base = "patch.js"
	}
	// isSourceFile already passed, so a truncation has to keep the extension:
	// the analyzer classifies files by it.
	if len(base) > 96 {
		ext := path.Ext(base)
		stem := strings.TrimSuffix(base, ext)
		if len(stem) > 96-len(ext) {
			stem = stem[:96-len(ext)]
		}
		base = stem + ext
	}
	return base
}

func containsName(names []string, want string) bool {
	for _, name := range names {
		if name == want {
			return true
		}
	}
	return false
}

// slugify turns a file name into a directory name: letters, digits and dashes
// only, so the workspace path can never contain a traversal or a surprise.
func slugify(name string) string {
	var b strings.Builder
	for _, r := range forwardSlash(name) {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '_':
			b.WriteRune(r)
		default:
			b.WriteRune('-')
		}
	}

	slug := b.String()
	for strings.Contains(slug, "--") {
		slug = strings.ReplaceAll(slug, "--", "-")
	}
	slug = strings.Trim(slug, "-")
	if len(slug) > 48 {
		slug = strings.Trim(slug[:48], "-")
	}
	if slug == "" {
		slug = "patch"
	}
	return slug
}

func writeUpload(dst string, header *multipart.FileHeader) error {
	src, err := header.Open()
	if err != nil {
		return fmt.Errorf("reading %q: %w", header.Filename, err)
	}
	defer func() { _ = src.Close() }()

	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		return fmt.Errorf("writing the attachment: %w", err)
	}
	if _, err := io.Copy(out, src); err != nil {
		_ = out.Close()
		return fmt.Errorf("writing the attachment: %w", err)
	}
	return out.Close()
}

// sameOrigin accepts browser requests from the page this server served. The Vite
// dev server proxies /api with changeOrigin disabled, so its Host and Origin
// still agree.
func sameOrigin(r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true
	}
	parsed, err := url.Parse(origin)
	if err != nil {
		return false
	}
	return strings.EqualFold(parsed.Host, r.Host)
}
