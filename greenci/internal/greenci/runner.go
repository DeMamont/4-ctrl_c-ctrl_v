package greenci

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
)

// DefaultEngineTimeout bounds a single analyzer run so a hanging parser can
// never freeze the CLI.
const DefaultEngineTimeout = 30 * time.Second

// RunEngine executes the analyzer engine and decodes its JSON report.
//
// The command may include the runtime and script, e.g.
// `--engine "python3 analyzer/main.py"`. stdout is parsed as JSON; stderr is
// captured separately so a Python/Node traceback or SyntaxError is reported to
// the user instead of surfacing as "unexpected end of JSON input".
func RunEngine(ctx context.Context, engineCmd, target, rulesPath string, timeout time.Duration) (RawReport, error) {
	if timeout <= 0 {
		timeout = DefaultEngineTimeout
	}

	parts := strings.Fields(engineCmd)
	if len(parts) == 0 {
		return RawReport{}, errors.New("empty --engine command")
	}

	args := append([]string{}, parts[1:]...)
	if target != "" {
		args = append(args, "--target", target)
	}
	if rulesPath != "" {
		args = append(args, "--rules", rulesPath)
	}

	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, parts[0], args...)
	isolateProcess(cmd)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		if ctxErr := ctx.Err(); errors.Is(ctxErr, context.DeadlineExceeded) {
			return RawReport{}, fmt.Errorf("engine %q timed out after %s", engineCmd, timeout)
		}
		return RawReport{}, fmt.Errorf("engine failed (%w): %s", err, strings.TrimSpace(stderr.String()))
	}

	var raw RawReport
	if err := json.Unmarshal(stdout.Bytes(), &raw); err != nil {
		return RawReport{}, fmt.Errorf("invalid JSON from engine: %w\nengine stderr: %s\nraw output: %s",
			err, strings.TrimSpace(stderr.String()), truncate(stdout.String(), 2000))
	}

	if err := validateRaw(raw); err != nil {
		return RawReport{}, err
	}
	return raw, nil
}

// LoadRawFile reads a previously captured engine report (offline development and
// demos without the engine).
func LoadRawFile(path string) (RawReport, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return RawReport{}, fmt.Errorf("reading raw report %q: %w", path, err)
	}

	var raw RawReport
	if err := json.Unmarshal(data, &raw); err != nil {
		return RawReport{}, fmt.Errorf("parsing raw report %q: %w", path, err)
	}

	if err := validateRaw(raw); err != nil {
		return RawReport{}, err
	}
	return raw, nil
}

// validateRaw rejects reports that would silently produce an empty result.
func validateRaw(raw RawReport) error {
	if raw.RiskScore < 0 || raw.RiskScore > 100 {
		return fmt.Errorf("invalid engine report: risk_score %d out of range 0..100", raw.RiskScore)
	}
	for i, f := range raw.Findings {
		if strings.TrimSpace(f.RuleID) == "" {
			return fmt.Errorf("invalid engine report: finding #%d has no rule_id", i+1)
		}
		if strings.TrimSpace(f.Location.File) == "" {
			return fmt.Errorf("invalid engine report: finding #%d (%s) has no location.file", i+1, f.RuleID)
		}
	}
	return nil
}

func truncate(s string, limit int) string {
	s = strings.TrimSpace(s)
	runes := []rune(s)
	if len(runes) <= limit {
		return s
	}
	return string(runes[:limit]) + "…"
}
