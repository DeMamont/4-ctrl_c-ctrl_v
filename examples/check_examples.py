#!/usr/bin/env python3
"""Smoke test: run the analyzer on every examples/good/* and examples/bad/*
directory and compare the risk level with examples/expected.json.

    python3 examples/check_examples.py          # table + exit 0/1
    python3 examples/check_examples.py -v       # also list the findings

Each example is analyzed twice; differing output is reported as drift.
Exit codes: 0 all match, 1 mismatch or drift, 2 analyzer could not run.
"""
from __future__ import annotations

import argparse
import hashlib
import json
import os
import subprocess
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
EXAMPLES = ROOT / "examples"
ANALYZER = ROOT / "analyzer" / "main.py"


def analyze(target: str, rules: str) -> bytes:
    proc = subprocess.run(
        [sys.executable, str(ANALYZER), "--target", target, "--rules", rules],
        cwd=ROOT, capture_output=True, check=False,
    )
    if proc.returncode != 0:
        detail = proc.stderr.decode("utf-8", errors="replace").strip()
        raise RuntimeError(f"analyzer failed on {target} (exit {proc.returncode}): {detail}")
    return proc.stdout


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("--rules", default="rules.json")
    parser.add_argument("-v", "--verbose", action="store_true", help="print every finding")
    args = parser.parse_args()

    expected = json.loads((EXAMPLES / "expected.json").read_text(encoding="utf-8"))["examples"]
    failures = 0
    print(f"{'example':<40} {'score':>5}  {'level':<7} {'expected':<8} result")
    print("-" * 72)
    for name in sorted(expected):
        target = f"examples/{name}"
        try:
            first, second = analyze(target, args.rules), analyze(target, args.rules)
        except RuntimeError as exc:
            print(f"ERROR: {exc}", file=sys.stderr)
            return 2
        report = json.loads(first)
        level, want = report.get("risk_level", "?"), expected[name]["level"]
        drift = hashlib.sha256(first).digest() != hashlib.sha256(second).digest()
        ok = level == want and not drift
        failures += not ok
        result = "PASS" if ok else ("DRIFT" if drift else "FAIL")
        print(f"{name:<40} {report.get('risk_score', 0):>5}  {level:<7} {want:<8} {result}")
        if args.verbose or not ok:
            print(f"    why: {expected[name]['why']}")
            for f in report.get("findings", []):
                loc = f.get("location", {})
                print(f"    - {f.get('rule_id')} [{f.get('severity')}] +{f.get('weight')} "
                      f"{loc.get('file')}:{loc.get('start_line')}  {f.get('message')}")
    print("-" * 72)
    print(f"{len(expected) - failures}/{len(expected)} examples match")
    return 0 if failures == 0 else 1


if __name__ == "__main__":
    os.environ.setdefault("PYTHONDONTWRITEBYTECODE", "1")
    sys.exit(main())
