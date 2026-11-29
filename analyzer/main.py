from __future__ import annotations
import argparse
import copy
import json
import sys
import warnings
from pathlib import Path
from typing import Any, Dict, List

# Ensure repo root is importable regardless of working directory
ROOT_DIR = Path(__file__).resolve().parent.parent
if str(ROOT_DIR) not in sys.path:
    sys.path.insert(0, str(ROOT_DIR))

from src.engine import DEFAULT_RULES_CONFIG, RuleEngine

# A rules document may raise the duplication floor; the engine reads
# config["min_copies"]. Declaring the default here keeps the fingerprint of a
# document that omits it identical to the repository rules.json.

SEVERITY_MAP = {
    "HIGH": "HIGH",
    "WARNING": "MEDIUM",
    "INFO": "LOW",
}


def load_rules_config(rules_path: str | None) -> Dict[str, Any]:
    """
    Loads rules.json (including sandbox presets from the web dashboard)
    and maps its schema into RuleEngine's internal configuration format.
    """
    config = copy.deepcopy(DEFAULT_RULES_CONFIG)
    if not rules_path:
        return config

    path = Path(rules_path)
    if not path.is_file():
        print(f"WARNING: Rules file not found: {rules_path}, using defaults", file=sys.stderr)
        return config

    try:
        user_cfg = json.loads(path.read_text(encoding="utf-8"))
        if not isinstance(user_cfg, dict):
            return config

        # 1. Version
        if "rules_version" in user_cfg:
            config["version"] = str(user_cfg["rules_version"])
        elif "version" in user_cfg:
            config["version"] = str(user_cfg["version"])

        # 2. Weights mapping (frontend/Go schema -> RuleEngine schema)
        user_weights = user_cfg.get("weights")
        if isinstance(user_weights, dict):
            weight_key_map = {
                "duplicated_business_rule": "DUPLICATE_BUSINESS_RULE",
                "DUPLICATE_BUSINESS_RULE": "DUPLICATE_BUSINESS_RULE",
                "deep_nesting": "HIGH_COMPLEXITY",
                "HIGH_COMPLEXITY": "HIGH_COMPLEXITY",
                "magic_numbers": "MAGIC_LITERAL",
                "MAGIC_LITERAL": "MAGIC_LITERAL",
            }
            for src_key, dst_key in weight_key_map.items():
                if src_key in user_weights:
                    config["weights"][dst_key] = int(user_weights[src_key])

        # 3. Structural thresholds. The repository rules.json spells these at the
        # top level; the dashboard sandbox nests them under `thresholds`. Read
        # both, because a document that says `max_allowed_branches` must not be
        # silently ignored just because it is not nested.
        if "max_allowed_branches" in user_cfg:
            config["max_allowed_branches"] = max(1, int(user_cfg["max_allowed_branches"]))
        if "max_allowed_depth" in user_cfg:
            config["max_allowed_depth"] = max(1, int(user_cfg["max_allowed_depth"]))
        if "min_tokens_for_duplicate" in user_cfg:
            config["min_tokens_for_duplicate"] = max(1, int(user_cfg["min_tokens_for_duplicate"]))

        # The nested spelling is the more specific of the two, so it wins.
        user_thresh = user_cfg.get("thresholds")
        if isinstance(user_thresh, dict):
            if "max_nesting_depth" in user_thresh:
                config["max_allowed_depth"] = max(1, int(user_thresh["max_nesting_depth"]))
            if "max_allowed_depth" in user_thresh:
                config["max_allowed_depth"] = max(1, int(user_thresh["max_allowed_depth"]))
            if "max_allowed_branches" in user_thresh:
                config["max_allowed_branches"] = max(1, int(user_thresh["max_allowed_branches"]))
            if "min_tokens_for_duplicate" in user_thresh:
                config["min_tokens_for_duplicate"] = max(1, int(user_thresh["min_tokens_for_duplicate"]))

            dup_cfg = user_thresh.get("duplication")
            if isinstance(dup_cfg, dict):
                if "min_copies" in dup_cfg:
                    config["min_copies"] = max(2, int(dup_cfg["min_copies"]))
                if "min_lines" in dup_cfg:
                    # Approximate 2 tokens per line for canonical AST filtering
                    config["min_tokens_for_duplicate"] = max(3, int(dup_cfg["min_lines"]) * 2)

        # 4. Safe literals (`magic_numbers.allow`: [0, 1, -1, 2, 100])
        magic_cfg = user_cfg.get("magic_numbers")
        if isinstance(magic_cfg, dict) and isinstance(magic_cfg.get("allow"), list):
            config["safe_literals"] = {str(v).lower() for v in magic_cfg["allow"]}
        elif isinstance(user_cfg.get("safe_literals"), list):
            config["safe_literals"] = {str(v).lower() for v in user_cfg["safe_literals"]}

        # 5. Risk level cutoffs (`risk_levels`: {"medium": 35, "high": 65, ...})
        risk_levels = user_cfg.get("risk_levels") or user_thresh
        if isinstance(risk_levels, dict):
            if "medium" in risk_levels:
                config["thresholds"]["medium"] = int(risk_levels["medium"])
            if "high" in risk_levels:
                config["thresholds"]["high"] = int(risk_levels["high"])

    except Exception as exc:
        print(f"WARNING: Failed to parse rules file {rules_path}: {exc}", file=sys.stderr)

    return config


def to_relative_posix(file_path: str, target_root: Path) -> str:
    """Converts a file path to a POSIX path strictly relative to target_root."""
    p = Path(file_path).resolve()
    root = target_root.resolve()
    if root.is_file():
        return p.name
    try:
        return p.relative_to(root).as_posix()
    except ValueError:
        return p.name


def adapt_report_for_go(report_dict: Dict[str, Any], target_root: Path) -> Dict[str, Any]:
    """Translates Python AnalysisReport into the JSON contract expected by the Go CLI (greenci)."""
    go_findings: List[Dict[str, Any]] = []

    for f in report_dict.get("findings", []):
        raw_evidence = f.get("evidence", [])
        mapped_locs = [
            {
                "file": to_relative_posix(ev["file"], target_root),
                "start_line": max(1, int(ev.get("start_line", 1))),
                "end_line": max(1, int(ev.get("end_line", 1))),
                "snippet": ev.get("snippet", ""),
                "symbol_name": ev.get("symbol_name", ""),
            }
            for ev in raw_evidence
        ]

        primary_loc = mapped_locs[0] if mapped_locs else {
            "file": target_root.name,
            "start_line": 1,
            "end_line": 1,
            "snippet": "",
            "symbol_name": "",
        }
        related_locs = mapped_locs[1:] if len(mapped_locs) > 1 else []

        go_findings.append(
            {
                "rule_id": f.get("rule_id", ""),
                "rule_hash": f.get("rule_hash", ""),
                "severity": SEVERITY_MAP.get(f.get("severity", "INFO"), "LOW"),
                "weight": int(f.get("score_impact", 0)),
                "rule_definitions": int(f.get("rule_definitions", 1)),
                "entry_points": f.get("entry_points", []),
                "business_rule": f.get("canonical_signature") or f.get("title", ""),
                "impact": f.get("message", ""),
                "message": f.get("title", ""),
                "location": primary_loc,
                "related_locations": related_locs,
            }
        )

    py_metrics = report_dict.get("metrics", {})
    go_metrics = {
        "duplication_count": int(py_metrics.get("duplicate_clusters", 0)),
        "max_nesting_depth": int(py_metrics.get("max_nesting_depth", 0)),
        "magic_numbers": int(py_metrics.get("magic_literals", 0)),
        "diff_bloat_ratio": 0.0,
        "empty_test_asserts": 0,
    }

    return {
        "target": target_root.as_posix(),
        "risk_score": int(report_dict.get("risk_score", 0)),
        "risk_level": report_dict.get("risk_level", "LOW"),
        "passed_gate": bool(report_dict.get("passed_gate", True)),
        "summary": report_dict.get("summary", ""),
        "metrics": go_metrics,
        "findings": go_findings,
        "metadata": report_dict.get("metadata", {}),
    }


def main() -> None:
    # Keep stdout 100% pure JSON for Go json.Unmarshal
    warnings.showwarning = lambda msg, *args, **kwargs: print(f"WARNING: {msg}", file=sys.stderr)

    parser = argparse.ArgumentParser(description="Green CI Lies Python Analyzer")
    parser.add_argument("--target", required=True, help="Path to target file or directory")
    parser.add_argument("--rules", required=False, default=None, help="Path to rules.json config")
    args = parser.parse_args()

    target = Path(args.target)
    if not target.exists():
        print(f"ERROR: Target path does not exist: {target}", file=sys.stderr)
        sys.exit(2)

    try:
        config = load_rules_config(args.rules)
        engine = RuleEngine(config=config)
        report = engine.analyze_paths(str(target))
        go_payload = adapt_report_for_go(report.to_dict(), target)
        sys.stdout.write(json.dumps(go_payload, ensure_ascii=False, indent=2) + "\n")
    except Exception as exc:
        print(f"ERROR: {exc}", file=sys.stderr)
        sys.exit(1)


if __name__ == "__main__":
    main()