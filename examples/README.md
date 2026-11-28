# Good / bad examples (smoke test)

Small samples for checking that the analyzer works. Each folder is one
`--target`; [`expected.json`](expected.json) lists the risk level it should get.

| Example | Expected | What it checks |
| --- | --- | --- |
| `bad/01-dispatch-copied-ts` | HIGH | slide Patch B: `o.ready && !o.hold` copied into portal, api, batch |
| `bad/02-discount-copied-py` | HIGH | Python: discount rule copied 3x, magic `100` and `0.9` |
| `bad/03-nested-pyramid-js` | HIGH | 9 decision points, depth 7 in one function |
| `bad/04-magic-numbers-js` | MEDIUM | hardcoded numbers only, no duplication |
| `bad/05-label-added-in-one-place-js` | MEDIUM | "tomorrow" label check added to portal only; api + batch still share the old rule |
| `good/01-dispatch-single-rule-ts` | LOW | slide Patch A: one `canDispatch` |
| `good/02-discount-one-module-py` | LOW | Python: named constants, one discount function |
| `good/03-guard-clauses-js` | LOW | same job as bad/03, small functions |
| `good/04-rate-table-js` | LOW | same prices as bad/04, in one table |
| `good/05-label-added-once-js` | LOW | label check added once, every entry point uses it |

```bash
python3 examples/check_examples.py -v                       # all, with findings
docker run --rm --network none greenci examples -v          # same, in the image
docker run --rm --network none greenci --target examples/bad/01-dispatch-copied-ts
```

To try your own sample, make a folder under `good/` or `bad/`, put the files in
it and add a line to `expected.json`.
