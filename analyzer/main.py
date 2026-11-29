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

        # 3. Structural thresholds
        user_thresh = user_cfg.get("thresholds")
        if isinstance(user_thresh, dict):
            if "max_nesting_depth" in user_thresh:
                config["max_allowed_depth"] = int(user_thresh["max_nesting_depth"])
            if "max_allowed_depth" in user_thresh:
                config["max_allowed_depth"] = int(user_thresh["max_allowed_depth"])
            if "max_allowed_branches" in user_thresh:
                config["max_allowed_branches"] = int(user_thresh["max_allowed_branches"])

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