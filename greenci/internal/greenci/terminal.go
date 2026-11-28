package greenci

import (
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
)

// Palette holds ANSI escape sequences. The zero-value-ish NoColor palette
// returns empty strings, so the same rendering code works with and without
// colour.
type Palette struct {
	Reset, Bold, Dim   string
	Red, Yellow, Green string
	Cyan, Magenta      string
}

func NewPalette(enabled bool) Palette {
	if !enabled {
		return Palette{}
	}
	return Palette{
		Reset:   "\x1b[0m",
		Bold:    "\x1b[1m",
		Dim:     "\x1b[2m",
		Red:     "\x1b[31m",
		Yellow:  "\x1b[33m",
		Green:   "\x1b[32m",
		Cyan:    "\x1b[36m",
		Magenta: "\x1b[35m",
	}
}

// IsTerminal reports whether w is a character device, i.e. an interactive
// terminal. Redirecting to a file or a pipe returns false, which keeps ANSI
// codes out of CI logs and `> out.txt` captures.
func IsTerminal(w io.Writer) bool {
	f, ok := w.(*os.File)
	if !ok {
		return false
	}
	fi, err := f.Stat()
	if err != nil {
		return false
	}
	return fi.Mode()&os.ModeCharDevice != 0
}

const width = 72

// PrintTerminal writes the human-readable architectural risk report.
func PrintTerminal(w io.Writer, report FinalReport, p Palette) {
	border := strings.Repeat("=", width)
	fmt.Fprintf(w, "%s%s\n", p.Cyan, border)
	fmt.Fprintf(w, " %sGREEN CI LIES — ARCHITECTURAL RISK REPORT%s\n", p.Bold, p.Reset)
	fmt.Fprintf(w, "%s Target: %s  |  Risk Score: %s%d/100 [%s]%s\n",
		p.Cyan, report.TargetPath, riskColor(p, report.RiskLevel), report.RiskScore, report.RiskLevel, p.Reset)
	fmt.Fprintf(w, "%s%s%s\n\n", p.Cyan, border, p.Reset)

	if len(report.Findings) == 0 {
		fmt.Fprintf(w, " %sNo architectural risks detected.%s\n", p.Green, p.Reset)
		printMetrics(w, report.Metrics, p)
		return
	}

	for i, f := range report.Findings {
		printFinding(w, i+1, f, p)
	}

	printMetrics(w, report.Metrics, p)
}

func printFinding(w io.Writer, index int, f FinalFinding, p Palette) {
	colour := severityColor(p, f.Severity)
	fmt.Fprintf(w, "%s[!] %s%s (Weight: +%d, Severity: %s)%s\n", colour, f.RuleID, p.Bold, f.Weight, f.Severity, p.Reset)
	fmt.Fprintf(w, "    %s\n", f.Message)

	if f.BusinessRule != "" {
		fmt.Fprintf(w, "    %sBusiness Rule:%s %q\n", p.Dim, p.Reset, f.BusinessRule)
	}
	if f.RuleDefinitions > 1 {
		fmt.Fprintf(w, "    %sIndependent Definitions:%s %d  (Sites needed to update this rule: %d)\n",
			p.Dim, p.Reset, f.RuleDefinitions, f.RuleDefinitions)
	}
	if len(f.EntryPoints) > 0 {
		fmt.Fprintf(w, "    %sAffected Entry Points:%s %s\n", p.Dim, p.Reset, strings.Join(f.EntryPoints, ", "))
	}

	if f.Impact != "" {
		fmt.Fprintf(w, "\n    %sWhy this is dangerous:%s\n", p.Bold, p.Reset)
		for _, line := range strings.Split(f.Impact, "\n") {
			fmt.Fprintf(w, "      %s\n", line)
		}
	}
	if amp := changeAmplification(f); amp != "" {
		fmt.Fprintf(w, "\n    %sChange Amplification:%s\n", p.Bold, p.Reset)
		for _, line := range wrap(amp, width-6) {
			fmt.Fprintf(w, "      %s\n", line)
		}
	}

	fmt.Fprintf(w, "\n    %sEvidence Locations:%s\n", p.Bold, p.Reset)
	printSnippet(w, f.Evidence, fmt.Sprintf("%d)", index), p)
	for j, rel := range f.RelatedLocations {
		printSnippet(w, rel, fmt.Sprintf("%d.%d)", index, j+1), p)
	}
	fmt.Fprintf(w, "\n%s%s%s\n\n", p.Dim, strings.Repeat("-", width), p.Reset)
}

func printSnippet(w io.Writer, s EvidenceSnippet, label string, p Palette) {
	fmt.Fprintf(w, "      %s%s %s:%s%s\n", p.Cyan, label, s.File, lineRange(s), p.Reset)
	for _, line := range s.Lines {
		if line.Highlighted {
			fmt.Fprintf(w, "      %s>%4d | %s%s\n", p.Yellow, line.Number, line.Content, p.Reset)
			continue
		}
		fmt.Fprintf(w, "       %4d | %s\n", line.Number, line.Content)
	}
}

// lineRange renders "14" for a single line and "14-16" for a range.
func lineRange(s EvidenceSnippet) string {
	if s.EndLine <= s.StartLine {
		return strconv.Itoa(s.StartLine)
	}
	return fmt.Sprintf("%d-%d", s.StartLine, s.EndLine)
}

func printMetrics(w io.Writer, m Metrics, p Palette) {
	fmt.Fprintf(w, "%sMetrics%s\n", p.Bold, p.Reset)
	fmt.Fprintf(w, "  duplication_count=%d  max_nesting_depth=%d  magic_numbers=%d  diff_bloat_ratio=%.2f  empty_test_asserts=%d\n",
		m.DuplicationCount, m.MaxNestingDepth, m.MagicNumbers, m.DiffBloatRatio, m.EmptyTestAsserts)
}

// changeAmplification turns a duplicated-rule finding into the business-risk
// sentence the judges care about: how many coordinated edits a change requires.
//
// The wording matters: if only one site is updated the *other* sites keep the
// old behaviour, so naming every entry point as stale would be wrong.
func changeAmplification(f FinalFinding) string {
	if f.RuleDefinitions < 2 {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, "This rule is defined independently in %d places, so a single change must be repeated %d times.",
		f.RuleDefinitions, f.RuleDefinitions)

	if len(f.EntryPoints) < 2 {
		return b.String()
	}
	// EntryPoints are sorted, so picking the first is deterministic.
	updated := f.EntryPoints[0]
	stale := f.EntryPoints[1:]
	if len(stale) == 1 {
		fmt.Fprintf(&b, " If a new requirement lands and only %s is updated, %s silently keeps the old behaviour.",
			updated, stale[0])
		return b.String()
	}
	fmt.Fprintf(&b, " If a new requirement lands and only %s is updated, the other %d entry points (%s) silently keep the old behaviour.",
		updated, len(stale), strings.Join(stale, ", "))
	return b.String()
}

func riskColor(p Palette, level string) string {
	switch strings.ToUpper(level) {
	case "HIGH", "CRITICAL":
		return p.Red + p.Bold
	case "MEDIUM":
		return p.Yellow + p.Bold
	default:
		return p.Green + p.Bold
	}
}

func severityColor(p Palette, severity string) string {
	switch strings.ToUpper(severity) {
	case "HIGH", "CRITICAL":
		return p.Red
	case "MEDIUM":
		return p.Yellow
	default:
		return p.Green
	}
}

// wrap breaks text into lines of at most limit runes, preferring word breaks.
func wrap(text string, limit int) []string {
	if limit <= 0 {
		return []string{text}
	}
	var out []string
	line := make([]rune, 0, limit)
	for _, word := range strings.Fields(text) {
		wordRunes := []rune(word)
		switch {
		case len(line) == 0:
			line = append(line, wordRunes...)
		case len(line)+1+len(wordRunes) <= limit:
			line = append(line, ' ')
			line = append(line, wordRunes...)
		default:
			out = append(out, string(line))
			line = append(line[:0], wordRunes...)
		}
	}
	if len(line) > 0 {
		out = append(out, string(line))
	}
	if len(out) == 0 {
		return []string{""}
	}
	return out
}

// PrintReproduceHint appends the "verify this yourself" footer.
//
// It is rendered separately from PrintTerminal because the command depends on
// the CLI invocation, not on the report, and it must never appear in the JSON
// output both renderers share.
func PrintReproduceHint(w io.Writer, command string, p Palette) {
	if strings.TrimSpace(command) == "" {
		return
	}
	fmt.Fprintf(w, "\n%s%s%s\n", p.Bold, "Reproduce & verify determinism:", p.Reset)
	for _, line := range wrap(command, width-1) {
		fmt.Fprintf(w, "  %s%s%s\n", p.Dim, line, p.Reset)
	}
}
