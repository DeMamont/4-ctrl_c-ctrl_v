# Benchmarks: green CI, different architecture

Each case is a pair of patches that solve the same task. **Both pass the same
unit tests**, so CI is green for both. Patch A keeps the business rule in one
place; patch B is the kind of patch an AI assistant typically produces: copied
conditions, hardcoded numbers, nested branches. The analyzer has to tell them
apart.

```
benchmarks/
  manifest.json            expected risk level per patch (the benchmark gate)
  run_benchmarks.py        gate: analyzer 5x per patch, SHA-256 + expectations
  package.json             "type": "module" for the tests; no dependencies
  <case>/
    patch_a/src/*.js       clean variant   -> analyzed
    patch_b/src/*.js       risky variant   -> analyzed
    tests/*.test.js        one suite, run against patch_a AND patch_b
```

Tests sit next to the patches, not inside them, so the analyzer scans only the
production code and both variants are held to the same tests.

## Cases

| Case | What patch B does wrong | A | B |
| --- | --- | --- | --- |
| `01-order-dispatch` | `ready && !hold` copied into portal, api and batch (the reference `canDispatch` example) | LOW | HIGH |
| `02-shipping-label` | 30 kg limit + PO-box rule repeated in labels, quotes and pickups; price and carrier hardcoded | LOW | HIGH |
| `03-checkout-discount` | threshold `100` and factor `0.9` hardcoded in cart and invoice; discount rule exists twice | LOW | HIGH |
| `04-document-access` | role check with `"admin"` / `"editor"` literals duplicated in edit, delete and publish | LOW | HIGH |
| `05-signup-validation` | five-level `if/else` pyramid with inline messages and a magic password length | LOW | HIGH |
| `06-premium-entitlement` | entitlement rule copied twice: MEDIUM today, HIGH after the next copy | LOW | MEDIUM |

Case 06 is MEDIUM on purpose: it shows that the score grows with the
number of copies rather than flipping straight to HIGH.

## Running

```bash
make bench-test        # green CI: node --test, both variants (Node >= 20, no npm install)
make bench             # gate: expected levels + 5 identical SHA-256 per patch
make bench-compare     # greenci --compare table for every pair
make docker-bench      # the gate inside the image, --network none
```

Without `make`:

```bash
cd benchmarks && node --test && cd ..
python3 benchmarks/run_benchmarks.py                 # all cases, 5 runs per patch
python3 benchmarks/run_benchmarks.py --case 02-shipping-label --runs 2
python3 benchmarks/run_benchmarks.py --rules my-rules.json --json bench.json
```

`run_benchmarks.py` exits `0` when every case matches, `1` on a wrong risk level,
hash drift or `B <= A`, and `2` when the analyzer cannot run. Its table holds no
timings or paths, so its output is reproducible too.

## Adding a case

1. `mkdir -p benchmarks/07-name/{patch_a/src,patch_b/src,tests}`.
2. Write both variants with the same exported API.
3. Write `tests/name.test.js` that loops over `["patch_a", "patch_b"]` (copy any
   existing suite). It must pass for both variants.
4. Add the case to `manifest.json` with the expected levels.
5. `make bench-test bench`.

When writing a clean patch A, keep in mind what the analyzer counts:

- every literal inside an `if` / ternary / comparison / arithmetic expression,
  including the `if` body, is a `MAGIC_LITERAL`. Put values in named constants
  and build return values outside the branch;
- two functions with the same structure (names of local variables do not
  matter) are a duplicate, even thin wrappers;
- more than 4 decision points (`if`, `else`, loops, `&&`, `||`, `!`) or a depth
  above 3 in one function is `HIGH_COMPLEXITY`.

The web dashboard (`make web`) lists every `benchmarks/<case>/patch_*`
directory as its own target.
