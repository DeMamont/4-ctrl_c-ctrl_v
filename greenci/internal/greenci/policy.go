package greenci

import (
	"fmt"
	"strings"
)

// FailThreshold is the minimum risk level that makes greenci exit non-zero.
// The zero value never fails, so a plain run reports HIGH RISK with exit 0.
type FailThreshold int

const (
	FailNever FailThreshold = iota
	FailOnLow
	FailOnMedium
	FailOnHigh
	FailOnCritical
)

// riskRanks orders risk levels from least to most severe.
var riskRanks = map[string]int{
	"LOW":      int(FailOnLow),
	"MEDIUM":   int(FailOnMedium),
	"HIGH":     int(FailOnHigh),
	"CRITICAL": int(FailOnCritical),
}

// ParseFailThreshold accepts the --fail-on values.
func ParseFailThreshold(value string) (FailThreshold, error) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "", "none", "never":
		return FailNever, nil
	case "low":
		return FailOnLow, nil
	case "medium":
		return FailOnMedium, nil
	case "high":
		return FailOnHigh, nil
	case "critical":
		return FailOnCritical, nil
	default:
		return FailNever, fmt.Errorf("invalid --fail-on %q: expected none, low, medium, high or critical", value)
	}
}

func (t FailThreshold) String() string {
	for name, rank := range riskRanks {
		if int(t) == rank {
			return strings.ToLower(name)
		}
	}
	return "none"
}

// ExceedsThreshold reports whether the report is at least as severe as the
// threshold. The effective level is the worse of the report-wide risk_level and
// the most severe finding, so a partially populated engine report still trips
// the threshold.
func (r FinalReport) ExceedsThreshold(threshold FailThreshold) bool {
	if threshold == FailNever {
		return false
	}
	return effectiveRiskRank(r) >= int(threshold)
}

func effectiveRiskRank(r FinalReport) int {
	rank := riskRanks[strings.ToUpper(strings.TrimSpace(r.RiskLevel))]
	for _, f := range r.Findings {
		if severity := riskRanks[strings.ToUpper(strings.TrimSpace(f.Severity))]; severity > rank {
			rank = severity
		}
	}
	return rank
}

// EffectiveRiskLevel names the level the threshold was actually compared
// against. A MEDIUM report holding one HIGH finding gates as HIGH.
func (r FinalReport) EffectiveRiskLevel() string {
	return rankToLevel(effectiveRiskRank(r))
}

// EscalatingSeverity reports the most severe finding severity, but only when it
// is strictly worse than the report-wide risk_level. It returns "" otherwise, so
// callers can tell "the report itself is HIGH" from "one finding is HIGH".
func (r FinalReport) EscalatingSeverity() string {
	reportRank := riskRanks[strings.ToUpper(strings.TrimSpace(r.RiskLevel))]
	rank := reportRank
	level := ""
	for _, f := range r.Findings {
		severity := strings.ToUpper(strings.TrimSpace(f.Severity))
		if severityRank := riskRanks[severity]; severityRank > rank {
			rank = severityRank
			level = severity
		}
	}
	return level
}

func rankToLevel(rank int) string {
	for name, nameRank := range riskRanks {
		if nameRank == rank {
			return name
		}
	}
	return "UNKNOWN"
}
