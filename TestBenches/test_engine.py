from __future__ import annotations
import json
import tempfile
import unittest
from pathlib import Path

from analyzer.main import load_rules_config
from src.engine import DEFAULT_RULES_CONFIG, RuleEngine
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


class TestRulesConfig(unittest.TestCase):
    """load_rules_config is the schema every rules document goes through, so a
    spelling it does not read is a knob the dashboard would lie about."""

    def config_for(self, document) -> dict:
        directory = tempfile.mkdtemp()
        path = Path(directory) / "rules.json"
        path.write_text(json.dumps(document), encoding="utf-8")
        try:
            return load_rules_config(str(path))
        finally:
            path.unlink()
            Path(directory).rmdir()

    def test_flat_and_nested_spellings_agree(self):
        """The repository file is flat, the dashboard sandbox nests; both must map to one config."""
        flat = self.config_for({
            "min_tokens_for_duplicate": 7,
            "max_allowed_branches": 2,
            "max_allowed_depth": 4,
            "safe_literals": ["2"],
            "weights": {"MAGIC_LITERAL": 12},
            "thresholds": {"medium": 10, "high": 20},
        })
        nested = self.config_for({
            "thresholds": {
                "min_tokens_for_duplicate": 7,
                "max_allowed_branches": 2,
                "max_nesting_depth": 4,
                "medium": 10,
                "high": 20,
            },
            "magic_numbers": {"allow": ["2"]},
            "weights": {"magic_numbers": 12},
        })

        self.assertEqual(flat, nested)
        self.assertEqual(flat["min_tokens_for_duplicate"], 7)
        self.assertEqual(flat["max_allowed_branches"], 2)
        self.assertEqual(flat["max_allowed_depth"], 4)
        self.assertEqual(flat["weights"]["MAGIC_LITERAL"], 12)
        self.assertEqual(flat["thresholds"], {"medium": 10, "high": 20})
        self.assertEqual(flat["safe_literals"], {"2"})

    def test_nested_spelling_wins_over_flat(self):
        """A document carrying both means the more specific one, as the README states."""
        config = self.config_for({
            "max_allowed_branches": 9,
            "max_allowed_depth": 9,
            "thresholds": {"max_allowed_branches": 2, "max_nesting_depth": 1},
        })

        self.assertEqual(config["max_allowed_branches"], 2)
        self.assertEqual(config["max_allowed_depth"], 1)

    def test_structural_knobs_are_clamped(self):
        """Zero or negative values cannot reach the engine, so the schema minimum holds."""
        clamped = {
            "max_allowed_branches": (0, 1),
            "max_allowed_depth": (-5, 1),
            "min_tokens_for_duplicate": (0, 1),
        }
        for key, (raw, want) in clamped.items():
            with self.subTest(key=key):
                self.assertEqual(self.config_for({key: raw})[key], want)

        self.assertEqual(
            self.config_for({"thresholds": {"duplication": {"min_copies": 1}}})["min_copies"],
            2,
        )

    def test_every_knob_changes_rules_hash(self):
        """A report names its rules by hash; a knob that leaves the hash alone is ignored."""
        default_hash = RuleEngine()._compute_rules_hash()
        documents = [
            {"max_allowed_branches": 1},
            {"max_allowed_depth": 1},
            {"min_tokens_for_duplicate": 1},
            {"safe_literals": []},
            {"weights": {"DUPLICATE_BUSINESS_RULE": 10}},
            {"thresholds": {"medium": 10}},
            {"thresholds": {"duplication": {"min_copies": 3}}},
            {"thresholds": {"duplication": {"min_lines": 30}}},
        ]
        for document in documents:
            with self.subTest(document=document):
                hashed = RuleEngine(config=self.config_for(document))._compute_rules_hash()
                self.assertNotEqual(hashed, default_hash, f"{document} is silently ignored")

    def test_min_lines_shortcut_becomes_a_token_floor(self):
        """min_lines is a shortcut for tokens: two tokens per line, never below three."""
        self.assertEqual(
            self.config_for({"thresholds": {"duplication": {"min_lines": 1}}})["min_tokens_for_duplicate"],
            3,
        )
        self.assertEqual(
            self.config_for({"thresholds": {"duplication": {"min_lines": 30}}})["min_tokens_for_duplicate"],
            60,
        )

    def test_malformed_documents_fall_back_to_defaults(self):
        """A broken file must not crash a demo; the warning goes to stderr."""
        directory = tempfile.mkdtemp()
        path = Path(directory) / "rules.json"
        path.write_text("{not json", encoding="utf-8")
        try:
            self.assertEqual(load_rules_config(str(path)), DEFAULT_RULES_CONFIG)
        finally:
            path.unlink()
            Path(directory).rmdir()

        self.assertEqual(load_rules_config(None), DEFAULT_RULES_CONFIG)
        self.assertEqual(load_rules_config("/nonexistent/rules.json"), DEFAULT_RULES_CONFIG)


if __name__ == "__main__":
    unittest.main(verbosity=2)