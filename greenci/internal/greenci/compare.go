package greenci

import (
	"fmt"
	"io"
	"strings"
)

// Comparison holds two reports being compared side by side, e.g. a clean
// baseline patch against a risky one.
type Comparison struct {
	Left, Right FinalReport
	// Labels name the columns, e.g. "Patch A (clean)" and "Patch B (risky)".
	Labels [2]string
}

// compareRow is one line of the comparison table. Text values are pre-rendered
// so the renderer stays a pure formatting step.
type compareRow struct {
	Metric string
	Left   string
	Right  string
	Delta  string
	// Worse is true when the right-hand value is a regression.
	Worse bool
}

// sitesNeeded is the number of coordinated edits a change to a duplicated rule
// requires: the worst finding, or 1 when nothing is duplicated.
func sitesNeeded(r FinalReport) int {
	sites := 1
	for _, f := range r.Findings {
		sites = max(sites, f.RuleDefinitions)
	}
	return sites
}

// entryPointSet collects every affected entry point across findings.
func entryPointSet(r FinalReport) map[string]struct{} {
	out := make(map[string]struct{})
	for _, f := range r.Findings {
		for _, ep := range f.EntryPoints {
			if ep = strings.TrimSpace(ep); ep != "" {
				out[ep] = struct{}{}
			}
		}
	}
	return out
}

// entryPointsCell renders the count plus whether the rule lives in one place.
func entryPointsCell(r FinalReport) string {
	n := len(entryPointSet(r))
	switch {
	case n == 0:
		return "0"
	case n == 1:
		return "1 (shared)"
	default:
		return fmt.Sprintf("%d (fragmented)", n)
	}
}

// buildRows derives the comparison table. Ordering is fixed so the output is
// byte-for-byte reproducible.
func buildRows(c Comparison) []compareRow {
	l, r := c.Left, c.Right

	rows := []compareRow{{
		Metric: "Risk Score",
		Left:   fmt.Sprintf("%d/100 [%s]", l.RiskScore, l.RiskLevel),
		Right:  fmt.Sprintf("%d/100 [%s]", r.RiskScore, r.RiskLevel),
		Delta:  signedDelta(r.RiskScore - l.RiskScore),
		Worse:  r.RiskScore > l.RiskScore,
	}}

	ls, rs := sitesNeeded(l), sitesNeeded(r)
	rows = append(rows, compareRow{
		Metric: "Sites Needed per Change",
		Left:   fmt.Sprint(ls),
		Right:  fmt.Sprint(rs),
		Delta:  signedDelta(rs - ls),
		Worse:  rs > ls,
	})

	ld, rd := l.Metrics.DuplicationCount, r.Metrics.DuplicationCount
	rows = append(rows, compareRow{
		Metric: "Duplicated Rule Clusters",
		Left:   fmt.Sprint(ld),
		Right:  fmt.Sprint(rd),
		Delta:  signedDelta(rd - ld),
		Worse:  rd > ld,
	})

	le, re := entryPointsCell(l), entryPointsCell(r)
	rows = append(rows, compareRow{
		Metric: "Affected Entry Points",
		Left:   le,
		Right:  re,
		Delta:  signedDelta(len(entryPointSet(r)) - len(entryPointSet(l))),
		Worse:  len(entryPointSet(r)) > len(entryPointSet(l)),
	})

	ln, rn := l.Metrics.MaxNestingDepth, r.Metrics.MaxNestingDepth
	rows = append(rows, compareRow{
		Metric: "Max Nesting Depth",
		Left:   fmt.Sprint(ln),
		Right:  fmt.Sprint(rn),
		Delta:  signedDelta(rn - ln),
		Worse:  rn > ln,
	})

	return rows
}

// signedDelta renders a delta the way a review table should read: explicit sign,
// "+0"-free when nothing changed.
func signedDelta(d int) string {
	switch {
	case d > 0:
		return fmt.Sprintf("+%d", d)
	case d < 0:
		return fmt.Sprint(d)
	default:
		return "0"
	}
}

// Verdict explains which patch to prefer and why, in the change-amplification
// terms the whole project is about.
func (c Comparison) Verdict() string {
	ls, rs := sitesNeeded(c.Left), sitesNeeded(c.Right)
	lRisk, rRisk := c.Left.RiskScore, c.Right.RiskScore

	switch {
	case ls == rs && lRisk == rRisk:
		return "Verdict: patches are equivalent — neither reduces the number of sites a rule change touches."
	case rs > ls:
		return fmt.Sprintf(
			"Verdict: prefer %s — changing a business rule touches %s instead of %s (eliminates partial-update drift).",
			columnName(c.Labels[0], c.Left.TargetPath),
			plural(ls, "site", "sites"),
			fmt.Sprint(rs),
		)
	case ls > rs:
		return fmt.Sprintf(
			"Verdict: prefer %s — changing a business rule touches %s instead of %s (eliminates partial-update drift).",
			columnName(c.Labels[1], c.Right.TargetPath),
			plural(rs, "site", "sites"),
			fmt.Sprint(ls),
		)
	case rRisk < lRisk:
		return fmt.Sprintf(
			"Verdict: prefer %s on risk score (%d vs %d) — both patches need the same %s.",
			columnName(c.Labels[1], c.Right.TargetPath), rRisk, lRisk, plural(rs, "site", "sites"),
		)
	default:
		return fmt.Sprintf(
			"Verdict: prefer %s on risk score (%d vs %d) — both patches need the same %s.",
			columnName(c.Labels[0], c.Left.TargetPath), lRisk, rRisk, plural(ls, "site", "sites"),
		)
	}
}

func columnName(label, fallback string) string {
	if label = strings.TrimSpace(label); label != "" {
		// "Patch A (clean)" reads better as "Patch A" inside a sentence.
		if i := strings.Index(label, " ("); i > 0 {
			return label[:i]
		}
		return label
	}
	if fallback == "" {
		return "the first patch"
	}
	return fallback
}

func plural(n int, one, many string) string {
	if n == 1 {
		return fmt.Sprintf("%d %s", n, one)
	}
	return fmt.Sprintf("%d %s", n, many)
}

// PrintComparison renders the side-by-side table plus a verdict.
//
// The table is column-aligned by plain space padding rather than tabs so it
// looks identical in a terminal, in a CI log and in a redirected file.
func PrintComparison(w io.Writer, c Comparison, p Palette) {
	border := strings.Repeat("=", width)
	sep := strings.Repeat("-", width)

	leftLabel := columnName(c.Labels[0], "A")
	rightLabel := columnName(c.Labels[1], "B")

	rows := buildRows(c)
	metricW := len("Metric")
	leftW := len(leftLabel)
	rightW := len(rightLabel)
	for _, r := range rows {
		metricW = max(metricW, len(r.Metric))
		leftW = max(leftW, len(r.Left))
		rightW = max(rightW, len(r.Right))
	}

	fmt.Fprintf(w, "%s%s\n", p.Cyan, border)
	fmt.Fprintf(w, " %sGREEN CI LIES — PATCH COMPARISON (A vs B)%s\n", p.Bold, p.Reset)
	// Both paths go on their own line each: a wide benchmark path next to the
	// other one would push the header past a standard terminal.
	if c.Left.TargetPath != "" || c.Right.TargetPath != "" {
		for _, t := range []struct{ label, path string }{
			{leftLabel, c.Left.TargetPath},
			{rightLabel, c.Right.TargetPath},
		} {
			fmt.Fprintf(w, " %s%s = %s%s\n", p.Dim, t.label, targetName(t.path), p.Reset)
		}
	}
	fmt.Fprintf(w, "%s%s%s\n", p.Cyan, border, p.Reset)
	fmt.Fprintf(w, " %-*s | %-*s | %-*s | Delta\n", metricW, "Metric", leftW, leftLabel, rightW, rightLabel)
	fmt.Fprintf(w, "%s%s%s\n", p.Dim, sep, p.Reset)

	for _, r := range rows {
		marker := ""
		deltaColour := p.Dim
		if r.Worse {
			marker = " [!]"
			deltaColour = p.Red + p.Bold
		}
		fmt.Fprintf(w, " %-*s | %-*s | %-*s | %s%s%s%s\n",
			metricW, r.Metric, leftW, r.Left, rightW, r.Right,
			deltaColour, r.Delta, p.Reset, marker)
	}

	fmt.Fprintf(w, "%s%s%s\n", p.Dim, sep, p.Reset)
	for _, line := range wrap(c.Verdict(), width-1) {
		fmt.Fprintf(w, "%s%s%s\n", verdictColour(p, c), line, p.Reset)
	}
	fmt.Fprintf(w, "%s%s%s\n", p.Cyan, border, p.Reset)
}

// targetName keeps the header honest without widening the table past a
// standard 80-column terminal; both paths get their own line instead.
func targetName(target string) string {
	if target == "" {
		return "(no target)"
	}
	return target
}

// verdictColour highlights the preferred patch in the verdict line.
func verdictColour(p Palette, c Comparison) string {
	if sitesNeeded(c.Right) > sitesNeeded(c.Left) || c.Right.RiskScore > c.Left.RiskScore {
		return p.Green + p.Bold
	}
	return p.Yellow + p.Bold
}

// ComparisonReport is the machine-readable form of a comparison, so CI can gate
// on it instead of parsing the terminal table.
type ComparisonReport struct {
	SchemaVersion string          `json:"schema_version"`
	Verdict       string          `json:"verdict"`
	Preferred     string          `json:"preferred"`
	Left          FinalReport     `json:"a"`
	Right         FinalReport     `json:"b"`
	Rows          []CompareMetric `json:"metrics"`
}

// CompareMetric is one row of the comparison, in JSON form.
type CompareMetric struct {
	Metric string `json:"metric"`
	A      string `json:"a"`
	B      string `json:"b"`
	Delta  string `json:"delta"`
	Worse  bool   `json:"regression"`
}

// PreferredTarget names the better of the two targets, using the same rules as
// Verdict so the JSON and the table can never disagree.
func (c Comparison) PreferredTarget() string {
	ls, rs := sitesNeeded(c.Left), sitesNeeded(c.Right)
	switch {
	case ls == rs && c.Left.RiskScore == c.Right.RiskScore:
		return ""
	case rs > ls:
		return c.Left.TargetPath
	case ls > rs:
		return c.Right.TargetPath
	case c.Right.RiskScore > c.Left.RiskScore:
		return c.Left.TargetPath
	default:
		return c.Right.TargetPath
	}
}

// ToJSON renders the comparison as deterministic JSON.
func (c Comparison) ToJSON() ([]byte, error) {
	rows := buildRows(c)
	metrics := make([]CompareMetric, 0, len(rows))
	for _, r := range rows {
		metrics = append(metrics, CompareMetric{
			Metric: r.Metric, A: r.Left, B: r.Right, Delta: r.Delta, Worse: r.Worse,
		})
	}

	return marshalCanonical(ComparisonReport{
		SchemaVersion: SchemaVersion,
		Verdict:       c.Verdict(),
		Preferred:     c.PreferredTarget(),
		Left:          c.Left,
		Right:         c.Right,
		Rows:          metrics,
	})
}
