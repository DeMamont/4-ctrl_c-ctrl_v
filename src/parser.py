from __future__ import annotations
import hashlib
from dataclasses import dataclass, field
from pathlib import Path
from typing import Dict, List, Optional
from tree_sitter_language_pack import get_parser

# 1. File extension to tree-sitter language mapping
EXT_TO_LANG: Dict[str, str] = {
    ".js": "javascript", ".jsx": "javascript", ".mjs": "javascript",
    ".ts": "typescript", ".tsx": "tsx",
    ".py": "python",
    ".go": "go",
    ".java": "java",
    ".cs": "c_sharp",
    ".cpp": "cpp", ".cc": "cpp", ".c": "c", ".h": "cpp",
    ".rs": "rust",
    ".rb": "ruby",
    ".php": "php",
}

# 2. Mapping rules from raw tree-sitter node types to Unified IR (UIR) kinds
KIND_RULES = [
    ("FUNC", ("function", "arrow_function", "func_literal", "method_declaration", "lambda")),
    ("BRANCH", ("if_statement", "elif_clause", "else_clause", "switch", "case", "conditional_expression", "ternary")),
    ("LOOP", ("for_", "while_", "do_statement", "foreach")),
    ("CALL", ("call_expression", "call", "invocation_expression", "method_invocation")),
    ("MEMBER", ("member_expression", "attribute", "field_expression", "selector_expression")),
    ("LITERAL", ("number", "integer", "float", "string", "true", "false", "null", "none")),
]

# Syntactic noise ignored during AST normalization
NOISE_TYPES = {
    "comment", "line_comment", "block_comment",
    ";", ",", "(", ")", "{", "}", "[", "]", ":", "=>", "->", "."
}

LOGIC_OPERATORS = {"&&", "||", "and", "or", "!", "not"}


@dataclass
class UIRNode:
    kind: str
    value: str = ""
    children: List[UIRNode] = field(default_factory=list)
    start_line: int = 0
    end_line: int = 0
    raw_snippet: str = ""
    symbol_name: str = ""  # Entry point / symbol context (e.g., "portal", "check_api")

    def to_canonical_sexpr(self, var_map: dict[str, str] | None = None, is_root_func: bool = True) -> str:
        """
        Serializes the node into a canonical S-expression string,
        alpha-renaming local variables to $VAR_0, $VAR_1, etc.
        """
        if var_map is None:
            var_map = {}

        if self.kind == "VAR":
            if self.value not in var_map:
                var_map[self.value] = f"$VAR_{len(var_map)}"
            val_repr = var_map[self.value]
        else:
            val_repr = self.value

        header = f"{self.kind}:{val_repr}" if val_repr else self.kind

        if not self.children:
            return header

        child_strs = []
        for c in self.children:
            # Skip the function's own declaration name so renamed identical functions match
            if self.kind == "FUNC" and is_root_func and c.kind == "FUNC_NAME":
                continue
            child_strs.append(c.to_canonical_sexpr(var_map, is_root_func=False))

        return f"({header} {' '.join(child_strs)})"

    def canonical_hash(self) -> str:
        """Returns a deterministic SHA-256 prefix for the logical structure."""
        sexpr = self.to_canonical_sexpr()
        return hashlib.sha256(sexpr.encode("utf-8")).hexdigest()[:16]


class UniversalParser:
    def detect_language(self, filename: str | Path) -> Optional[str]:
        return EXT_TO_LANG.get(Path(filename).suffix.lower())

    def _extract_operator(self, ts_node) -> str:
        """Extracts the direct unnamed operator token (e.g., '&&', '===', '+')."""
        for raw_child in ts_node.children:
            if not raw_child.is_named:
                token = raw_child.text.decode("utf-8", errors="ignore").strip()
                if token and token not in ("(", ")"):
                    return token
        return ""

    def _extract_symbol_name(self, ts_node, filename: str) -> str:
        """Extracts entry point / function context name from AST parents or falls back to filename."""
        # 1. Direct function name: def check_portal(o): / function canDispatch(o)
        name_node = ts_node.child_by_field_name("name")
        if name_node:
            return name_node.text.decode("utf-8", errors="ignore").strip()

        # 2. Walk up immediate parents for object key or variable assignment:
        #    portal: o => ...  OR  const canDispatch = o => ...
        parent = ts_node.parent
        for _ in range(3):
            if not parent:
                break
            pt = parent.type
            if pt in ("pair", "property", "keyed_element", "variable_declarator", "assignment", "assignment_expression"):
                if parent.named_children:
                    first_child = parent.named_children[0]
                    if first_child != ts_node:
                        raw = first_child.text.decode("utf-8", errors="ignore").strip().strip("\"'")
                        if raw and raw.isidentifier():
                            return raw
            parent = parent.parent

        # 3. Fallback to file stem (e.g., "auth/portal.py" -> "portal")
        return Path(filename).stem

    def _classify_node(self, ts_node) -> str:
        """Maps a raw tree-sitter node to a language-agnostic UIR kind."""
        t = ts_node.type

        if any(k in t for k in ("binary", "boolean", "unary", "not_operator", "comparison")):
            op = self._extract_operator(ts_node)
            if op in LOGIC_OPERATORS:
                return "LOGIC_OP"
            return "COMP_OP"

        for uir_kind, keywords in KIND_RULES:
            if any(kw in t for kw in keywords):
                return uir_kind

        if t in ("identifier", "property_identifier", "field_identifier", "type_identifier"):
            parent = ts_node.parent
            if parent and parent.named_children:
                pt = parent.type
                if t in ("property_identifier", "field_identifier"):
                    return "PROP"
                if any(k in pt for k in ("member", "attribute", "selector", "field")) and parent.named_children[-1] == ts_node:
                    return "PROP"
                if any(k in pt for k in ("call", "invocation")) and parent.named_children[0] == ts_node:
                    return "FUNC_NAME"
                if any(k in pt for k in ("function", "method", "func_literal")) and parent.child_by_field_name("name") == ts_node:
                    return "FUNC_NAME"
            return "VAR"

        return "EXPR"

    def _to_uir(self, ts_node, source_lines: List[str], filename: str) -> Optional[UIRNode]:
        """Recursively converts a tree-sitter AST into a UIRNode tree."""
        if not ts_node.is_named or ts_node.type in NOISE_TYPES:
            return None

        kind = self._classify_node(ts_node)
        start_line = ts_node.start_point[0] + 1
        end_line = ts_node.end_point[0] + 1
        symbol_name = self._extract_symbol_name(ts_node, filename) if kind == "FUNC" else ""

        snippet_end = min(len(source_lines), end_line, start_line + 4)
        snippet = "\n".join(line.rstrip() for line in source_lines[start_line - 1 : snippet_end]).strip()

        if not ts_node.named_children:
            val = ts_node.text.decode("utf-8", errors="ignore").strip()
            return UIRNode(
                kind=kind,
                value=val,
                start_line=start_line,
                end_line=end_line,
                raw_snippet=snippet,
                symbol_name=symbol_name,
            )

        children = []
        for child in ts_node.named_children:
            uir_child = self._to_uir(child, source_lines, filename)
            if uir_child is not None:
                if uir_child.kind == "EXPR" and len(uir_child.children) == 1:
                    children.append(uir_child.children[0])
                else:
                    children.append(uir_child)

        op_val = self._extract_operator(ts_node) if kind in ("LOGIC_OP", "COMP_OP") else ""

        return UIRNode(
            kind=kind,
            value=op_val,
            children=children,
            start_line=start_line,
            end_line=end_line,
            raw_snippet=snippet,
            symbol_name=symbol_name,
        )

    def parse_source(self, source_bytes: bytes, filename: str) -> Optional[UIRNode]:
        """Parses raw source bytes directly in memory (used by Web API & CLI)."""
        lang = self.detect_language(filename)
        if not lang:
            return None

        source_lines = source_bytes.decode("utf-8", errors="replace").splitlines()
        parser = get_parser(lang)
        tree = parser.parse(source_bytes)

        root_uir = self._to_uir(tree.root_node, source_lines, filename)
        if root_uir:
            root_uir.kind = "FILE"
            root_uir.value = filename
        return root_uir

    def parse_file(self, file_path: str | Path) -> Optional[UIRNode]:
        """Reads a file from disk and delegates to parse_source."""
        path = Path(file_path)
        if not path.is_file():
            return None
        return self.parse_source(path.read_bytes(), str(path))