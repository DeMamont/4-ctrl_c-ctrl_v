package greenci

import (
	"bytes"
	"encoding/json"
	"path"
	"path/filepath"
	"strings"
)

// ToolName and ToolVersion identify greenci inside SARIF logs.
const (
	ToolName    = "greenci"
	ToolVersion = "0.1.0"
)

type sarifLog struct {
	Schema  string     `json:"$schema"`
	Version string     `json:"version"`
	Runs    []sarifRun `json:"runs"`
}

type sarifRun struct {
	Tool        sarifTool         `json:"tool"`
	Invocations []sarifInvocation `json:"invocations,omitempty"`
	Results     []sarifResult     `json:"results"`
}

// sarifInvocation records which analyzer produced the data, so a SARIF file
// reviewed in VS Code can be traced to the engine and rules hash that built it.
type sarifInvocation struct {
	ExecutionSuccessful bool           `json:"executionSuccessful"`
	Properties          map[string]any `json:"properties,omitempty"`
}

type sarifTool struct {
	Driver sarifDriver `json:"driver"`
}

type sarifDriver struct {
	Name           string      `json:"name"`
	Version        string      `json:"version"`
	InformationURI string      `json:"informationUri,omitempty"`
	Rules          []sarifRule `json:"rules,omitempty"`
}

type sarifRule struct {
	ID               string           `json:"id"`
	Name             string           `json:"name,omitempty"`
	ShortDescription *sarifMessage    `json:"shortDescription,omitempty"`
	FullDescription  *sarifMessage    `json:"fullDescription,omitempty"`
	DefaultConfig    *sarifRuleConfig `json:"defaultConfiguration,omitempty"`
	Properties       map[string]any   `json:"properties,omitempty"`
}

type sarifRuleConfig struct {
	Level string `json:"level"`
}

type sarifResult struct {
	RuleID           string          `json:"ruleId"`
	RuleIndex        int             `json:"ruleIndex"`
	Level            string          `json:"level"` // "error" | "warning" | "note"
	Message          sarifMessage    `json:"message"`
	Locations        []sarifLocation `json:"locations"`
	RelatedLocations []sarifLocation `json:"relatedLocations,omitempty"`
	Properties       map[string]any  `json:"properties,omitempty"`
}

type sarifMessage struct {
	Text string `json:"text"`
}

type sarifLocation struct {
	ID               int                   `json:"id,omitempty"`
	Message          *sarifMessage         `json:"message,omitempty"`
	PhysicalLocation sarifPhysicalLocation `json:"physicalLocation"`
}

type sarifPhysicalLocation struct {
	ArtifactLocation sarifArtifact `json:"artifactLocation"`
	Region           sarifRegion   `json:"region"`
}

type sarifArtifact struct {
	URI string `json:"uri"`
}

type sarifRegion struct {
	StartLine int `json:"startLine"`
	EndLine   int `json:"endLine"`
}

// ToSARIF converts the final report into a SARIF 2.1.0 log, usable with the
// VS Code SARIF Viewer extension.
//
// Artifact URIs are emitted relative to the directory greenci was started in,
// not relative to --target. That prefix is what makes a click in VS Code resolve
// to a real file when the repository root is open: evidence for
// `--target greenci/testdata/patch_b` is reported as
// `greenci/testdata/patch_b/src/api.ts` rather than a bare `src/api.ts`, which
// would resolve against the wrong directory (and may even hit an unrelated
// `src/` that happens to exist at the root).
//
// Paths stay relative on purpose: an absolute base would make the SARIF file
// machine-specific and break reproducibility across checkouts.
//
// SARIF also requires regions to start at line 1 or later, which is enforced
// here so the log always loads.
func ToSARIF(report FinalReport) ([]byte, error) {
	base := sarifBaseDir(report)
	ruleIndex := make(map[string]int)
	rules := make([]sarifRule, 0, len(report.Findings))
	results := make([]sarifResult, 0, len(report.Findings))

	for _, f := range report.Findings {
		idx, ok := ruleIndex[f.RuleID]
		if !ok {
			idx = len(rules)
			ruleIndex[f.RuleID] = idx
			rules = append(rules, sarifRule{
				ID:   f.RuleID,
				Name: f.RuleID,
				ShortDescription: &sarifMessage{
					Text: f.Message,
				},
				FullDescription: &sarifMessage{
					Text: findingText(f),
				},
				DefaultConfig: &sarifRuleConfig{Level: sarifLevel(f.Severity)},
			})
		}

		results = append(results, sarifResult{
			RuleID:    f.RuleID,
			RuleIndex: idx,
			Level:     sarifLevel(f.Severity),
			Message:   sarifMessage{Text: findingText(f)},
			Locations: []sarifLocation{
				{
					Message:          &sarifMessage{Text: f.Message},
					PhysicalLocation: toSARIFPhysicalLocation(f.Evidence, base),
				},
			},
			RelatedLocations: relatedLocations(f.RelatedLocations, base),
			Properties: map[string]any{
				"weight":          f.Weight,
				"ruleDefinitions": f.RuleDefinitions,
				"entryPoints":     f.EntryPoints,
				"businessRule":    f.BusinessRule,
				"riskScore":       report.RiskScore,
				"riskLevel":       report.RiskLevel,
			},
		})
	}

	log := sarifLog{
		Schema:  "https://json.schemastore.org/sarif-2.1.0.json",
		Version: "2.1.0",
		Runs: []sarifRun{
			{
				Tool: sarifTool{
					Driver: sarifDriver{
						Name:    ToolName,
						Version: ToolVersion,
						Rules:   rules,
					},
				},
				Results:     results,
				Invocations: engineInvocation(report),
			},
		},
	}

	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(log); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// engineInvocation turns optional engine metadata into a SARIF invocation. It
// returns nil when the engine reported no provenance, keeping the log clean.
func engineInvocation(report FinalReport) []sarifInvocation {
	if report.Engine == nil {
		return nil
	}
	props := map[string]any{}
	m := report.Engine
	if m.ToolVersion != "" {
		props["engineVersion"] = m.ToolVersion
	}
	if m.RulesVersion != "" {
		props["rulesVersion"] = m.RulesVersion
	}
	if m.RulesHash != "" {
		props["rulesHash"] = m.RulesHash
	}
	if m.AnalyzedFilesCount > 0 {
		props["analyzedFilesCount"] = m.AnalyzedFilesCount
	}
	if len(m.LanguagesDetected) > 0 {
		props["languagesDetected"] = m.LanguagesDetected
	}
	if len(props) == 0 {
		return nil
	}
	return []sarifInvocation{{ExecutionSuccessful: true, Properties: props}}
}

func relatedLocations(snippets []EvidenceSnippet, base string) []sarifLocation {
	if len(snippets) == 0 {
		return nil
	}
	out := make([]sarifLocation, 0, len(snippets))
	for i, s := range snippets {
		out = append(out, sarifLocation{
			ID:               i + 1,
			Message:          &sarifMessage{Text: "Another definition of the same rule"},
			PhysicalLocation: toSARIFPhysicalLocation(s, base),
		})
	}
	return out
}

func toSARIFPhysicalLocation(s EvidenceSnippet, base string) sarifPhysicalLocation {
	start := max(1, s.StartLine)
	end := max(start, s.EndLine)
	return sarifPhysicalLocation{
		ArtifactLocation: sarifArtifact{URI: sarifLocationURI(base, s.File)},
		Region:           sarifRegion{StartLine: start, EndLine: end},
	}
}

// sarifLocationURI resolves one evidence path against the target prefix.
//
// When the target is itself a single file (an uploaded patch, or a lone source
// file) the engine reports evidence by bare file name, and that name is the
// target — the URI is the target path itself. Joining the two used to produce
// `patch.ts/patch.ts`, a URI that resolves to nothing in VS Code.
func sarifLocationURI(base, file string) string {
	if base == "" {
		return sarifURI(file)
	}
	if path.Base(base) == file {
		return sarifURI(base)
	}
	return sarifURI(joinURIPath(base, file))
}

// joinURIPath prefixes a target-relative evidence path with the target's own
// path so the URI resolves from the directory greenci ran in.
func joinURIPath(base, file string) string {
	file = filepath.ToSlash(strings.ReplaceAll(file, "\\", "/"))
	if base == "" || base == "." {
		return file
	}
	if path.IsAbs(file) {
		// An absolute location is already unambiguous; leave it alone.
		return file
	}
	return path.Join(base, file)
}

// sarifBaseDir normalises the report target into a repository-relative prefix.
// An absolute target or a target outside the working directory yields "" so the
// SARIF keeps plain relative URIs instead of leaking a machine-specific path.
func sarifBaseDir(report FinalReport) string {
	target := strings.TrimSpace(report.TargetPath)
	if target == "" {
		return ""
	}
	clean := path.Clean(filepath.ToSlash(strings.ReplaceAll(target, "\\", "/")))
	if path.IsAbs(clean) || clean == ".." || strings.HasPrefix(clean, "../") {
		return ""
	}
	if clean == "." {
		return ""
	}
	return clean
}

// sarifURI normalises a report path to a relative, forward-slash URI. Engine
// reports may carry Windows separators even when greenci runs on Linux.
func sarifURI(file string) string {
	return path.Clean(filepath.ToSlash(strings.ReplaceAll(file, "\\", "/")))
}

// sarifLevel maps greenci severities onto SARIF notification levels.
func sarifLevel(severity string) string {
	switch strings.ToUpper(strings.TrimSpace(severity)) {
	case "HIGH", "CRITICAL":
		return "error"
	case "MEDIUM":
		return "warning"
	default:
		return "note"
	}
}

// findingText builds the message shown in the editor tooltip.
func findingText(f FinalFinding) string {
	var b strings.Builder
	b.WriteString(f.Message)
	if f.Impact != "" {
		b.WriteString("\n\nImpact: ")
		b.WriteString(f.Impact)
	}
	if f.RuleDefinitions > 1 {
		b.WriteString("\n\n")
		b.WriteString(changeAmplification(f))
	}
	return b.String()
}
