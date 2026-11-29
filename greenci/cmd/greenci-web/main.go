// Command greenci-web serves the local dashboard: the static UI plus a JSON API
// that runs the exact same greenci pipeline as the CLI.
//
// It is a separate binary on purpose - greenci/main.go keeps its flags, output
// schemas and exit codes untouched.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"greenci/internal/webapi"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintf(os.Stderr, "greenci-web: %v\n", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	fs := flag.NewFlagSet("greenci-web", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)

	addr := fs.String("addr", ":8080", "HTTP listen address")
	workspace := fs.String("workspace", ".", "Repository root; every target is resolved inside it")
	rules := fs.String("rules", "rules.json", "Rules config passed to the analyzer (never modified)")
	engineCmd := fs.String("engine", "python3 analyzer/main.py", "Analyzer engine command")
	engineTimeout := fs.Duration("engine-timeout", webapi.DefaultEngineTimeout, "Maximum duration of a single analyzer run")
	webDir := fs.String("web-dir", "", "Directory with the built dashboard assets (default: <workspace>/web/dist, then <workspace>/web)")
	demo := fs.String("demo", "", "Bundled patches, as path[:label[:fallback]] triples separated by commas "+
		"(default: the repository checkouts under greenci/testdata)")
	if err := fs.Parse(args); err != nil {
		return err
	}

	root, err := filepath.Abs(*workspace)
	if err != nil {
		return fmt.Errorf("resolving --workspace: %w", err)
	}

	assets, err := resolveAssetsDir(*webDir, root)
	if err != nil {
		return err
	}
	static, index, err := staticHandler(assets)
	if err != nil {
		return err
	}

	server, err := webapi.New(webapi.Options{
		Workspace:     root,
		RulesPath:     *rules,
		EngineCmd:     *engineCmd,
		EngineTimeout: *engineTimeout,
		Demo:          parseDemo(*demo),
		Static:        static,
	})
	if err != nil {
		return err
	}
	// Attachments are per-run storage: remove them when the process is done.
	defer func() { _ = server.Close() }()

	httpServer := &http.Server{
		Handler:           server.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	listener, err := net.Listen("tcp", *addr)
	if err != nil {
		return fmt.Errorf("listening on %s: %w", *addr, err)
	}

	url := "http://" + displayAddr(listener.Addr().String())
	log.Printf("greenci dashboard: %s", url)
	log.Printf("workspace: %s", root)
	log.Printf("assets:    %s", index)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	errCh := make(chan error, 1)
	go func() {
		if err := httpServer.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()

	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return httpServer.Shutdown(shutdownCtx)
}

// parseDemo reads --demo: "path", "path:label", or "path:label:fallback",
// comma-separated. It returns nil for an empty value so the server keeps its
// repository defaults.
func parseDemo(value string) []webapi.DemoTarget {
	if strings.TrimSpace(value) == "" {
		return nil
	}
	var out []webapi.DemoTarget
	for _, raw := range strings.Split(value, ",") {
		fields := strings.SplitN(strings.TrimSpace(raw), ":", 3)
		if len(fields) == 0 || strings.TrimSpace(fields[0]) == "" {
			continue
		}
		entry := webapi.DemoTarget{Path: strings.TrimSpace(fields[0])}
		if len(fields) > 1 {
			entry.Label = strings.TrimSpace(fields[1])
		}
		if entry.Label == "" {
			entry.Label = path.Base(entry.Path)
		}
		if len(fields) > 2 {
			entry.Fallback = strings.TrimSpace(fields[2])
		}
		out = append(out, entry)
	}
	return out
}

// resolveAssetsDir picks the directory the dashboard is served from.
//
// The frontend is built by Vite, so the shipped assets live in web/dist. The
// resolution order keeps every existing invocation working:
//
//  1. --web-dir, if given;
//  2. $GREENCI_WEB_DIR, which is how the container image points at its copy;
//  3. <workspace>/web/dist, the result of `make web-ui`;
//  4. <workspace>/web, for a checkout where the UI was never built.
//
// An explicit choice that holds no index.html is an error: silently serving a
// different directory would hide a broken build.
func resolveAssetsDir(flagValue, root string) (string, error) {
	if flagValue != "" {
		abs, err := filepath.Abs(flagValue)
		if err != nil {
			return "", fmt.Errorf("resolving --web-dir: %w", err)
		}
		return abs, nil
	}

	if env := strings.TrimSpace(os.Getenv("GREENCI_WEB_DIR")); env != "" {
		abs, err := filepath.Abs(env)
		if err != nil {
			return "", fmt.Errorf("resolving GREENCI_WEB_DIR: %w", err)
		}
		return abs, nil
	}

	candidates := []string{
		filepath.Join(root, "web", "dist"),
		filepath.Join(root, "web"),
	}
	for _, candidate := range candidates {
		if hasIndex(candidate) {
			return candidate, nil
		}
	}

	return "", fmt.Errorf(
		"no built dashboard found: expected %s; run `make web-ui` (or `npm --prefix web run build`) or pass --web-dir",
		filepath.Join(root, "web", "dist", "index.html"))
}

func hasIndex(dir string) bool {
	info, err := os.Stat(filepath.Join(dir, "index.html"))
	return err == nil && !info.IsDir()
}

// displayAddr turns a listener address into something clickable.
func displayAddr(addr string) string {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return addr
	}
	if host == "" || host == "0.0.0.0" || host == "::" {
		host = "localhost"
	}
	return net.JoinHostPort(host, port)
}

// staticHandler serves the built dashboard from disk.
//
// Vite emits a hashed bundle next to index.html, so the handler stays a plain
// file server; only client-side routes fall back to the shell. A missing asset
// does not: serving HTML under an /assets/* URL turns a broken build into a
// syntax error in the browser instead of a 404 in the network panel.
func staticHandler(dir string) (handler http.Handler, indexPath string, err error) {
	index := filepath.Join(dir, "index.html")
	if !hasIndex(dir) {
		return nil, "", fmt.Errorf(
			"dashboard assets not found in %q (expected index.html); pass --web-dir", dir)
	}

	fileServer := http.FileServer(http.Dir(dir))
	handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			if info, statErr := os.Stat(filepath.Join(dir, filepath.FromSlash(r.URL.Path))); statErr != nil || info.IsDir() {
				if strings.HasPrefix(r.URL.Path, "/assets/") || path.Ext(r.URL.Path) != "" {
					http.NotFound(w, r)
					return
				}
				// The dashboard is a single page; a deep link still gets the shell.
				http.ServeFile(w, r, index)
				return
			}
		}
		fileServer.ServeHTTP(w, r)
	})
	return handler, dir, nil
}
