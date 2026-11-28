package greenci

import (
	"bytes"
	"strings"
	"testing"
)

func markdownFixture() FinalReport {
	return FinalReport{
		TargetPath: "benchmarks/patch_b",
		RiskScore:  74,
		RiskLevel:  "HIGH",
		Summary:    "Maintainability risk: HIGH (74/100). Findings: 1, duplicate clusters: 1.",
		Metrics:    Metrics{DuplicationCount: 1, MaxNestingDepth: 1},
		Findings: []FinalFinding{{
			RuleID:          "DUPLICATE_BUSINESS_RULE",
			RuleHash:        "9ebed29e074609a4",
			Severity:        "HIGH",
			Weight:          74,
			RuleDefinitions: 3,
			EntryPoints:     []string{"batch", "submitApi", "submitPortal"},
			BusinessRule:    "o.ready && !o.hold",
			Impact:          "Identical rule logic is defined in 3 places.",
			Message:         "Duplicated business rule (3 definitions)",
			Evidence: EvidenceSnippet{
				File: "src/api.ts", StartLine: 4, EndLine: 4,
				Lines: []Line{
					{Number: 3, Content: "export function submitApi(o) {"},
					{Number: 4, Content: "  if (o.ready && !o.hold) {", Highlighted: true},
				},
			},
		}},
	}
}

func TestMarkdownIsDeterministic(t *testing.T) {
	opts := MarkdownOptions{
		ReproduceCommand: "docker run --rm --network none -v \"$PWD:/workspace\" greenci --target 'benchmarks/patch_b' --verify-runs 5",
		JSONHash:         strings.Repeat("ab", 32),
		VerifyRuns:       5,
	}

	first := ToMarkdown(markdownFixture(), opts)
	for i := 0; i < 5; i++ {
		if again := ToMarkdown(markdownFixture(), opts); !bytes.Equal(first, again) {
			t.Fatalf("markdown run %d differs; a bot comment would churn on every push", i+2)
		}
	}
}

func TestMarkdownCarriesEvidenceAndVerification(t *testing.T) {
	hash := strings.Repeat("3f", 32)
	out := string(ToMarkdown(markdownFixture(), MarkdownOptions{
		ReproduceCommand: "docker run --rm greenci --target 'benchmarks/patch_b' --verify-runs 5",
		JSONHash:         hash,
		VerifyRuns:       5,
	}))

	for _, want := range []string{
		"DUPLICATE_BUSINESS_RULE",   // which rule was violated
		"9ebed29e074609a4",          // rule fingerprint
		"src/api.ts",                // clickable evidence location
		"if (o.ready && !o.hold) {", // the offending code
		"submitApi",                 // affected entry point
		"74/100",                    // risk score
		"```ts",                     // fenced, syntax-highlighted snippet
		hash,                        // determinism fingerprint
		"--verify-runs 5",           // one command to verify
		"`5/5` runs produced the identical SHA-256", // determinism claim
	} {
		if !strings.Contains(out, want) {
			t.Errorf("markdown missing %q:\n%s", want, out)
		}
	}

	if strings.Contains(out, "\x1b[") {
		t.Error("markdown must not contain terminal escape codes")
	}
}

// TestMarkdownEscapesTableBreakingContent guards against a finding whose text
// contains pipes or newlines, which would silently break the Markdown tables.
func TestMarkdownEscapesTableBreakingContent(t *testing.T) {
	report := markdownFixture()
	report.Findings[0].Message = "pipe | inside\nnewline"

	out := string(ToMarkdown(report, MarkdownOptions{}))

	// Every pipe in the prose must be escaped; table rows and fenced code blocks
	// may legitimately contain raw ones.
	inFence := false
	for _, line := range strings.Split(out, "\n") {
		if strings.HasPrefix(line, "```") {
			inFence = !inFence
			continue
		}
		if inFence || strings.HasPrefix(line, "|") {
			continue
		}
		if strings.Contains(strings.ReplaceAll(line, `\|`, ""), "|") {
			t.Errorf("unescaped pipe outside a table row: %s", line)
		}
	}
	if !strings.Contains(out, `pipe \| inside newline`) {
		t.Errorf("pipe was not escaped for the table:\n%s", out)
	}
}

func TestMarkdownOmitsCommandWhenUnknown(t *testing.T) {
	out := string(ToMarkdown(markdownFixture(), MarkdownOptions{}))
	if strings.Contains(out, "docker run") {
		t.Error("markdown invented a reproduce command it was not given")
	}
	if !strings.Contains(out, "DUPLICATE_BUSINESS_RULE") {
		t.Error("omitting the command must not suppress the findings")
	}
}

// TestMarkdownBadgeUsesEffectiveRiskLevel guards a self-contradiction: a MEDIUM
// report that fails `--fail-on high` because one finding is HIGH must not render
// a calm MEDIUM badge in the review comment.
func TestMarkdownBadgeUsesEffectiveRiskLevel(t *testing.T) {
	report := markdownFixture()
	report.RiskScore, report.RiskLevel = 49, "MEDIUM"

	out := string(ToMarkdown(report, MarkdownOptions{}))
	if !strings.Contains(out, "HIGH RISK") {
		t.Errorf("badge hides the escalating finding:\n%s", out)
	}
	if !strings.Contains(out, "fails `--fail-on high`") {
		t.Errorf("review does not explain why a MEDIUM report fails the gate:\n%s", out)
	}
}

func TestMarkdownCleanReportSaysMergeable(t *testing.T) {
	report := FinalReport{
		TargetPath: "benchmarks/patch_a",
		RiskScore:  0,
		RiskLevel:  "LOW",
		Summary:    "Maintainability risk: LOW (0/100). Findings: 0, duplicate clusters: 0.",
	}
	out := string(ToMarkdown(report, MarkdownOptions{}))
	if !strings.Contains(out, "safe to merge") {
		t.Errorf("clean report does not state the gate outcome:\n%s", out)
	}
}
