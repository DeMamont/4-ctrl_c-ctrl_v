from __future__ import annotations
import unittest
from src.parser import UIRNode, UniversalParser

def collect_nodes(root: UIRNode | None, kind: str) -> list[UIRNode]:
    """Helper to recursively extract all UIR nodes of a specific kind."""
    if root is None:
        return []
    result = [root] if root.kind == kind else []
    for child in root.children:
        result.extend(collect_nodes(child, kind))
    return result


class TestUniversalParser(unittest.TestCase):
    def setUp(self):
        self.parser = UniversalParser()

    def test_01_hackathon_reference_js_patches(self):
        """Patch A (centralized) has 1 rule definition; Patch B (duplicated) has 3 identical hashes."""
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

        uir_a = self.parser.parse_source(patch_a, "patch_a.js")
        uir_b = self.parser.parse_source(patch_b, "patch_b.js")

        funcs_a = collect_nodes(uir_a, "FUNC")
        funcs_b = collect_nodes(uir_b, "FUNC")

        self.assertEqual(len(funcs_a), 1, "Patch A should have exactly 1 function definition")
        self.assertEqual(len(funcs_b), 3, "Patch B should have 3 inline arrow functions")

        hashes_b = [fn.canonical_hash() for fn in funcs_b]
        self.assertEqual(len(set(hashes_b)), 1, f"All 3 duplicated rules in Patch B must share one hash, got {hashes_b}")
        self.assertEqual(funcs_a[0].canonical_hash(), hashes_b[0], "Patch A rule and Patch B rules must match structurally")

    def test_02_python_renamed_functions_and_vars(self):
        """Identical business logic in Python functions with different names/params produces the same hash."""
        py_code = b"""
def check_portal_order(o):
    return o.ready and not o.hold

def check_api_order(order_item):
    # Extra comment should be ignored
    return order_item.ready and not order_item.hold
"""
        uir = self.parser.parse_source(py_code, "checks.py")
        funcs = collect_nodes(uir, "FUNC")

        self.assertEqual(len(funcs), 2)
        self.assertEqual(
            funcs[0].canonical_hash(),
            funcs[1].canonical_hash(),
            f"Python functions should match:\n  1: {funcs[0].to_canonical_sexpr()}\n  2: {funcs[1].to_canonical_sexpr()}",
        )

    def test_03_golang_support(self):
        """Verifies cross-language support on Go functions."""
        go_code = b"""
package dispatch

func canPortal(o Order) bool {
    return o.Ready && !o.Hold
}

func canBatch(item Order) bool {
    return item.Ready && !item.Hold
}
"""
        uir = self.parser.parse_source(go_code, "dispatch.go")
        funcs = collect_nodes(uir, "FUNC")

        self.assertEqual(len(funcs), 2)
        self.assertEqual(funcs[0].canonical_hash(), funcs[1].canonical_hash())

    def test_04_no_false_positives_on_different_logic(self):
        """Different properties, operators, or callee names must produce distinct hashes."""
        js_code = b"""
        const r1 = o => o.ready && !o.hold;
        const r2 = o => o.ready || !o.hold;
        const r3 = o => o.paid && !o.hold;
        const act1 = u => sendEmail(u);
        const act2 = u => deleteUser(u);
        """
        uir = self.parser.parse_source(js_code, "distinct.js")
        funcs = collect_nodes(uir, "FUNC")
        hashes = [fn.canonical_hash() for fn in funcs]

        self.assertEqual(len(hashes), 5)
        self.assertEqual(len(set(hashes)), 5, f"Distinct logic produced colliding hashes: {hashes}")

    def test_05_evidence_line_numbers_and_reproducibility(self):
        """Checks exact line numbers for evidence and 10x deterministic reproducibility."""
        code = b"""// Line 1 comment
const a = 1;
const fn1 = x => x.valid && x.active;
const b = 2;
const fn2 = y => y.valid && y.active;
"""
        baseline_hashes = None
        for _ in range(10):
            uir = self.parser.parse_source(code, "lines.js")
            funcs = collect_nodes(uir, "FUNC")
            self.assertEqual(len(funcs), 2)
            self.assertEqual(funcs[0].start_line, 3)
            self.assertEqual(funcs[1].start_line, 5)
            self.assertIn("x.valid && x.active", funcs[0].raw_snippet)

            current_hashes = tuple(fn.canonical_hash() for fn in funcs)
            if baseline_hashes is None:
                baseline_hashes = current_hashes
            else:
                self.assertEqual(current_hashes, baseline_hashes)

    def test_06_edge_cases(self):
        """Empty files, comment-only files, and unsupported extensions must not crash."""
        self.assertIsNone(self.parser.parse_source(b"# some markdown", "README.md"))

        empty_uir = self.parser.parse_source(b"", "empty.py")
        self.assertEqual(collect_nodes(empty_uir, "FUNC"), [])

        comments_only = self.parser.parse_source(b"// just a comment\n/* block */", "comments.js")
        self.assertEqual(collect_nodes(comments_only, "FUNC"), [])


if __name__ == "__main__":
    unittest.main(verbosity=2)