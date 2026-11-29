package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"greenci/internal/greenci"
)

// errDeterminism is returned when --verify-runs produces diverging hashes.
var errDeterminism = errors.New("non-deterministic output detected")

// errRiskThreshold is returned when the report meets --fail-on.
var errRiskThreshold = errors.New("risk threshold reached")

func main() {
	err := run(os.Args[1:])
	if errors.Is(err, flag.ErrHelp) {
		return
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "greenci: %v\n", err)
		os.Exit(exitCode(err))
	}
}

// Exit codes: 0 success, 1 --fail-on threshold reached (only when requested),
// 3 non-deterministic output, 2 operational error.
const (
	exitOK            = 0
	exitRiskThreshold = 1
	exitFailure       = 2
	exitDeterminism   = 3
)

func exitCode(err error) int {
	switch {
	case err == nil:
		return exitOK
	case errors.Is(err, errDeterminism):
		return exitDeterminism
	case errors.Is(err, errRiskThreshold):
		return exitRiskThreshold
	default:
		return exitFailure
	}
}

// run is the whole CLI as a function of its arguments, so tests can exercise
// the real flag parsing and orchestration instead of re-implementing them.
func run(args []string) error {
	fs := flag.NewFlagSet("greenci", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)

	target := fs.String("target", ".", "Path to the analyzed repository or patch directory")
	rules := fs.String("rules", "rules.json", "Path to the rules config passed to the engine")
	format := fs.String("format", "text", "Output format: text | json | both | none")
	outFile := fs.String("out", "", "Optional path to save the JSON report")
	sarifFile := fs.String("sarif", "", "Optional path to save a SARIF 2.1.0 report for VS Code")
	fromRaw := fs.String("from-raw", "", "Read a captured engine report instead of running the engine")
	engineCmd := fs.String("engine", "python3 analyzer/main.py", "Analyzer engine command, e.g. \"python3 analyzer/main.py\"")
	engineTimeout := fs.Duration("engine-timeout", greenci.DefaultEngineTimeout, "Maximum duration of a single engine run")
	verifyRuns := fs.Int("verify-runs", 0, "Rebuild the report N times and verify identical SHA-256 hashes")
	contextLines := fs.Int("context", 1, "Context lines around each evidence range")
	failOn := fs.String("fail-on", "none", "Exit 1 when the risk reaches this level: none | low | medium | high | critical")
	noColor := fs.Bool("no-color", false, "Disable ANSI colours (auto-disabled when stdout is not a terminal)")
	compareTo := fs.String("compare", "", "Compare --target against this second target and print a side-by-side verdict")
	markdownFile := fs.String("markdown", "", "Optional path to save a GitHub-flavoured Markdown review comment")
	if err := fs.Parse(args); err != nil {
		return err
	}

	if *format != "text" && *format != "json" && *format != "both" && *format != "none" {
		return fmt.Errorf("invalid --format %q: expected text, json, both or none", *format)
	}
	if *verifyRuns < 0 {
		return fmt.Errorf("invalid --verify-runs %d: must be >= 0", *verifyRuns)
	}
	if *contextLines < 0 {
		return fmt.Errorf("invalid --context %d: must be >= 0", *contextLines)
	}
	threshold, err := greenci.ParseFailThreshold(*failOn)
	if err != nil {
		return err
	}

	if err := validateTarget(*target); err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// buildOne runs the whole chain for one target. It takes the target and the
	// optional raw report as parameters so --compare can reuse it verbatim
	// instead of duplicating the engine/reader/normaliser wiring.
	buildOne := func(target, rawPath string) (greenci.FinalReport, []byte, []string, error) {
		raw, err := loadRaw(ctx, rawPath, *engineCmd, target, *rules, *engineTimeout)
		if err != nil {
			return greenci.FinalReport{}, nil, nil, err
		}

		// A fresh reader per run keeps --verify-runs honest: no cached file
		// contents can hide a difference between runs.
		reader, err := greenci.NewSnippetReader(target)
		if err != nil {
			return greenci.FinalReport{}, nil, nil, err
		}

		report, warnings := greenci.Build(reader, raw, greenci.BuildOptions{
			DisplayTarget: target,
			ContextLines:  *contextLines,
		})

		jsonBytes, err := greenci.ToJSON(report)
		if err != nil {
			return greenci.FinalReport{}, nil, nil, fmt.Errorf("rendering JSON: %w", err)
		}
		return report, jsonBytes, warnings, nil
	}

	build := func() (greenci.FinalReport, []byte, []string, error) {
		return buildOne(*target, *fromRaw)
	}

	if *compareTo != "" {
		// One captured report describes one target, so it cannot stand in for
		// both sides of a comparison; silently ignoring the flag would make the
		// gate look like it compared two patches when it ran the engine twice.
		if *fromRaw != "" {
			return fmt.Errorf("--from-raw cannot be combined with --compare: a single captured report describes only one target")
		}
		return runCompare(ctx, buildOne, *target, *compareTo, *format, *outFile, *markdownFile, *noColor)
	}

	if *verifyRuns > 0 {
		return verifyDeterminism(build, *verifyRuns)
	}

	report, jsonBytes, warnings, err := build()
	if err != nil {
		return err
	}
	for _, warning := range warnings {
		fmt.Fprintf(os.Stderr, "greenci: warning: %s\n", warning)
	}

	if *outFile != "" {
		if err := writeFile(*outFile, jsonBytes); err != nil {
			return err
		}
	}

	if *sarifFile != "" {
		sarifBytes, err := greenci.ToSARIF(report)
		if err != nil {
			return fmt.Errorf("rendering SARIF: %w", err)
		}
		if err := writeFile(*sarifFile, sarifBytes); err != nil {
			return err
		}
	}

	if *markdownFile != "" {
		sum := sha256.Sum256(jsonBytes)
		markdown := greenci.ToMarkdown(report, greenci.MarkdownOptions{
			JSONHash:         hex.EncodeToString(sum[:]),
			ReproduceCommand: reproduceCommand(*target),
		})
		if err := writeFile(*markdownFile, markdown); err != nil {
			return err
		}
	}

	if *format == "json" || *format == "both" {
		fmt.Print(string(jsonBytes))
	}

	if *format == "text" || *format == "both" {
		palette := greenci.NewPalette(!*noColor && greenci.IsTerminal(os.Stdout))
		greenci.PrintTerminal(os.Stdout, report, palette)
		greenci.PrintReproduceHint(os.Stdout, reproduceCommand(*target), palette)
	}

	if report.ExceedsThreshold(threshold) {
		// Report the level that actually tripped the gate: a MEDIUM report can
		// fail --fail-on high because one finding is HIGH, and naming only the
		// report-wide level reads like a contradiction.
		if severity := report.EscalatingSeverity(); severity != "" {
			return fmt.Errorf("%w: finding severity %s meets --fail-on %s (report risk %s)",
				errRiskThreshold, severity, threshold, report.RiskLevel)
		}
		return fmt.Errorf("%w: risk %s meets --fail-on %s",
			errRiskThreshold, report.EffectiveRiskLevel(), threshold)
	}
	return nil
}

// validateTarget fails fast on a bad --target, before the engine is started. A
// target is a directory to scan or a single file to read on its own.
func validateTarget(target string) error {
	info, err := os.Stat(target)
	if err != nil {
		return fmt.Errorf("target %q is not accessible: %w", target, err)
	}
	if !info.IsDir() && !info.Mode().IsRegular() {
		return fmt.Errorf("target %q is neither a file nor a directory", target)
	}
	return nil
}

func loadRaw(ctx context.Context, fromRaw, engineCmd, target, rules string, timeout time.Duration) (greenci.RawReport, error) {
	if fromRaw != "" {
		return greenci.LoadRawFile(fromRaw)
	}
	return greenci.RunEngine(ctx, engineCmd, target, rules, timeout)
}

// verifyDeterminism rebuilds the report runCount times and fails if any two
// runs hash differently, proving the tool's own reproducibility.
func verifyDeterminism(build func() (greenci.FinalReport, []byte, []string, error), runCount int) error {
	hashes := make([]string, 0, runCount)

	for i := 1; i <= runCount; i++ {
		_, jsonBytes, _, err := build()
		if err != nil {
			return fmt.Errorf("run %d/%d: %w", i, runCount, err)
		}
		sum := sha256.Sum256(jsonBytes)
		hash := hex.EncodeToString(sum[:])
		hashes = append(hashes, hash)
		fmt.Printf("run %d/%d  sha256=%s\n", i, runCount, hash)
	}

	if runCount < 2 {
		fmt.Println("determinism: single run, nothing to compare")
		return nil
	}

	for i, hash := range hashes {
		if hash != hashes[0] {
			return fmt.Errorf("%w: run 1 sha256=%s, run %d sha256=%s", errDeterminism, hashes[0], i+1, hash)
		}
	}

	fmt.Printf("determinism: OK — %d runs produced identical output (sha256=%s)\n", runCount, hashes[0])
	return nil
}

func writeFile(path string, data []byte) error {
	if dir := filepath.Dir(path); dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return fmt.Errorf("creating directory %q: %w", dir, err)
		}
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return fmt.Errorf("writing %q: %w", path, err)
	}
	return nil
}

// buildFunc is the shared "run the whole chain for one target" closure.
type buildFunc func(target, rawPath string) (greenci.FinalReport, []byte, []string, error)

// runCompare builds both targets and prints the side-by-side verdict. Both
// reports go through the exact same builder as a normal run, so the comparison
// can never disagree with the individual reports.
func runCompare(
	_ context.Context,
	buildOne buildFunc,
	leftTarget, rightTarget, format, outFile, markdownFile string,
	noColor bool,
) error {
	if err := validateTarget(leftTarget); err != nil {
		return err
	}
	if err := validateTarget(rightTarget); err != nil {
		return err
	}
	if format != "text" && format != "none" {
		return fmt.Errorf("invalid --format %q for --compare: only text or none are supported", format)
	}

	left, _, leftWarn, err := buildOne(leftTarget, "")
	if err != nil {
		return fmt.Errorf("building %s: %w", leftTarget, err)
	}
	right, rightJSON, rightWarn, err := buildOne(rightTarget, "")
	if err != nil {
		return fmt.Errorf("building %s: %w", rightTarget, err)
	}
	for _, warning := range append(leftWarn, rightWarn...) {
		fmt.Fprintf(os.Stderr, "greenci: warning: %s\n", warning)
	}

	comparison := greenci.Comparison{
		Left:   left,
		Right:  right,
		Labels: [2]string{"Patch A (clean)", "Patch B (risky)"},
	}

	if format == "text" {
		palette := greenci.NewPalette(!noColor && greenci.IsTerminal(os.Stdout))
		greenci.PrintComparison(os.Stdout, comparison, palette)
	}

	if outFile != "" {
		if err := writeComparisonJSON(outFile, comparison); err != nil {
			return err
		}
	}

	if markdownFile != "" {
		sum := sha256.Sum256(rightJSON)
		markdown := greenci.ToMarkdown(right, greenci.MarkdownOptions{
			JSONHash:         hex.EncodeToString(sum[:]),
			ReproduceCommand: reproduceCommand(rightTarget),
		})
		if err := writeFile(markdownFile, markdown); err != nil {
			return err
		}
	}
	return nil
}

// writeComparisonJSON persists the comparison so CI can gate on it.
func writeComparisonJSON(path string, c greenci.Comparison) error {
	data, err := c.ToJSON()
	if err != nil {
		return fmt.Errorf("rendering comparison JSON: %w", err)
	}
	return writeFile(path, data)
}

// reproduceCommand is the single command that proves determinism, printed in the
// Markdown review so a reviewer never has to read the README to re-run the gate.
//
// The target is quoted because benchmark paths may contain spaces.
func reproduceCommand(target string) string {
	return fmt.Sprintf(
		"docker run --rm --network none -v \"$PWD:/workspace\" greenci --target %s --verify-runs 5",
		shellQuote(target),
	)
}

// shellQuote wraps a value in single quotes, escaping any single quote inside it.
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
