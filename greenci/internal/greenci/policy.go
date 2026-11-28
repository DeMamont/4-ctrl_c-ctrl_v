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
