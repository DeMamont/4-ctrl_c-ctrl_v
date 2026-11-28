package greenci

import (
	"bytes"
	"fmt"
	"path"
	"strings"
)

// MarkdownOptions carries the presentation-only data that a review comment needs
// but the report itself does not know about.
type MarkdownOptions struct {
	// ReproduceCommand is shown verbatim so a reviewer can re-run the gate. An
	// empty value omits the block instead of printing a half-built command.
	ReproduceCommand string
	// JSONHash is the SHA-256 of the canonical JSON report, used as the
	// determinism fingerprint in the verification footer.
	JSONHash string
	// VerifyRuns is echoed in the footer, e.g. 5 for "5/5 identical".
	VerifyRuns int
}

// ToMarkdown renders a GitHub-flavoured review comment.
//
// The output is deterministic: no timestamps, no absolute paths, and no map
// iteration, so re-running the gate on unchanged code produces an identical
// comment. That is what lets it be posted as a bot review without churn.
func ToMarkdown(report FinalReport, opts MarkdownOptions) []byte {
	var b bytes.Buffer

	fmt.Fprintf(&b, "## %s %s\n\n", riskBadge(report.EffectiveRiskLevel()), markdownTitle(report))
	fmt.Fprintf(&b, "**Risk score:** `%d/100` · **Level:** `%s` · **Findings:** `%d`\n\n",
		report.RiskScore, strings.ToUpper(report.EffectiveRiskLevel()), len(report.Findings))
	// A MEDIUM report with one HIGH finding fails `--fail-on high`, so say so
	// instead of letting the reviewer see a calm MEDIUM badge.
	if severity := report.EscalatingSeverity(); severity != "" {
		fmt.Fprintf(&b, "> ⚠️ Escalated by a finding: report risk is `%s`, but one finding is `%s`, so this fails `--fail-on %s`.\n\n",
			strings.ToUpper(report.RiskLevel), severity, strings.ToLower(severity))
	}
	fmt.Fprintf(&b, "> %s\n\n", oneLine(report.Summary))

	if len(report.Findings) == 0 {
		b.WriteString("No architectural risks detected. This patch is safe to merge from the quality-gate perspective.\n\n")
	}

	for i, f := range report.Findings {
		fmt.Fprintf(&b, "### %d. `%s` — %s\n\n", i+1, f.RuleID, markdownEscape(f.Message))
		fmt.Fprintf(&b, "| Field | Value |\n| --- | --- |\n")
		fmt.Fprintf(&b, "| Severity | `%s` |\n", f.Severity)
		fmt.Fprintf(&b, "| Weight | `+%d` |\n", f.Weight)
		if f.RuleHash != "" {
			fmt.Fprintf(&b, "| Rule hash | `%s` |\n", f.RuleHash)
		}
		if f.RuleDefinitions > 1 {
			fmt.Fprintf(&b, "| Sites to update | `%d` |\n", f.RuleDefinitions)
		}
		if len(f.EntryPoints) > 0 {
			fmt.Fprintf(&b, "| Entry points | %s |\n", markdownCodeList(f.EntryPoints))
		}
		b.WriteString("\n")

		if f.Impact != "" {
			fmt.Fprintf(&b, "**Why this matters:** %s\n\n", markdownEscape(f.Impact))
		}
		if amp := changeAmplification(f); amp != "" {
			fmt.Fprintf(&b, "**Change amplification:** %s\n\n", markdownEscape(amp))
		}
		if f.BusinessRule != "" {
			fmt.Fprintf(&b, "**Business rule:** `%s`\n\n", inlineCode(f.BusinessRule))
		}

		writeMarkdownSnippet(&b, f.Evidence)
		for _, rel := range f.RelatedLocations {
			writeMarkdownSnippet(&b, rel)
		}
	}

	b.WriteString("### Metrics\n\n")
	fmt.Fprintf(&b, "| duplication_count | max_nesting_depth | magic_numbers | diff_bloat_ratio | empty_test_asserts |\n")
	fmt.Fprintf(&b, "| --- | --- | --- | --- | --- |\n")
	fmt.Fprintf(&b, "| %d | %d | %d | %.2f | %d |\n\n",
		report.Metrics.DuplicationCount, report.Metrics.MaxNestingDepth,
		report.Metrics.MagicNumbers, report.Metrics.DiffBloatRatio,
		report.Metrics.EmptyTestAsserts)

	writeVerificationFooter(&b, report, opts)
	return b.Bytes()
}

func writeVerificationFooter(b *bytes.Buffer, report FinalReport, opts MarkdownOptions) {
	if opts.ReproduceCommand == "" && opts.JSONHash == "" {
		return
	}

	b.WriteString("### Verify locally (100% reproducible)\n\n")
	if opts.JSONHash != "" {
		if opts.VerifyRuns > 1 {
			fmt.Fprintf(b, "`%d/%d` runs produced the identical SHA-256:\n\n", opts.VerifyRuns, opts.VerifyRuns)
		} else {
			b.WriteString("Canonical report SHA-256:\n\n")
		}
		fmt.Fprintf(b, "```\n%s\n```\n\n", opts.JSONHash)
	}
	if opts.ReproduceCommand != "" {
		b.WriteString("```bash\n")
		b.WriteString(opts.ReproduceCommand)
		b.WriteString("\n```\n\n")
	}

	if report.Engine != nil {
		b.WriteString("Produced by ")
		parts := make([]string, 0, 3)
		if report.Engine.ToolVersion != "" {
			parts = append(parts, fmt.Sprintf("engine `v%s`", report.Engine.ToolVersion))
		}
		if report.Engine.RulesVersion != "" {
			parts = append(parts, fmt.Sprintf("rules `v%s`", report.Engine.RulesVersion))
		}
		if report.Engine.RulesHash != "" {
			parts = append(parts, fmt.Sprintf("rules hash `%s`", report.Engine.RulesHash))
		}
		if len(parts) == 0 {
			b.WriteString("the analyzer engine")
		} else {
			b.WriteString(strings.Join(parts, ", "))
		}
		b.WriteString(".\n")
	}
}

// writeMarkdownSnippet renders one evidence location as a fenced code block with
// the highlighted lines marked `>`.
func writeMarkdownSnippet(b *bytes.Buffer, s EvidenceSnippet) {
	lang := fenceLanguage(s.File)
	fmt.Fprintf(b, "`%s:%s`\n\n", s.File, lineRange(s))
	if len(s.Lines) == 0 {
		b.WriteString("_source not available at analysis time_\n\n")
		return
	}
	fmt.Fprintf(b, "```%s\n", lang)
	for _, line := range s.Lines {
		marker := " "
		if line.Highlighted {
			marker = ">"
		}
		fmt.Fprintf(b, "%s%4d | %s\n", marker, line.Number, line.Content)
	}
	b.WriteString("```\n\n")
}

// fenceLanguage maps a file extension onto a Markdown fence tag so GitHub
// highlights the snippet instead of rendering it as plain text.
func fenceLanguage(file string) string {
	switch strings.ToLower(path.Ext(file)) {
	case ".ts":
		return "ts"
	case ".tsx":
		return "tsx"
	case ".js", ".mjs", ".cjs":
		return "js"
	case ".jsx":
		return "jsx"
	case ".py":
		return "python"
	case ".go":
		return "go"
	case ".json":
		return "json"
	default:
		return ""
	}
}

func riskBadge(level string) string {
	switch strings.ToUpper(level) {
	case "HIGH":
		return "🔴 **HIGH RISK**"
	case "CRITICAL":
		return "🟣 **CRITICAL RISK**"
	case "MEDIUM":
		return "🟡 **MEDIUM RISK**"
	case "LOW":
		return "🟢 **LOW RISK**"
	default:
		return "⚪ **UNKNOWN RISK**"
	}
}

func markdownTitle(r FinalReport) string {
	if r.TargetPath == "" {
		return "Green CI Lies quality gate"
	}
	return fmt.Sprintf("Green CI Lies — `%s`", r.TargetPath)
}

func markdownCodeList(values []string) string {
	out := make([]string, 0, len(values))
	for _, v := range values {
		out = append(out, "`"+inlineCode(v)+"`")
	}
	return strings.Join(out, ", ")
}

// inlineCode neutralises backticks so a value cannot break out of its fence.
func inlineCode(s string) string {
	return strings.ReplaceAll(s, "`", "'")
}

// markdownEscape makes arbitrary report text safe to drop into prose or a table
// cell: newlines are collapsed so a multi-line rule cannot break a table row,
// and pipes are escaped so a value like "a || b" cannot add a column.
func markdownEscape(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(oneLine(s), "`", "'"), "|", `\|`)
}

func oneLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}
