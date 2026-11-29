#!/usr/bin/env python3
"""Benchmark gate for the analyzer.

For every case in benchmarks/manifest.json:

  1. runs `analyzer/main.py` on patch_a and patch_b, --runs times each, with a
     fresh process per run (exactly how `greenci --verify-runs` drives it);
  2. fails if any run produced different bytes (SHA-256 drift);
  3. fails if the risk level differs from the expected one, or if patch B does
     not score strictly higher than patch A.

The printed table contains no timings, absolute paths or timestamps, so its
own output is reproducible too. Exit codes: 0 all good, 1 expectation or
determinism failure, 2 operational error (analyzer could not run).

    python3 benchmarks/run_benchmarks.py              # all cases, 5 runs each
    python3 benchmarks/run_benchmarks.py --runs 2 --case 02-shipping-label
    python3 benchmarks/run_benchmarks.py --json bench.json
"""
from __future__ import annotations

import argparse
import hashlib
import json
import os
import subprocess
import sys
from pathlib import Path
from typing import Any, Dict, List

ROOT = Path(__file__).resolve().parent.parent
BENCH_DIR = ROOT / "benchmarks"
ANALYZER = ROOT / "analyzer" / "main.py"
LEVELS = {"LOW": 0, "MEDIUM": 1, "HIGH": 2, "CRITICAL": 3}
VARIANTS = ("patch_a", "patch_b")


class AnalyzerError(RuntimeError):
    pass


def run_analyzer(target: str, rules: str) -> bytes:
    cmd = [sys.executable, str(ANALYZER), "--target", target, "--rules", rules]
    proc = subprocess.run(cmd, cwd=ROOT, capture_output=True, check=False)
    if proc.returncode != 0:
        detail = proc.stderr.decode("utf-8", errors="replace").strip()
        raise AnalyzerError(f"analyzer failed on {target} (exit {proc.returncode}): {detail}")
    return proc.stdout


def scan(target: str, rules: str, runs: int) -> Dict[str, Any]:
    outputs = [run_analyzer(target, rules) for _ in range(runs)]
    hashes = [hashlib.sha256(out).hexdigest() for out in outputs]
    try:
        report = json.loads(outputs[0])
    except json.JSONDecodeError as exc:
        raise AnalyzerError(f"analyzer stdout for {target} is not JSON: {exc}") from exc
    return {
        "target": target,
        "risk_score": int(report.get("risk_score", 0)),
        "risk_level": str(report.get("risk_level", "")),
        "findings": sorted(f.get("rule_id", "") for f in report.get("findings", [])),
        "sha256": hashes[0],
        "deterministic": len(set(hashes)) == 1,
    }


def check_case(case: Dict[str, Any], rules: str, runs: int) -> Dict[str, Any]:
    case_id = case["id"]
    expect = case["expect"]
    results = {v: scan(f"benchmarks/{case_id}/{v}", rules, runs) for v in VARIANTS}
    a, b = results["patch_a"], results["patch_b"]

    problems: List[str] = []
    for variant in VARIANTS:
        got = results[variant]
        if not got["deterministic"]:
            problems.append(f"{variant}: output drifted across {runs} runs")
        if got["risk_level"] != expect[variant]:
            problems.append(f"{variant}: risk_level {got['risk_level']}, expected {expect[variant]}")
    if b["risk_score"] <= a["risk_score"]:
        problems.append(f"patch_b ({b['risk_score']}) does not score above patch_a ({a['risk_score']})")

    return {"id": case_id, "patch_a": a, "patch_b": b, "problems": problems, "ok": not problems}


def print_table(rows: List[Dict[str, Any]], runs: int) -> None:
    header = f"{'case':<26} {'patch A':<14} {'patch B':<14} {'delta':>6}  {'sha256 A':<12} {'sha256 B':<12} result"
    print(header)
    print("-" * len(header))
    for row in rows:
        a, b = row["patch_a"], row["patch_b"]
        cell_a = f"{a['risk_score']:>3} {a['risk_level']}"
        cell_b = f"{b['risk_score']:>3} {b['risk_level']}"
        delta = f"{b['risk_score'] - a['risk_score']:+d}"
        result = "PASS" if row["ok"] else "FAIL"
        print(f"{row['id']:<26} {cell_a:<14} {cell_b:<14} {delta:>6}  {a['sha256'][:12]:<12} {b['sha256'][:12]:<12} {result}")
        for problem in row["problems"]:
            print(f"    - {problem}")
    passed = sum(1 for r in rows if r["ok"])
    print("-" * len(header))
    print(f"{passed}/{len(rows)} cases passed, {runs} runs per patch")


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("--rules", default="rules.json", help="rules config, relative to the repo root (default: rules.json)")
    parser.add_argument("--runs", type=int, default=5, help="analyzer runs per patch for the SHA-256 check (default: 5)")
    parser.add_argument("--case", action="append", default=[], help="only run this case id (repeatable)")
    parser.add_argument("--json", dest="json_out", help="also write the results as JSON to this path")
    args = parser.parse_args()

    if args.runs < 1:
        parser.error("--runs must be >= 1")
    if not ANALYZER.is_file():
        print(f"ERROR: analyzer not found at {ANALYZER.relative_to(ROOT)}", file=sys.stderr)
        return 2

    manifest = json.loads((BENCH_DIR / "manifest.json").read_text(encoding="utf-8"))
    cases = manifest["cases"]
    if args.case:
        unknown = sorted(set(args.case) - {c["id"] for c in cases})
        if unknown:
            print(f"ERROR: unknown case(s): {', '.join(unknown)}", file=sys.stderr)
            return 2
        cases = [c for c in cases if c["id"] in args.case]

    try:
        rows = [check_case(case, args.rules, args.runs) for case in cases]
    except AnalyzerError as exc:
        print(f"ERROR: {exc}", file=sys.stderr)
        return 2

    print_table(rows, args.runs)

    if args.json_out:
        out = Path(args.json_out)
        payload = {"runs": args.runs, "rules": args.rules, "cases": rows}
        out.write_text(json.dumps(payload, indent=2, sort_keys=True) + "\n", encoding="utf-8")

    return 0 if all(r["ok"] for r in rows) else 1


if __name__ == "__main__":
    # Children inherit this, so no analyzer run leaves __pycache__ in the tree.
    os.environ.setdefault("PYTHONDONTWRITEBYTECODE", "1")
    sys.exit(main())
