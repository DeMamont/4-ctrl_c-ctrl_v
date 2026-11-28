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
	Tool    sarifTool     `json:"tool"`
	Results []sarifResult `json:"results"`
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
// SARIF requires artifact URIs to be relative and slash-separated, and regions
// to start at line 1 or later; both are enforced here so the log always loads.
func ToSARIF(report FinalReport) ([]byte, error) {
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
					PhysicalLocation: toSARIFPhysicalLocation(f.Evidence),
				},
			},
			RelatedLocations: relatedLocations(f.RelatedLocations),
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
				Results: results,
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

func relatedLocations(snippets []EvidenceSnippet) []sarifLocation {
	if len(snippets) == 0 {
		return nil
	}
	out := make([]sarifLocation, 0, len(snippets))
	for i, s := range snippets {
		out = append(out, sarifLocation{
			ID:               i + 1,
			Message:          &sarifMessage{Text: "Another definition of the same rule"},
			PhysicalLocation: toSARIFPhysicalLocation(s),
		})
	}
	return out
}

func toSARIFPhysicalLocation(s EvidenceSnippet) sarifPhysicalLocation {
	start := max(1, s.StartLine)
	end := max(start, s.EndLine)
	return sarifPhysicalLocation{
		ArtifactLocation: sarifArtifact{URI: sarifURI(s.File)},
		Region:           sarifRegion{StartLine: start, EndLine: end},
	}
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
