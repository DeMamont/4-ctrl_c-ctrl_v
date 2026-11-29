from __future__ import annotations
import hashlib
import json
from collections import defaultdict
from pathlib import Path
from typing import Any, Dict, List, Optional

from src.models import (
    AnalysisMetadata,
    AnalysisReport,
    EvidenceLocation,
    RawFinding,
    RiskLevel,
    Severity,
)
from src.parser import UIRNode, UniversalParser

DEFAULT_RULES_CONFIG: Dict[str, Any] = {
    "version": "1.0.0",
    "min_tokens_for_duplicate": 5,      # Ignore trivial 1-liners like `x => x.id`
    "max_allowed_branches": 4,          # Max branching/logical ops before flagging complexity
    "max_allowed_depth": 3,             # Max nesting depth of if/loop blocks
    "safe_literals": {"0", "1", "-1", "true", "false", "null", "none", '""', "''"},
    "weights": {
        "DUPLICATE_BUSINESS_RULE": 30,  # Base penalty for duplicated logic
        "HIGH_COMPLEXITY": 15,          # Penalty per excess branch
        "MAGIC_LITERAL": 8,             # Penalty per hardcoded value in a condition
    },
    "thresholds": {
        "medium": 25,
        "high": 50,
    },
}


class RuleEngine:
    """
    Language-agnostic static analysis engine.
    Consumes Unified IR (UIRNode) trees from UniversalParser, runs structural
    risk detectors, and produces a deterministic AnalysisReport.
    """

    def __init__(self, config: dict[str, Any] | None = None):
        self.config = config or DEFAULT_RULES_CONFIG
        self.parser = UniversalParser()

    def _collect_nodes_by_kind(self, root: UIRNode, target_kinds: tuple[str, ...]) -> List[UIRNode]:
        """Recursively traverses the UIR tree (DFS) and collects all nodes matching target_kinds."""
        found: List[UIRNode] = []
        if root.kind in target_kinds:
            found.append(root)
        for child in root.children:
            found.extend(self._collect_nodes_by_kind(child, target_kinds))
        return found

    def _collect_top_level_logic_ops(self, node: UIRNode) -> List[UIRNode]:
        """
        Collects top-level LOGIC_OP subtrees inside a function without recursing
        into nested LOGIC_OPs (prevents double-counting `!o.hold` inside `o.ready && !o.hold`).
        """
        found: List[UIRNode] = []
        if node.kind == "LOGIC_OP":
            return [node]
        for child in node.children:
            # Stop at nested function boundaries; they are analyzed independently
            if child.kind == "FUNC":
                continue
            found.extend(self._collect_top_level_logic_ops(child))
        return found

    def _measure_complexity(self, node: UIRNode, current_depth: int = 0) -> tuple[int, int]:
        """Returns (decision_points_count, max_nesting_depth) for a subtree."""
        branches = 0
        max_depth = current_depth

        if node.kind in ("BRANCH", "LOOP", "LOGIC_OP"):
            branches += 1
            if node.kind in ("BRANCH", "LOOP"):
                current_depth += 1
                max_depth = max(max_depth, current_depth)

        for child in node.children:
            c_branches, c_depth = self._measure_complexity(child, current_depth)
            branches += c_branches
            max_depth = max(max_depth, c_depth)

        return branches, max_depth

    def _compute_rules_hash(self) -> str:
        """Generates a deterministic SHA-256 fingerprint of the active rules configuration."""
        def _normalize_for_json(obj: Any) -> Any:
            if isinstance(obj, set):
                return sorted(obj)
            return obj

        serialized = json.dumps(self.config, sort_keys=True, default=_normalize_for_json)
        return hashlib.sha256(serialized.encode("utf-8")).hexdigest()[:16]

    def analyze_sources(
        self,
        sources: List[tuple[str, bytes]],
        target_name: str = "target",
    ) -> AnalysisReport:
        """
        Core analysis pipeline operating purely on in-memory (filename, raw_bytes) pairs.
        Guarantees deterministic output regardless of OS path separators or input ordering.
        """
        parsed_files: List[tuple[str, str, UIRNode]] = []

        # Step 1: Normalize Windows/POSIX slashes explicitly so Linux/Docker matches Windows
        normalized_sources = sorted(
            ((Path(fname.replace("\\", "/")).as_posix(), raw) for fname, raw in sources),
            key=lambda item: item[0],
        )

        # Step 2: Parse supported files into language-agnostic UIR trees
        for file_path, raw_bytes in normalized_sources:
            lang = self.parser.detect_language(file_path)
            if not lang:
                continue
            uir_root = self.parser.parse_source(raw_bytes, file_path)
            if uir_root:
                parsed_files.append((file_path, lang, uir_root))

        findings: List[RawFinding] = []
        # Maps canonical_hash -> list of (file_path, UIRNode, canonical_sexpr, entry_point)
        duplicate_clusters: Dict[str, List[tuple[str, UIRNode, str, str]]] = defaultdict(list)

        total_functions = 0
        max_complexity_seen = 0
        max_depth_seen = 0
        magic_literals_count = 0

        # Step 3: Run per-file structural detectors
        for file_path, _lang, root in parsed_files:
            funcs = self._collect_nodes_by_kind(root, ("FUNC",))
            total_functions += len(funcs)

            for fn in funcs:
                entry_point = fn.symbol_name or Path(file_path).stem

                # Detector A (Collection): Prefer expression-level LOGIC_OP hashing so
                # `function f(o) { return o.ready && !o.hold; }` matches `items.filter(x => x.ready && !x.hold)`.
                logic_ops = self._collect_top_level_logic_ops(fn)
                candidates = logic_ops if logic_ops else [fn]

                for cand in candidates:
                    sexpr = cand.to_canonical_sexpr()
                    if len(sexpr.split()) >= self.config["min_tokens_for_duplicate"]:
                        duplicate_clusters[cand.canonical_hash()].append(
                            (file_path, cand, sexpr, entry_point)
                        )

                # Detector B: High logical complexity / deep nesting
                branches, depth = self._measure_complexity(fn)
                max_complexity_seen = max(max_complexity_seen, branches)
                max_depth_seen = max(max_depth_seen, depth)

                if (
                    branches > self.config["max_allowed_branches"]
                    or depth > self.config["max_allowed_depth"]
                ):
                    excess = max(1, branches - self.config["max_allowed_branches"])
                    impact = self.config["weights"]["HIGH_COMPLEXITY"] * excess
                    findings.append(
                        RawFinding(
                            rule_id="HIGH_COMPLEXITY",
                            rule_hash=fn.canonical_hash(),
                            title=f"High logical complexity ({branches} branches, depth {depth})",
                            severity=Severity.WARNING if excess == 1 else Severity.HIGH,
                            score_impact=impact,
                            rule_definitions=1,
                            entry_points=[entry_point],
                            message=(
                                "Too many nested branches or logical conditions in a single block, "
                                "increasing regression risk during maintenance."
                            ),
                            evidence=[
                                EvidenceLocation(
                                    file=file_path,
                                    start_line=fn.start_line,
                                    end_line=fn.end_line,
                                    snippet=fn.raw_snippet,
                                    symbol_name=entry_point,
                                )
                            ],
                        )
                    )

            # Detector C: Hardcoded magic literals inside conditional/comparison logic
            conditions = self._collect_nodes_by_kind(root, ("BRANCH", "COMP_OP"))
            seen_magic_lines: set[tuple[str, int, str]] = set()

            for cond in conditions:
                for lit in self._collect_nodes_by_kind(cond, ("LITERAL",)):
                    if lit.value.lower() in self.config["safe_literals"]:
                        continue

                    loc_key = (file_path, lit.start_line, lit.value)
                    if loc_key in seen_magic_lines:
                        continue
                    seen_magic_lines.add(loc_key)

                    magic_literals_count += 1
                    findings.append(
                        RawFinding(
                            rule_id="MAGIC_LITERAL",
                            title=f"Hardcoded literal in condition: {lit.value}",
                            severity=Severity.INFO,
                            score_impact=self.config["weights"]["MAGIC_LITERAL"],
                            rule_definitions=1,
                            message=f"Literal {lit.value} is hardcoded directly in logic without a named constant.",
                            evidence=[
                                EvidenceLocation(
                                    file=file_path,
                                    start_line=lit.start_line,
                                    end_line=lit.end_line,
                                    snippet=lit.raw_snippet,
                                )
                            ],
                        )
                    )

        # Step 4: Evaluate duplicate clusters
        dup_cluster_count = 0
        for rule_hash, items in duplicate_clusters.items():
            min_copies = self.config.get("min_copies", 2)
            if len(items) < min_copies:
                continue
            dup_cluster_count += 1
            n = len(items)
            base_weight = self.config["weights"]["DUPLICATE_BUSINESS_RULE"]

            # Non-linear risk penalty: 2 copies = 20, 3 copies = 49, 4 copies = 83
            impact = int(round(base_weight * ((n - 1) ** 1.3)))

            evidence_list = [
                EvidenceLocation(
                    file=fpath,
                    start_line=node.start_line,
                    end_line=node.end_line,
                    snippet=node.raw_snippet,
                    symbol_name=ep,
                )
                for fpath, node, _, ep in items
            ]
            entry_points = sorted({ep for _, _, _, ep in items if ep})

            findings.append(
                RawFinding(
                    rule_id="DUPLICATE_BUSINESS_RULE",
                    rule_hash=rule_hash,
                    title=f"Duplicated business rule ({n} definitions)",
                    severity=Severity.HIGH if n >= 3 else Severity.WARNING,
                    score_impact=impact,
                    rule_definitions=n,
                    entry_points=entry_points,
                    message=(
                        f"Identical rule logic is independently defined in {n} places "
                        f"({', '.join(entry_points)}). Future rule changes risk partial updates."
                    ),
                    evidence=evidence_list,
                    canonical_signature=items[0][2],
                )
            )

        # Step 5: Aggregate risk score and determine quality gate verdict
        raw_score = sum(f.score_impact for f in findings)
        risk_score = min(100, raw_score)

        if risk_score >= self.config["thresholds"]["high"]:
            risk_level = RiskLevel.HIGH
        elif risk_score >= self.config["thresholds"]["medium"]:
            risk_level = RiskLevel.MEDIUM
        else:
            risk_level = RiskLevel.LOW

        report = AnalysisReport(
            target=target_name,
            risk_score=risk_score,
            risk_level=risk_level,
            passed_gate=risk_level != RiskLevel.HIGH,
            summary=(
                f"Maintainability risk: {risk_level.value} ({risk_score}/100). "
                f"Findings: {len(findings)}, duplicate clusters: {dup_cluster_count}."
            ),
            metrics={
                "total_functions": total_functions,
                "duplicate_clusters": dup_cluster_count,
                "max_complexity": max_complexity_seen,
                "max_nesting_depth": max_depth_seen,
                "magic_literals": magic_literals_count,
            },
            findings=findings,
            metadata=AnalysisMetadata(
                tool_version="0.1.0",
                rules_version=self.config["version"],
                rules_hash=self._compute_rules_hash(),
                analyzed_files_count=len(parsed_files),
                languages_detected=[lang for _, lang, _ in parsed_files],
            ),
        )

        return report.finalize()

    def analyze_paths(self, target_path: str) -> AnalysisReport:
        """Reads a single file or recursively scans a directory and delegates to analyze_sources."""
        target = Path(target_path)
        files = [target] if target.is_file() else sorted(p for p in target.rglob("*") if p.is_file())
        sources = [
            (p.as_posix(), p.read_bytes())
            for p in files
            if self.parser.detect_language(p)
        ]
        return self.analyze_sources(sources, target_name=target.as_posix())