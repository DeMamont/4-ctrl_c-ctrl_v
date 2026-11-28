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
	webDir := fs.String("web-dir", "", "Directory with the dashboard assets (default: <workspace>/web)")
	demo := fs.String("demo", "", "Bundled patches, as path[:label[:fallback]] triples separated by commas "+
		"(default: the repository checkouts under greenci/testdata)")
	if err := fs.Parse(args); err != nil {
		return err
	}

	root, err := filepath.Abs(*workspace)
	if err != nil {
		return fmt.Errorf("resolving --workspace: %w", err)
	}

	assets := *webDir
	if assets == "" {
		assets = filepath.Join(root, "web")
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

// staticHandler serves the dashboard from disk. Assets are read per request
// (no hashed filenames, no build step), so editing the UI never needs a rebuild.
func staticHandler(dir string) (handler http.Handler, indexPath string, err error) {
	index := filepath.Join(dir, "index.html")
	if info, statErr := os.Stat(index); statErr != nil || info.IsDir() {
		return nil, "", fmt.Errorf(
			"dashboard assets not found in %q (expected index.html); pass --web-dir", dir)
	}

	fileServer := http.FileServer(http.Dir(dir))
	handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// The dashboard is a single page; unknown paths still get the shell so a
		// deep link opened from a screenshot does not 404.
		if r.URL.Path != "/" {
			if info, statErr := os.Stat(filepath.Join(dir, filepath.FromSlash(r.URL.Path))); statErr != nil || info.IsDir() {
				http.ServeFile(w, r, index)
				return
			}
		}
		fileServer.ServeHTTP(w, r)
	})
	return handler, dir, nil
}
