package greenci

// SchemaVersion is the version of the final report schema produced by greenci.
const SchemaVersion = "1.0.0"

// RawReport is the contract with the analyzer engine (Participants 1 & 2):
// the engine emits it, greenci consumes it.
type RawReport struct {
	TargetPath string       `json:"target_path"`
	RiskScore  int          `json:"risk_score"` // 0..100
	RiskLevel  string       `json:"risk_level"` // LOW | MEDIUM | HIGH
	Metrics    Metrics      `json:"metrics"`
	Findings   []RawFinding `json:"findings"`
}

type Metrics struct {
	DuplicationCount int     `json:"duplication_count"`
	MaxNestingDepth  int     `json:"max_nesting_depth"`
	MagicNumbers     int     `json:"magic_numbers"`
	DiffBloatRatio   float64 `json:"diff_bloat_ratio"`
	EmptyTestAsserts int     `json:"empty_test_asserts"`
}

// RawFinding is a single architectural risk reported by the engine.
//
// Findings that describe the same duplicated business rule must be grouped into
// one incident (they may share RuleHash) and must report how many independent
// definitions of that rule exist, so the report can express change
// amplification: "changing this rule requires touching N sites".
type RawFinding struct {
	RuleID           string     `json:"rule_id"` // e.g. "RULE_FRAGMENTATION"
	RuleHash         string     `json:"rule_hash,omitempty"`
	Severity         string     `json:"severity"` // HIGH | MEDIUM | LOW
	Weight           int        `json:"weight"`   // contribution to RiskScore
	Message          string     `json:"message"`
	Impact           string     `json:"impact,omitempty"`
	BusinessRule     string     `json:"business_rule,omitempty"`
	RuleDefinitions  int        `json:"rule_definitions,omitempty"` // independent places defining the rule
	EntryPoints      []string   `json:"entry_points,omitempty"`     // e.g. ["portal", "api", "batch"]
	Location         Location   `json:"location"`
	RelatedLocations []Location `json:"related_locations,omitempty"`
}

type Location struct {
	File      string `json:"file"`
	StartLine int    `json:"start_line"`
	EndLine   int    `json:"end_line"`
}

// FinalReport is the deterministic report emitted by greenci.
type FinalReport struct {
	SchemaVersion string         `json:"schema_version"`
	TargetPath    string         `json:"target_path"`
	RiskScore     int            `json:"risk_score"`
	RiskLevel     string         `json:"risk_level"`
	Summary       string         `json:"summary"`
	Metrics       Metrics        `json:"metrics"`
	Findings      []FinalFinding `json:"findings"`
}

type FinalFinding struct {
	RuleID           string            `json:"rule_id"`
	RuleHash         string            `json:"rule_hash,omitempty"`
	Severity         string            `json:"severity"`
	Weight           int               `json:"weight"`
	Message          string            `json:"message"`
	Impact           string            `json:"impact"`
	BusinessRule     string            `json:"business_rule,omitempty"`
	RuleDefinitions  int               `json:"rule_definitions,omitempty"`
	EntryPoints      []string          `json:"entry_points,omitempty"`
	Evidence         EvidenceSnippet   `json:"evidence"`
	RelatedLocations []EvidenceSnippet `json:"related_evidence,omitempty"`
}

type EvidenceSnippet struct {
	File      string `json:"file"`
	StartLine int    `json:"start_line"`
	EndLine   int    `json:"end_line"`
	Lines     []Line `json:"lines"`
}

type Line struct {
	Number      int    `json:"number"`
	Content     string `json:"content"`
	Highlighted bool   `json:"highlighted"` // true for offending lines, false for context
}
