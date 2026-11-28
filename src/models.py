from __future__ import annotations
import json
from dataclasses import asdict, dataclass, field
from enum import Enum
from typing import Any, Dict, List


class Severity(str, Enum):
    """
    Severity level of an individual finding.
    Inheriting from `str` ensures `json.dumps` serializes values directly
    as plain strings ("INFO", "WARNING", "HIGH") instead of Enum objects.
    """
    INFO = "INFO"
    WARNING = "WARNING"
    HIGH = "HIGH"


class RiskLevel(str, Enum):
    """Overall maintainability risk verdict for the analyzed target."""
    LOW = "LOW"
    MEDIUM = "MEDIUM"
    HIGH = "HIGH"


@dataclass
class EvidenceLocation:
    """
    Exact 1-based source code coordinates proving where a risk was detected.
    All fields are non-nullable strings/ints for safe Go json.Unmarshal.
    """
    file: str               # POSIX-normalized file path (e.g., "src/checks.js")
    start_line: int         # 1-based start line number
    end_line: int           # 1-based end line number
    snippet: str            # Short source code excerpt (up to 5 lines)
    symbol_name: str = ""   # Enclosing function, object key, or file stem


@dataclass
class RawFinding:
    """
    Represents a single detected architectural/maintainability issue.
    For duplicates, multiple occurrences sharing the same `rule_hash` are
    grouped into a single RawFinding incident.
    """
    rule_id: str                                                # e.g., "DUPLICATE_BUSINESS_RULE"
    title: str                                                  # Human-readable summary
    severity: Severity                                          # INFO / WARNING / HIGH
    score_impact: int                                           # Risk points contributed to total score
    rule_definitions: int                                       # Number of independent definitions (e.g., 1 vs 3)
    message: str                                                # Actionable explanation of the risk
    rule_hash: str = ""                                         # Canonical SHA-256 hash for grouping/tracking
    entry_points: List[str] = field(default_factory=list)       # Affected entry points (e.g., ["api", "batch", "portal"])
    evidence: List[EvidenceLocation] = field(default_factory=list)
    canonical_signature: str = ""                               # Alpha-renamed S-expression of the logic

    def normalize(self) -> None:
        """Sorts internal lists deterministically so JSON output never fluctuates between runs."""
        self.evidence.sort(key=lambda e: (e.file, e.start_line, e.end_line, e.snippet))
        self.entry_points = sorted(set(self.entry_points))


@dataclass
class AnalysisMetadata:
    """Audit trail guaranteeing reproducibility and version tracking."""
    tool_version: str
    rules_version: str
    rules_hash: str                                             # SHA-256 fingerprint of the active rules config
    analyzed_files_count: int
    languages_detected: List[str] = field(default_factory=list)


@dataclass
class AnalysisReport:
    """Top-level JSON contract returned by RuleEngine and CLI."""
    target: str
    risk_score: int                     # Clamped 0..100 total maintainability risk score
    risk_level: RiskLevel               # LOW / MEDIUM / HIGH
    passed_gate: bool                   # False if risk_level == HIGH
    summary: str                        # One-line executive verdict
    metrics: Dict[str, int]             # Aggregated numeric counters
    findings: List[RawFinding]          # Deterministically ordered list of incidents
    metadata: AnalysisMetadata          # Tool, rules, and language audit info

    def finalize(self) -> AnalysisReport:
        """
        Enforces canonical ordering across all findings, evidence locations,
        and detected languages to guarantee byte-for-byte reproducibility.
        """
        for finding in self.findings:
            finding.normalize()

        # Sort findings by highest impact first, then break ties deterministically
        self.findings.sort(
            key=lambda f: (
                -f.score_impact,
                f.rule_id,
                f.rule_hash,
                f.evidence[0].file if f.evidence else "",
                f.evidence[0].start_line if f.evidence else 0,
            )
        )
        self.metadata.languages_detected = sorted(set(self.metadata.languages_detected))
        return self

    def to_dict(self) -> Dict[str, Any]:
        """Normalizes the report and recursively converts all dataclasses to plain dicts."""
        self.finalize()
        return asdict(self)

    def to_json(self) -> str:
        """Serializes the finalized report into a pretty-printed UTF-8 JSON string."""
        return json.dumps(self.to_dict(), ensure_ascii=False, indent=2)