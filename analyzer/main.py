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

SEVERITY_MAP = {
    "HIGH": "HIGH",
    "WARNING": "MEDIUM",
    "INFO": "LOW",
}


def load_rules_config(rules_path: str | None) -> Dict[str, Any]:
    """Loads optional JSON rules config and merges known keys into DEFAULT_RULES_CONFIG."""
    config = copy.deepcopy(DEFAULT_RULES_CONFIG)
    if not rules_path:
        return config

    path = Path(rules_path)
    if not path.is_file():
        print(f"WARNING: Rules file not found: {rules_path}, using defaults", file=sys.stderr)
        return config

    try:
        user_cfg = json.loads(path.read_text(encoding="utf-8"))
        if isinstance(user_cfg, dict):
            for key in ("version", "min_tokens_for_duplicate", "max_allowed_branches", "max_allowed_depth"):
                if key in user_cfg:
                    config[key] = user_cfg[key]
            # A set, like the default: the engine only tests membership, and
            # _compute_rules_hash sorts sets, so rules_hash stays identical.
            if isinstance(user_cfg.get("safe_literals"), list):
                config["safe_literals"] = {str(v).lower() for v in user_cfg["safe_literals"]}
            if isinstance(user_cfg.get("weights"), dict):
                config["weights"].update(user_cfg["weights"])
            if isinstance(user_cfg.get("thresholds"), dict):
                config["thresholds"].update(user_cfg["thresholds"])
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