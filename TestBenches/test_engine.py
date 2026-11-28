from __future__ import annotations
import json
import unittest

from src.engine import RuleEngine
from src.models import RiskLevel


class TestRuleEngine(unittest.TestCase):
    def setUp(self):
        self.engine = RuleEngine()

    def test_01_patch_a_vs_patch_b_contract(self):
        """Patch A passes with LOW risk; Patch B groups 3 duplicates with entry_points and rule_hash."""
        patch_a = b"""
const canDispatch = o => o.ready && !o.hold;
const checks = {
    portal: canDispatch,
    api:    canDispatch,
    batch:  canDispatch,
};
"""
        patch_b = b"""
const checks = {
    portal: o => o.ready && !o.hold,
    api:    order => order.ready && !order.hold,
    batch:  x => x.ready && !x.hold,
};
"""
        report_a = self.engine.analyze_sources([("patch_a.js", patch_a)], target_name="Patch A")
        report_b = self.engine.analyze_sources([("patch_b.js", patch_b)], target_name="Patch B")

        # Patch A assertions
        self.assertEqual(report_a.risk_level, RiskLevel.LOW)
        self.assertTrue(report_a.passed_gate)
        self.assertEqual(report_a.metrics["duplicate_clusters"], 0)

        # Patch B assertions
        self.assertGreater(report_b.risk_score, report_a.risk_score)
        self.assertEqual(report_b.metrics["duplicate_clusters"], 1)
        self.assertEqual(len(report_b.findings), 1)

        dup = report_b.findings[0]
        self.assertEqual(dup.rule_id, "DUPLICATE_BUSINESS_RULE")
        self.assertEqual(dup.rule_definitions, 3)
        self.assertEqual(dup.entry_points, ["api", "batch", "portal"])
        self.assertTrue(len(dup.rule_hash) > 0, "rule_hash must be populated")
        self.assertEqual(len(dup.evidence), 3)
        self.assertTrue(all(ev.start_line >= 1 for ev in dup.evidence), "Lines must be 1-based")

    def test_02_cross_file_duplication_python(self):
        """Detects identical business logic duplicated across separate Python files."""
        file_1 = b"""
def validate_portal_user(u):
    return u.is_active and not u.is_banned
"""
        file_2 = b"""
def check_api_member(member):
    return member.is_active and not member.is_banned
"""
        report = self.engine.analyze_sources(
            [("auth/portal.py", file_1), ("auth/api.py", file_2)],
            target_name="cross_file_patch",
        )

        self.assertEqual(report.metrics["duplicate_clusters"], 1)
        dup = report.findings[0]
        self.assertEqual(dup.rule_definitions, 2)
        self.assertEqual(dup.entry_points, ["check_api_member", "validate_portal_user"])
        self.assertEqual({ev.file for ev in dup.evidence}, {"auth/portal.py", "auth/api.py"})

    def test_03_complexity_and_magic_literals_fail_gate(self):
        """Deeply nested logic with hardcoded literals triggers HIGH risk and fails quality gate."""
        spaghetti_js = b"""
function processOrder(o) {
    if (o.status === 403) {
        if (o.retries > 5) {
            if (o.region === "EU") {
                if (o.tier === 2) {
                    if (o.attempts > 10) {
                        return false;
                    }
                }
            }
        }
    }
    return true;
}
"""
        report = self.engine.analyze_sources([("spaghetti.js", spaghetti_js)])
        rule_ids = {f.rule_id for f in report.findings}

        self.assertIn("HIGH_COMPLEXITY", rule_ids)
        self.assertIn("MAGIC_LITERAL", rule_ids)
        self.assertGreaterEqual(report.metrics["magic_literals"], 4)
        self.assertEqual(report.risk_level, RiskLevel.HIGH)
        self.assertFalse(report.passed_gate)

    def test_04_reproducibility_and_go_json_safety(self):
        """Reversed input order yields byte-for-byte identical JSON with POSIX paths and no nulls."""
        sources_1 = [
            (r"services\b.js", b"const f2 = x => x.ready && !x.hold;"),
            (r"services\a.js", b"const f1 = o => o.ready && !o.hold;"),
        ]
        sources_2 = list(reversed(sources_1))

        json_1 = self.engine.analyze_sources(sources_1, target_name="repro").to_json()
        json_2 = self.engine.analyze_sources(sources_2, target_name="repro").to_json()

        self.assertEqual(json_1, json_2, "Output JSON must be byte-for-byte identical regardless of file order")

        parsed = json.loads(json_1)
        self.assertEqual(len(parsed["findings"]), 1)
        finding = parsed["findings"][0]

        # Verify Go-friendly non-null fields and POSIX path normalization
        self.assertIsInstance(finding["rule_hash"], str)
        self.assertIsInstance(finding["entry_points"], list)
        self.assertIsInstance(finding["evidence"], list)
        for ev in finding["evidence"]:
            self.assertNotIn("\\", ev["file"], "Paths must use forward slashes (POSIX)")
            self.assertIsInstance(ev["symbol_name"], str)

    def test_05_empty_and_unsupported_inputs(self):
        """Unsupported files and empty inputs return a clean LOW risk report without crashing."""
        report = self.engine.analyze_sources(
            [("README.md", b"# Docs"), ("empty.py", b"")],
            target_name="empty_test",
        )

        self.assertEqual(report.risk_score, 0)
        self.assertEqual(report.risk_level, RiskLevel.LOW)
        self.assertTrue(report.passed_gate)
        self.assertEqual(report.findings, [])


if __name__ == "__main__":
    unittest.main(verbosity=2)