package greenci

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

// comparisonFixture is the canonical A-vs-B pair the demo shows: a clean patch
// that keeps one definition, and a risky one that fans it out to three sites.
func comparisonFixture() Comparison {
	clean := FinalReport{
		TargetPath: "benchmarks/patch_a",
		RiskScore:  0,
		RiskLevel:  "LOW",
		Metrics:    Metrics{MaxNestingDepth: 1},
	}
	risky := FinalReport{
		TargetPath: "benchmarks/patch_b",
		RiskScore:  74,
		RiskLevel:  "HIGH",
		Metrics:    Metrics{DuplicationCount: 1, MaxNestingDepth: 1},
		Findings: []FinalFinding{{
			RuleID:          "DUPLICATE_BUSINESS_RULE",
			RuleDefinitions: 3,
			EntryPoints:     []string{"batch", "submitApi", "submitPortal"},
		}},
	}
	return Comparison{
		Left:   clean,
		Right:  risky,
		Labels: [2]string{"Patch A (clean)", "Patch B (risky)"},
	}
}

func TestComparisonRowsExposeChangeAmplification(t *testing.T) {
	rows := buildRows(comparisonFixture())
	if len(rows) != 5 {
		t.Fatalf("expected 5 rows, got %d", len(rows))
	}

	byMetric := make(map[string]compareRow, len(rows))
	for _, r := range rows {
		byMetric[r.Metric] = r
	}

	sites := byMetric["Sites Needed per Change"]
	if sites.Left != "1" || sites.Right != "3" {
		t.Errorf("sites row = %q / %q, want 1 / 3", sites.Left, sites.Right)
	}
	if !sites.Worse {
		t.Error("three sites instead of one is a regression, but Worse is false")
	}

	eps := byMetric["Affected Entry Points"]
	if eps.Left != "0" || eps.Right != "3 (fragmented)" {
		t.Errorf("entry point row = %q / %q, want 0 / 3 (fragmented)", eps.Left, eps.Right)
	}

	// The clean patch has no findings, so nesting is the only equal metric.
	if nesting := byMetric["Max Nesting Depth"]; nesting.Worse {
		t.Error("equal nesting depth reported as a regression")
	}
}

func TestComparisonVerdictPrefersCleanPatch(t *testing.T) {
	c := comparisonFixture()

	verdict := c.Verdict()
	if !strings.Contains(verdict, "prefer Patch A") {
		t.Errorf("verdict does not prefer the clean patch: %s", verdict)
	}
	if !strings.Contains(verdict, "1 site instead of 3") {
		t.Errorf("verdict does not state the amplification: %s", verdict)
	}
	if got := c.PreferredTarget(); got != "benchmarks/patch_a" {
		t.Errorf("PreferredTarget = %q, want benchmarks/patch_a", got)
	}
}

// TestComparisonVerdictAgreesWithPreferredTarget guards the branch where both
// patches need the same number of sites and only the risk score differs: the
// verdict must follow the lower score, not always the left column.
func TestComparisonVerdictAgreesWithPreferredTarget(t *testing.T) {
	c := comparisonFixture()
	// Strip the duplication so both need a single site; only risk remains.
	c.Right.Findings = nil
	c.Right.Metrics.DuplicationCount = 0
	c.Left.RiskScore, c.Left.RiskLevel = 40, "MEDIUM"
	c.Right.RiskScore, c.Right.RiskLevel = 10, "LOW"

	if got := c.PreferredTarget(); got != "benchmarks/patch_b" {
		t.Fatalf("PreferredTarget = %q, want the lower-risk benchmarks/patch_b", got)
	}
	if verdict := c.Verdict(); !strings.Contains(verdict, "prefer Patch B") {
		t.Errorf("verdict names the wrong column: %s", verdict)
	}

	// Mirrored: now the left patch is the safer one.
	c.Left.RiskScore, c.Right.RiskScore = 10, 90
	if got := c.PreferredTarget(); got != "benchmarks/patch_a" {
		t.Errorf("PreferredTarget = %q, want benchmarks/patch_a", got)
	}
	if verdict := c.Verdict(); !strings.Contains(verdict, "prefer Patch A") {
		t.Errorf("verdict names the wrong column: %s", verdict)
	}
}

// TestComparisonJSONMatchesTable keeps the machine-readable report and the
// human table derived from one source, so CI can never gate on a different
// reading than the demo shows.
func TestComparisonJSONMatchesTable(t *testing.T) {
	c := comparisonFixture()

	data, err := c.ToJSON()
	if err != nil {
		t.Fatalf("ToJSON: %v", err)
	}

	var decoded ComparisonReport
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if decoded.Verdict != c.Verdict() {
		t.Errorf("JSON verdict %q != table verdict %q", decoded.Verdict, c.Verdict())
	}
	if decoded.Preferred != "benchmarks/patch_a" {
		t.Errorf("JSON preferred = %q, want benchmarks/patch_a", decoded.Preferred)
	}
	if len(decoded.Rows) != len(buildRows(c)) {
		t.Errorf("JSON has %d rows, table has %d", len(decoded.Rows), len(buildRows(c)))
	}

	again, err := c.ToJSON()
	if err != nil {
		t.Fatalf("ToJSON second run: %v", err)
	}
	if !bytes.Equal(data, again) {
		t.Error("comparison JSON is not byte-for-byte reproducible")
	}
}

// TestComparisonPrintsBothColumns checks the renderer keeps ANSI codes out of
// the plain palette and names both targets.
func TestComparisonPrintsBothColumns(t *testing.T) {
	var b bytes.Buffer
	PrintComparison(&b, comparisonFixture(), NewPalette(false))

	out := b.String()
	for _, want := range []string{
		"PATCH COMPARISON",
		"benchmarks/patch_a",
		"benchmarks/patch_b",
		"74/100 [HIGH]",
		"Sites Needed per Change",
		"prefer Patch A",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("comparison output missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "\x1b[") {
		t.Error("plain palette still emitted ANSI escape codes")
	}
}

// TestComparisonFitsEightyColumns protects the live demo: a table wider than a
// standard terminal wraps and destroys the alignment the slide depends on.
func TestComparisonFitsEightyColumns(t *testing.T) {
	var b bytes.Buffer
	c := comparisonFixture()
	// Realistic, long benchmark paths.
	c.Left.TargetPath = "benchmarks/patch_a_somewhat_long_name"
	c.Right.TargetPath = "benchmarks/patch_b_somewhat_long_name"
	PrintComparison(&b, c, NewPalette(false))

	for _, line := range strings.Split(b.String(), "\n") {
		if n := len(line); n > 80 {
			t.Errorf("line is %d columns wide, will wrap in a demo terminal: %q", n, line)
		}
	}
}
