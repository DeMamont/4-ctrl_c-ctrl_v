package webapi

import (
	"encoding/json"
	"net/http"
	"path"
	"strconv"
	"strings"

	"greenci/internal/greenci"
)

// simulateRequest asks one question: "tomorrow a developer changes this rule in
// one entry point - what happens to the other sites?"
type simulateRequest struct {
	Target      string          `json:"target"`
	EntryPoint  string          `json:"entry_point"`
	CustomRules json.RawMessage `json:"custom_rules"`
}

// SimSite is one definition of a duplicated business rule.
type SimSite struct {
	EntryPoint  string `json:"entry_point"`
	File        string `json:"file"`
	StartLine   int    `json:"start_line"`
	EndLine     int    `json:"end_line"`
	Snippet     string `json:"snippet"`
	Verdict     string `json:"verdict"`
	Headline    string `json:"headline"`
	Explanation string `json:"explanation"`
	Selected    bool   `json:"selected"`
}

// SimulateResponse carries the whole simulator state, pre-rendered. The frontend
// only paints `verdict`, `headline` and `explanation` - it never decides what a
// site means.
type SimulateResponse struct {
	Target       string    `json:"target"`
	Available    bool      `json:"available"`
	Reason       string    `json:"reason,omitempty"`
	RuleID       string    `json:"rule_id,omitempty"`
	RuleHash     string    `json:"rule_hash,omitempty"`
	BusinessRule string    `json:"business_rule,omitempty"`
	SitesTotal   int       `json:"sites_total"`
	DriftCount   int       `json:"drift_count"`
	Selected     string    `json:"selected"`
	Summary      string    `json:"summary"`
	Sites        []SimSite `json:"sites"`
}

// Verdict values the UI paints.
const (
	verdictPending = "PENDING"
	verdictPass    = "PASS"
	verdictStale   = "STALE"
)

func (s *Server) handleSimulate(w http.ResponseWriter, r *http.Request) {
	var in simulateRequest
	if !decodeBody(w, r, &in) {
		return
	}

	// Same rules as the rest of the session: sandbox rules can change which
	// definitions count as duplicated, so the simulator must not cheap out and
	// analyze with the repository file.
	result, err := s.analyze(r.Context(), in.Target, in.CustomRules, 1)
	if err != nil {
		writePipelineError(w, err)
		return
	}

	resp := SimulateResponse{
		Target:  result.Rel,
		Sites:   []SimSite{},
		Summary: "This patch defines no shared business rule, so no change can drift out of sync.",
	}
	finding, ok := sharedRuleFinding(result.Report)
	if !ok || len(finding.EntryPoints) == 0 {
		resp.Summary = "No duplicated business rule in this report - there is nothing to fall out of sync."
		writeJSON(w, http.StatusOK, resp)
		return
	}

	resp.Available = true
	resp.RuleID = finding.RuleID
	resp.RuleHash = finding.RuleHash
	resp.BusinessRule = finding.BusinessRule
	resp.Selected = strings.TrimSpace(in.EntryPoint)

	sites := ruleSites(finding)
	resp.SitesTotal = len(sites)

	for _, site := range sites {
		site.Selected = site.EntryPoint == resp.Selected
		switch {
		case resp.Selected == "":
			site.Verdict = verdictPending
			site.Headline = "Unchanged"
			site.Explanation = "Pick an entry point on the left to change the rule there."
		case site.Selected:
			site.Verdict = verdictPass
			site.Headline = "Updated"
			site.Explanation = "The rule now lives here in its new form. This file is the only one that changed."
		default:
			site.Verdict = verdictStale
			site.Headline = "Silently stale"
			site.Explanation = "Still evaluates the old condition. No compiler error, no failing test - the rule is now enforced two different ways."
			resp.DriftCount++
		}
		resp.Sites = append(resp.Sites, site)
	}

	if resp.Selected == "" {
		resp.Summary = "Select an entry point to simulate changing this rule tomorrow."
	} else if resp.DriftCount == 0 {
		resp.Summary = "Every definition of this rule lives in one place, so a change stays consistent."
	} else {
		resp.Summary = "You updated 1 of " + pluralWords(resp.SitesTotal, "site", "sites") +
			". The other " + pluralWords(resp.DriftCount, "site still holds", "sites still hold") +
			" the old rule, and nothing in the build will tell you."
	}
	writeJSON(w, http.StatusOK, resp)
}

// sharedRuleFinding picks the finding with the widest blast radius: the most
// independent definitions of one rule. It is the only finding the simulator can
// reason about.
func sharedRuleFinding(report greenci.FinalReport) (greenci.FinalFinding, bool) {
	best := greenci.FinalFinding{}
	found := false
	for _, f := range report.Findings {
		if f.RuleDefinitions < 2 && len(f.EntryPoints) < 2 {
			continue
		}
		if !found || len(f.EntryPoints) > len(best.EntryPoints) || f.RuleDefinitions > best.RuleDefinitions {
			best = f
			found = true
		}
	}
	return best, found
}

// ruleSites merges the primary evidence and the related locations into one
// ordered list of definitions. The report already carries them in a
// deterministic order, so the list is stable between runs.
func ruleSites(f greenci.FinalFinding) []SimSite {
	snippets := make([]greenci.EvidenceSnippet, 0, 1+len(f.RelatedLocations))
	snippets = append(snippets, f.Evidence)
	snippets = append(snippets, f.RelatedLocations...)

	used := make(map[string]struct{}, len(f.EntryPoints))
	sites := make([]SimSite, 0, len(snippets))
	for _, snippet := range snippets {
		if strings.TrimSpace(snippet.File) == "" {
			continue
		}
		entryPoint := matchEntryPoint(f.EntryPoints, snippet.File, used)
		if entryPoint != "" {
			used[entryPoint] = struct{}{}
		}
		sites = append(sites, SimSite{
			EntryPoint: entryPoint,
			File:       snippet.File,
			StartLine:  snippet.StartLine,
			EndLine:    snippet.EndLine,
			Snippet:    firstHighlight(snippet),
		})
	}
	return sites
}

// matchEntryPoint names the entry point a definition belongs to.
//
// The engine reports entry points and evidence file paths as two separate lists,
// so they are joined by name: `submitPortal` in src/portal.ts, `batch` in
// src/batch.ts. A definition that names no entry point falls back to its file
// stem rather than to a guessed position in the list.
func matchEntryPoint(entryPoints []string, file string, used map[string]struct{}) string {
	stem := strings.ToLower(fileStem(file))
	if stem == "" {
		return ""
	}

	candidates := make([]string, 0, len(entryPoints))
	for _, entryPoint := range entryPoints {
		if trimmed := strings.TrimSpace(entryPoint); trimmed != "" {
			candidates = append(candidates, trimmed)
		}
	}

	// Prefer an exact stem match, then a name that contains the stem
	// (`submitApi` -> api), and only then an unused entry point, so two
	// definitions never claim the same label.
	for _, entryPoint := range candidates {
		if strings.ToLower(entryPoint) == stem {
			return entryPoint
		}
	}
	for _, entryPoint := range candidates {
		if strings.Contains(strings.ToLower(entryPoint), stem) {
			return entryPoint
		}
	}
	for _, entryPoint := range candidates {
		if _, taken := used[entryPoint]; !taken {
			return entryPoint
		}
	}
	return fileStem(file)
}

func fileStem(p string) string {
	base := filepathBase(p)
	return strings.TrimSuffix(base, path.Ext(base))
}

// firstHighlight returns the offending line, or the first line as a fallback.
func firstHighlight(snippet greenci.EvidenceSnippet) string {
	for _, line := range snippet.Lines {
		if line.Highlighted {
			return strings.TrimSpace(line.Content)
		}
	}
	if len(snippet.Lines) > 0 {
		return strings.TrimSpace(snippet.Lines[0].Content)
	}
	return ""
}

// filepathBase is filepath.Base for the forward-slash paths a report carries.
func filepathBase(p string) string {
	parts := strings.Split(strings.ReplaceAll(p, "\\", "/"), "/")
	return parts[len(parts)-1]
}

// pluralWords renders "1 site" / "3 sites".
func pluralWords(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return strconv.Itoa(n) + " " + many
}
