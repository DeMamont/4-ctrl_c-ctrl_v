package greenci

import (
	"cmp"
	"fmt"
	"math"
	"path/filepath"
	"slices"
	"strings"
)

// BuildOptions controls how a raw engine report becomes the final report.
type BuildOptions struct {
	// DisplayTarget is the target path as given on the command line; it is
	// echoed into the report instead of the absolute path.
	DisplayTarget string
	// ContextLines is the number of context lines around each evidence range.
	ContextLines int
}

// Build converts a raw engine report into the final, normalised report.
//
// Evidence extraction failures are returned as warnings rather than aborting:
// one unreadable file must not destroy the whole report.
func Build(reader *SnippetReader, raw RawReport, opts BuildOptions) (FinalReport, []string) {
	findings := make([]FinalFinding, 0, len(raw.Findings))
	warnings := make([]string, 0)

	for _, rf := range raw.Findings {
		evidence, err := reader.Extract(rf.Location, opts.ContextLines)
		if err != nil {
			warnings = append(warnings, err.Error())
		}

		related := make([]EvidenceSnippet, 0, len(rf.RelatedLocations))
		for _, relLoc := range rf.RelatedLocations {
			snippet, err := reader.Extract(relLoc, 0)
			if err != nil {
				warnings = append(warnings, err.Error())
			}
			related = append(related, snippet)
		}

		findings = append(findings, FinalFinding{
			RuleID:           rf.RuleID,
			RuleHash:         rf.RuleHash,
			Severity:         rf.Severity,
			Weight:           rf.Weight,
			Message:          rf.Message,
			Impact:           rf.Impact,
			BusinessRule:     rf.BusinessRule,
			RuleDefinitions:  rf.RuleDefinitions,
			EntryPoints:      rf.EntryPoints,
			Evidence:         evidence,
			RelatedLocations: related,
		})
	}

	report := FinalReport{
		SchemaVersion: SchemaVersion,
		TargetPath:    filepath.ToSlash(filepath.Clean(opts.DisplayTarget)),
		RiskScore:     raw.RiskScore,
		RiskLevel:     raw.RiskLevel,
		Summary: fmt.Sprintf(
			"Detected %d architectural risk(s). Overall risk: %s (%d/100).",
			len(findings), raw.RiskLevel, raw.RiskScore,
		),
		Metrics:  raw.Metrics,
		Findings: findings,
		Engine:   raw.Metadata,
	}

	NormalizeReport(&report)
	return report, warnings
}

// NormalizeReport makes the report byte-for-byte reproducible: floats are
// rounded, slices are non-nil, and every list is sorted by a stable key.
func NormalizeReport(r *FinalReport) {
	r.Metrics.DiffBloatRatio = math.Round(r.Metrics.DiffBloatRatio*100) / 100

	if r.Findings == nil {
		r.Findings = make([]FinalFinding, 0)
	}

	if r.Engine != nil {
		r.Engine.LanguagesDetected = sortedUnique(r.Engine.LanguagesDetected)
	}
	for i := range r.Findings {
		f := &r.Findings[i]
		if f.RelatedLocations == nil {
			f.RelatedLocations = make([]EvidenceSnippet, 0)
		}
		if f.Evidence.Lines == nil {
			f.Evidence.Lines = make([]Line, 0)
		}
		for j := range f.RelatedLocations {
			if f.RelatedLocations[j].Lines == nil {
				f.RelatedLocations[j].Lines = make([]Line, 0)
			}
		}
		f.EntryPoints = sortedUnique(f.EntryPoints)
		slices.SortFunc(f.RelatedLocations, compareEvidence)
	}

	slices.SortFunc(r.Findings, func(a, b FinalFinding) int {
		if c := compareEvidence(a.Evidence, b.Evidence); c != 0 {
			return c
		}
		if c := cmp.Compare(a.RuleID, b.RuleID); c != 0 {
			return c
		}
		return cmp.Compare(a.Message, b.Message)
	})
}

func compareEvidence(a, b EvidenceSnippet) int {
	if c := cmp.Compare(a.File, b.File); c != 0 {
		return c
	}
	if c := cmp.Compare(a.StartLine, b.StartLine); c != 0 {
		return c
	}
	return cmp.Compare(a.EndLine, b.EndLine)
}

// sortedUnique returns a sorted, de-duplicated copy of values. The result is
// always non-nil so it never serialises as JSON null.
func sortedUnique(values []string) []string {
	out := make([]string, 0, len(values))
	seen := make(map[string]struct{}, len(values))
	for _, v := range values {
		v = strings.TrimSpace(v)
		if v == "" {
			continue
		}
		if _, ok := seen[v]; ok {
			continue
		}
		seen[v] = struct{}{}
		out = append(out, v)
	}
	slices.Sort(out)
	return out
}
