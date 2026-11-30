# 4-ctrl_c-ctrl_v

Hackathon repository for challenge 4, team ctrl_c&amp;&amp;ctrl_v.

`DupeSeek` turns a raw analyzer report into a deterministic, evidence-backed
architectural risk report — terminal, JSON, and SARIF.

## Quick start

The repository root ships a `Makefile` with portable "aliases", so the same
commands work for everyone without shell configuration:

```bash
make build          # compile -> ./bin/greenci
make test           # go test ./...
make demo           # terminal report on the bundled Portal/API/Batch fixture
make sarif          # write ./report.sarif for the VS Code SARIF Viewer
make verify         # replay 5x and prove identical SHA-256 (100% reproducible)
make docker-demo    # the same demo inside the container
make web            # build the React UI, then local dashboard -> http://localhost:8080
make web-dev        # Vite dev server with hot reload -> http://localhost:5173
make engine-deps    # install the analyzer into .venv (done by `make web` for you)
make bench-test     # green CI: benchmark patches A and B pass the same tests
make bench          # benchmark gate: expected risk levels + 5x identical SHA-256
make docker-bench   # the same gate inside the image, no network
```

### One-command judge demo (Docker only)

The image carries the CLI, the Python analyzer with its grammars, `rules.json`
and the benchmark pairs, so nothing has to be installed or mounted:

```bash
docker build -t greenci .
docker run --rm --network none greenci bench        # 6 pairs, A vs B, 5 runs each
docker run --rm --network none greenci \
  --target benchmarks/02-shipping-label/patch_a \
  --compare benchmarks/02-shipping-label/patch_b    # the A-vs-B verdict table
docker run --rm --network none greenci \
  --target benchmarks/02-shipping-label/patch_b --verify-runs 5   # evidence + reproducibility
```

## Benchmarks

[`benchmarks/`](benchmarks/README.md) holds six Patch A / Patch B pairs (order
dispatch, shipping labels, checkout discount, document access, signup
validation, premium entitlement). In every pair **both variants pass the same
`node:test` suite**, so CI is green for both, and only the architecture differs.
[`benchmarks/manifest.json`](benchmarks/manifest.json) states the risk level the
analyzer must report for each patch, and
[`benchmarks/run_benchmarks.py`](benchmarks/run_benchmarks.py) enforces it:

```
case                       patch A        patch B         delta  sha256 A     sha256 B     result
01-order-dispatch            0 LOW         74 HIGH          +74  …            …            PASS
```

It runs the analyzer 5 times per patch in fresh processes and fails on any
SHA-256 drift, on an unexpected level, or when B does not score above A.

## Rules config (`rules.json`)

Every threshold and weight the analyzer uses is read from `rules.json` (pass
another file with `--rules`). Its SHA-256 prefix is echoed as
`engine.rules_hash` in every report, so a report always names the rules that
produced it.

| Key | Default | Effect |
| --- | --- | --- |
| `version` | `1.0.0` | Echoed as `rules_version` in the report |
| `min_tokens_for_duplicate` | `5` | Expressions with fewer canonical AST tokens are ignored by duplicate detection (skips trivial `x => x.id`) |
| `max_allowed_branches` | `4` | Decision points per function (`if`, `else`, loops, `&&`, `\|\|`, `!`) before `HIGH_COMPLEXITY` |
| `max_allowed_depth` | `3` | Maximum `if`/loop nesting depth per function |
| `safe_literals` | `0`, `1`, `-1`, `true`, `false`, `null`, `none`, `""`, `''` | Literals never reported as `MAGIC_LITERAL` (case-insensitive) |
| `weights.DUPLICATE_BUSINESS_RULE` | `30` | Score for a rule defined *n* times: `round(w · (n−1)^1.3)` → 2 copies 30, 3 copies 74, 4 copies 125 |
| `weights.HIGH_COMPLEXITY` | `15` | Per decision point above `max_allowed_branches` (at least once) |
| `weights.MAGIC_LITERAL` | `8` | Per hardcoded literal inside a condition, comparison or arithmetic |
| `thresholds.medium` / `thresholds.high` | `25` / `50` | `risk_score = min(100, Σ weights)`; `≥ medium` → MEDIUM, `≥ high` → HIGH |
| `thresholds.duplication.min_copies` | `2` | Definitions needed to form a duplicate cluster (the loader clamps it to at least `2`) |
| `thresholds.duplication.min_lines` | *(unset)* | Shortcut: sets `min_tokens_for_duplicate` to `max(3, 2 × min_lines)` and overrides the token floor |

Both spellings of the structural knobs are accepted, because the repository file
is flat while the dashboard sandbox nests them under `thresholds`. When a
document carries both, the nested one wins:

| Canonical | Also accepted (wins over canonical) |
| --- | --- |
| `min_tokens_for_duplicate` | `thresholds.min_tokens_for_duplicate`, `thresholds.duplication.min_lines` |
| `max_allowed_branches` | `thresholds.max_allowed_branches` |
| `max_allowed_depth` | `thresholds.max_nesting_depth`, `thresholds.max_allowed_depth` |
| `safe_literals` | `magic_numbers.allow` |
| `weights.DUPLICATE_BUSINESS_RULE` | `weights.duplicated_business_rule` |
| `weights.HIGH_COMPLEXITY` | `weights.deep_nesting` |
| `weights.MAGIC_LITERAL` | `weights.magic_numbers` |
| `thresholds.medium` / `thresholds.high` | `risk_levels.medium` / `risk_levels.high` |

Unknown keys are ignored; a missing file falls back to these defaults with a
warning on stderr. `GET /api/rules` serves the same table as `schema` alongside
the effective document, which is what the dashboard's rules editor (tab 04) is
built from — every change there re-runs the analyzer and shows the new
`rules_hash`. The same can be done headlessly with
`python3 benchmarks/run_benchmarks.py --rules my-rules.json`.

## Continuous integration

[`.github/workflows/ci.yml`](.github/workflows/ci.yml) runs on every push and PR:
Go tests, the benchmark `node:test` suites (green CI for both variants), the
analyzer unit tests plus the benchmark gate, and an air-gapped
`docker run --network none` of the image (demo, gate, and an A-vs-B compare).

Without `make` (module lives in `greenci/`):

```bash
cd greenci
go test ./...                       # unit + fixture tests

# Demo on the Patch A/B benchmark data (no engine needed)
go run . --from-raw testdata/raw_report_b.json --target testdata/patch_b

# JSON + SARIF for the VS Code SARIF Viewer
go run . --from-raw testdata/raw_report_b.json --target testdata/patch_b \
  --sarif report.sarif --out report.json

# Reproducibility proof: rebuild N times, fail (exit 3) on any hash drift
go run . --from-raw testdata/raw_report_b.json --target testdata/patch_b --verify-runs 5
```

With the analyzer engine wired in, `--from-raw` is simply dropped
(`make demo-a`, `make demo-b` do exactly this and tell you when
`analyzer/main.py` is missing):

```bash
go run . --target ./benchmarks/patch_b --engine "python3 analyzer/main.py" --rules rules.json
```

## Docker

The image bundles the CLI and the fixtures, so the demo runs with no engine and
no bind mounts — safe for judge scripts:

```bash
make docker-build          # one-time build (~12s cold, ~3s cached)
make docker-demo           # everything defaults to the bundled demo -> exit 0
make docker-verify         # 5 runs inside the container, identical SHA-256
make docker-web            # the dashboard from the image -> http://localhost:8080
make docker-info           # what the next build will bake in
```

The binary is a static `CGO_ENABLED=0` build; the runtime stage is
`python:3.12-slim` (~180 MB, mostly Python).

### The engine stack is Python + `tree-sitter-language-pack`

That combination is fully supported, and the Dockerfile is already built around
it. Three facts, all measured on this machine rather than assumed:

| | `python:3.12-slim` (used) | `alpine:3.20` |
| --- | --- | --- |
| Wheel for `tree-sitter-language-pack` | `cp311-abi3-manylinux_2_34` ✔ | none — source build |
| Install time | **4 s** | **163 s** (needs `gcc`, `musl-dev`, `python3-dev`) |
| Grammar load at runtime | 49–211 ms | works, but you pay the build |

The only published wheels are **manylinux/glibc**. On musl, pip falls back to
compiling every grammar. Debian slim also gives you `pip` out of the box, while
`apk`'s `py3-pip` is PEP 668-managed and needs `--break-system-packages`.

### Grammars are baked in — the container runs fully offline

`tree-sitter-language-pack` is a Rust loader that **downloads grammar bundles on
first use** into `XDG_CACHE_HOME`. Left alone that means the first container run
needs network access, and under a non-root user it dies with
`Permission denied ... /.cache`. Both are handled at build time:

```dockerfile
RUN PYTHONPATH=/opt/engine/lib/python3.12/site-packages python3 - <<'PY'
from tree_sitter_language_pack import prefetch
prefetch(["typescript", "tsx", "javascript"])
PY
```

and the cache tree is then made read-only `0755/0644`. That read-only shape is
required, not cosmetic: the library **refuses** a cache that is group- or
other-writable (`Refusing to use cache directory ... (mode 777)`) and never needs
to write when the grammars are already present.

Verified end-to-end with `--network none` and `--user $(id -u):$(id -g)` (the
way `make docker-engine` runs), using a real tree-sitter analyzer:

```
run 1/5  sha256=8fcb00f7…
run 5/5  sha256=8fcb00f7…
determinism: OK — 5 runs produced identical output
```

So the full chain — tree-sitter parse + rules + our builder + renderer — is
reproducible inside the image with no network.

### Engine dependencies are auto-detected

A requirements file at the repo root, or in `analyzer/`, is picked up and
installed into an isolated `/opt/engine` prefix with no Dockerfile edit. Both
spellings are accepted (`requirements.txt` **and** `requirments.txt`) because the
analyzer branch currently ships the misspelled one — a rename must never
silently disable the install. The prefix is made importable through a `.pth`
file rather than `PYTHONPATH`, so a mounted analyzer cannot accidentally shadow
it.

```bash
printf 'tree-sitter-language-pack==1.28.0\n' > requirements.txt
make docker-build && make docker-info
```

Until the manifest exists the stage is a no-op and the image only does the
engine-free demo, so `make docker-build` works on the current checkout. Two
things still need a human decision:

- **Node instead of Python** (Babel / TS Compiler API) changes the base image to
  `node:22-slim` + `npm ci`. Not auto-detectable.
- **Extra grammars** beyond TS/TSX/JS: add them to the `prefetch([...])` list, or
  the first use of that language will try to download at runtime.

### Why there is an entrypoint wrapper

`tree-sitter-language-pack` takes a download lock **inside** `XDG_CACHE_HOME`
even when every requested grammar is already baked into the image. The build-time
cache is root-owned and read-only, so a non-root run — in particular
`--user $(id -u):$(id -g)` — fails with
`Download cache lock error: ... Permission denied`.

A uid cannot be known at build time, so `/usr/local/bin/greenci-entrypoint`
copies the baked cache into `$TMPDIR/greenci-cache-$(id -u)` on first run and
points `XDG_CACHE_HOME` there. The copy is made as the runtime user, so the lock
file is writable and nothing in the image has to be world-writable. If the cache
is already present for that uid the copy is skipped, keeping repeated runs fast.

This is transparent: `docker run --rm greenci` still runs the engine-free demo,
and commands that never touch the analyzer pay only one `test -d`.

### Running the real engine in the container

`/workspace` is the working directory, so the defaults
(`--engine "python3 analyzer/main.py"`, `--rules rules.json`) resolve against the
mounted checkout with no path rewriting:

```bash
make docker-engine
# == docker run --rm --user "$(id -u):$(id -g)" \
#      -v "$PWD:/workspace$(DOCKER_VOL_OPTS)" greenci \
#      --target benchmarks/patch_b --rules rules.json --engine "python3 analyzer/main.py"
```

`DOCKER_VOL_OPTS` is auto-detected: `:z` on SELinux hosts (`getenforce` says
*Enforcing*), empty elsewhere so the working tree's labels are left alone.
Override it per run — `make docker-engine DOCKER_VOL_OPTS=` — if needed.

Any arguments you pass **replace** the bundled defaults (`ENTRYPOINT` + `CMD`
semantics), so a bare `docker run --rm greenci` gives the demo while
`docker run --rm greenci --format json` would instead try the engine. Spell out
the demo inputs when you want the engine-free fixture with other flags:

```bash
docker run --rm greenci --from-raw /app/testdata/raw_report_b.json \
  --target /app/testdata/patch_b --format json --out /tmp/report.json
```

Two more details worth knowing:

- Paths inside the engine report stay relative to `--target`, exactly as on the
  host, so the same fixtures work in both places.
- The image runs as a non-root user (`uid=10001`). Add
  `--user "$(id -u):$(id -g)"` (as `make docker-engine` does) when you want the
  `--out`/`--sarif` artifacts in a bind mount owned by you.

## Web dashboard

`make web` serves a local dashboard on <http://localhost:8080>. It is a second
binary (`greenci/cmd/greenci-web`) fronting the same pipeline: the UI never
computes risk, never sorts findings and never renders Markdown or SARIF itself,
so what a judge sees on screen is byte-for-byte what the CLI prints.

```bash
make web                          # build the UI bundle, then serve it on :8080
make web WEB_ADDR=127.0.0.1:9000  # somewhere else
make web-dev                      # hot reload on :5173, proxying /api to :8080
make docker-web                   # same thing from the image
```

The frontend is a React 19 single-page app built by Vite into `web/dist`, which
the Go server serves as static files. There is no CDN, no telemetry and no
outbound request at runtime — open devtools and the network tab shows only
requests to the server you just started. `make web` runs the build for you; the
toolchain requirements are Node 20+ (build time only — the runtime image ships
the pre-built bundle, so the container needs no Node) and Python 3 for the
analyzer.

`make web` also installs the analyzer into `.venv` on its first run, because
attaching your own file is the one dashboard action that genuinely needs it.
That is a one-off: `.venv/.engine-deps` records the install and every later run
skips it. On a host without Python the dashboard still starts in fixture mode —
it replays the captured reports and says so in the top-right pill — but it
cannot analyze an attached file, and clicking `+ file` explains exactly that.
If that happens on a machine that does have Python, `make engine-deps` finishes
the install and prints the engine path it wired up.

### Frontend layout

```
web/
  package.json               react 19 + vite (dev/build/preview scripts)
  vite.config.js             /api proxy for `make web-dev`, dist/ output
  index.html                 the Vite shell (#root, favicon, noscript fallback)
  public/favicon.svg         copied verbatim into dist/
  src/
    main.jsx                 createRoot + StrictMode + SessionProvider + Dashboard
    api/client.js            the only place that speaks HTTP (11 endpoints)
    lib/resources.js         signature-keyed request cache (aborts stale replies)
    lib/pipeline.js          one hook per server call, all sharing the session
    lib/rules.js             rules-document validation for the sandbox + file picker
    lib/uploads.js           attaching a real source file as the analyzed patch
    lib/format.js            path/hash/count formatting, risk + delta tones, copy
    state/session.jsx        reducer: tabs, targets, fail-on, context, runs, rules
    styles/app.css           the whole visual system (one file, unchanged design)
    components/ui.jsx        presentational primitives (badges, kv, snippets, …)
    components/controls.jsx  patch/fail-on/context/runs selects + rules/file pickers
    components/Dashboard.jsx shell: boot, header, tabs, theme, status bar, panel
    views/OverviewView.jsx   tab 01 — one patch: score, gate verdict, metrics
    views/EvidenceView.jsx   tab 02 — gate, findings, snippets, simulator
    views/DeterminismView.jsx tab 03 — fingerprints, timings, per-run table
    views/ExportsView.jsx    tab 04 — Markdown/SARIF/JSON + rules sandbox
    views/RulesSandbox.jsx   rules editor: apply/reset/revert, load from file
```

Responses never live in component state: `lib/resources.js` keys every request
by resource + signature, keeps a single in-flight call per key, aborts the
previous one when the signature changes, and withholds the payload unless it
still matches the current signature. A slow reply for an old target therefore
cannot overwrite the screen.

### Attaching a real patch file

The patch select has one file picker next to it (`+ file`). Attaching is not a
preview: the file is uploaded, stored, and becomes the analyzed target, and the
entire pipeline runs against it.

- `POST /api/targets/upload` (multipart) writes the part into
  `.greenci/uploads/<seq>-<slug>/<filename>` inside the workspace. Storing it
  *inside* `--workspace` is what keeps `resolveTarget`'s containment guarantee
  intact: the snippet reader still refuses to read outside the checkout.
- The response is a normal `Target` (`kind: "upload"`), and the dashboard selects
  it as the analyzed patch. Because report caching is keyed by the target path
  and every attach gets a **new** directory, re-attaching the same file produces
  a new path — which invalidates evidence, determinism, exports *and* the
  simulator at once. There is no partial refresh to get wrong.
- One file per attach: the dashboard analyzes a single patch, so a request with a
  second part is refused (400) rather than silently widening what the report is
  about.
- A single-file patch is displayed by its own name: the report's `target_path`
  and every evidence path say `api.ts`, not the storage directory, while the API
  still addresses the directory (the snippet reader needs a base directory).
- `.greenci/` is git-ignored, wiped on startup and removed on shutdown, because
  the registry is in memory. Files are capped at 8 MiB per attach, and only the
  analyzer's own language table is accepted
  (`.js .jsx .mjs .ts .tsx .py .go .java .cs .cpp .cc .c .h .rs .rb .php`) —
  anything else would parse to zero findings and look like a clean patch.
- Cross-origin posts are refused, since this is the one endpoint that writes.

Uploads need the live analyzer: a captured fixture only exists for a bundled
patch, so attaching in fixture mode answers 422 and the UI explains why. The
top-right pill is the tell — `live analyzer` can accept a file, `captured
fixtures` cannot. If it says `captured fixtures` on a machine that has Python,
the analyzer deps are missing: run `make engine-deps` and restart the server
(`make web` now does this for you on first run). The pill's tooltip carries the
server's own engine error, e.g. a `ModuleNotFoundError`.

### Rules as a file, not a static list

The top-bar rules control used to be a fixed indicator. It is now a file picker:

- Default is still the repository `rules.json` — a click opens a file dialog, and
  picking a document validates it client-side (trim → `JSON.parse` → plain
  object) and applies it to the session as `custom_rules`, exactly like the
  sandbox. The pill switches to `custom rules: <file>` and grows a `⟲` button
  that restores `rules.json`.
- The sandbox has a matching **Load from file…** button that fills the editor
  without applying, so an edited document can still be tweaked before it ships.
- A rules document is still read locally with `file.text()` and sent as
  `custom_rules`; it is never written to disk. Patch files are different — see
  *Attaching a real patch file* above, which is a real upload.

### Four tabs, one patch

Every tab looks at the single patch selected in the top bar — the bundled ones or
a file you attached.

| Tab | Question it answers |
| --- | --- |
| **01 Overview** | How bad is this patch? The risk score, the gate decision for the current `--fail-on`, the five metrics, and how many sites must change to alter one business rule. |
| **02 Evidence** | Where does the risk come from? Offending lines with the violating line highlighted, the shared normalised AST, the entry points that must change together, and a simulator: pick the one site a developer edits and watch the other two go silently stale. |
| **03 Determinism** | Is this reproducible? Re-runs the full chain N times with a fresh analyzer process per iteration, prints every SHA-256, and reports exit 0 (identical) or 3 (drift) — the CLI's own rule. |
| **04 Exports & Rules** | What does a reviewer consume? The GitHub review comment (Markdown *and* the server-rendered HTML), SARIF 2.1.0, the canonical JSON, plus a sandbox for editing `rules.json` without touching the repository. |

The rules sandbox is the only place that can change a number: edits are written
to a private temp file (mode `0600`) that is deleted after the run, and the
repository `rules.json` is never modified — a test asserts exactly that. Because
that file does not outlive the request, every `reproduce_command` for a sandbox
report names `custom-rules.json` instead of `rules.json`: replaying the command
with the repository rules would print a different score than the one on screen.
Save the edited JSON under that name to reproduce it offline.

Sandbox rules require a live analyzer. A captured fixture report was scanned with
the repository `rules.json`, so applying different rules to it would display a
score those rules never produced; the server refuses with a 422 and the dashboard
says so, rather than showing a report whose provenance is a lie.

### API

Every number on screen comes from one of these endpoints. All of them resolve
their target inside `--workspace`, so a path that escapes the checkout is
rejected before anything is read.

| Endpoint | Returns |
| --- | --- |
| `GET /api/health` | Liveness and the resolved workspace root |
| `GET /api/targets` | Analyzable directories plus whether the real engine is available |
| `POST /api/targets/upload` | Stores one attached source file and returns the new `Target` (`kind: "upload"`) |
| `GET /api/rules` | `rules.json` content, SHA-256 and validity (`exists:false` when absent) |
| `POST /api/analyze` | Canonical report + SHA-256 + gate decision + reproduce command |
| `POST /api/compare` | The CLI's `ComparisonReport` verbatim (`--compare`); the dashboard analyzes one patch and does not call it |
| `POST /api/verify` | Per-run SHA-256 and duration, `identical`, `exit_code` (`--verify-runs`) |
| `POST /api/simulate` | Per-site PASS/STALE/PENDING verdicts for "tomorrow's requirement" |
| `POST /api/export/markdown` | `review.md`; `?preview=1` returns the Markdown *and* its HTML |
| `POST /api/export/sarif` | `report.sarif` |
| `POST /api/export/json` | The exact bytes the SHA-256 is computed over |

Request bodies share one shape; every field is optional except `target`
(`target_a`/`target_b` for `--compare`):

```jsonc
{
  "target": "greenci/testdata/patch_b",
  "fail_on": "high",        // none | low | medium | high | critical
  "context": 1,             // evidence lines around a finding, 0..3
  "runs": 5,                // --verify-runs, clamped to 2..10
  "custom_rules": { /* ... */ }   // sandbox rules; never written to disk
}
```

```bash
curl -s localhost:8080/api/analyze -H 'Content-Type: application/json' \
  -d '{"target":"greenci/testdata/patch_b","fail_on":"high"}' | jq .gate
```

### The engine is optional, and the UI says so

`--engine` is probed once with `--help`; if the analyzer cannot start (no
Python, no `tree-sitter-language-pack`) the pipeline falls back to the report
captured from the real analyzer, and every affected panel is labelled
`captured fixture` instead of `live analyzer`, with the reason in the warnings
list. An air-gapped `docker run` with no mount therefore shows the real numbers
of the bundled patches rather than an empty page — and never pretends to have
scanned anything.

### Dashboard flags

| Flag | Default | Meaning |
| --- | --- | --- |
| `--addr` | `:8080` | Listen address |
| `--workspace` | `.` | Repository root; every target is resolved inside it |
| `--rules` | `rules.json` | Rules config passed to the analyzer (read-only) |
| `--engine` | `python3 analyzer/main.py` | Analyzer command |
| `--engine-timeout` | `60s` | Bound on a single analyzer run |
| `--web-dir` | `<workspace>/web/dist`, else `<workspace>/web` | Where the built assets live (`GREENCI_WEB_DIR` overrides) |
| `--demo` | repository patches | Bundled patches as `path[:label[:fallback]]`, comma-separated |

The CLI's flags, output schemas and exit codes are untouched: `greenci` and
`greenci-web` are separate binaries, and `docker run greenci` still runs the
terminal report.

## Flags

| Flag | Default | Meaning |
| --- | --- | --- |
| `--target` | `.` | Analyzed repository or patch directory |
| `--rules` | `rules.json` | Rules config path passed to the engine |
| `--engine` | `python3 analyzer/main.py` | Engine command; the runtime is swappable |
| `--engine-timeout` | `30s` | Hard limit per engine run |
| `--from-raw` | – | Read a captured engine report instead of running the engine |
| `--format` | `text` | `text`, `json`, `both`, or `none` (artifacts only) |
| `--out` | – | Write the JSON report to this path |
| `--sarif` | – | Write a SARIF 2.1.0 log for the VS Code SARIF Viewer |
| `--compare` | – | Compare `--target` (A) against this second target (B) and print a verdict table |
| `--markdown` | – | Write a GitHub-flavoured review comment (Markdown) |
| `--verify-runs` | `0` | Rebuild N times and compare SHA-256 hashes |
| `--context` | `1` | Context lines around each evidence range |
| `--fail-on` | `none` | Fail with exit 1 when the risk reaches `low`/`medium`/`high`/`critical` |
| `--no-color` | `false` | Disable ANSI colours (auto-off when stdout is not a TTY) |

Exit codes:

| Code | Meaning |
| --- | --- |
| `0` | Report produced. **A HIGH/CRITICAL risk level still exits 0** unless `--fail-on` asks otherwise |
| `1` | `--fail-on` policy triggered (e.g. `--fail-on high` on a HIGH report) |
| `2` | Operational error: bad flags, engine failure, unreadable report, missing target |
| `3` | `--verify-runs` detected non-deterministic output |

This split keeps `docker run` and judge scripts from looking like a crash when
the report is genuinely alarming: the risk lives in the report, the exit code
only changes when you opt in with `--fail-on`.

### What `--verify-runs N` actually proves

It re-runs the **whole chain** N times. With no `--from-raw` the external engine
(`--engine`, i.e. AST + rules) is executed again on **every** iteration, and a
fresh snippet reader is created each time, so nothing from run 1 can leak into
run 2. The compared SHA-256 therefore covers engine + builder + renderer, not
just the Go formatter — a non-deterministic analyzer is caught too:

```
$ greenci --engine ./engine.sh --target . --verify-runs 3
run 1/3  sha256=04f8b352…
run 2/3  sha256=f245b1d6…
greenci: non-deterministic output detected: …  -> exit 3
```

`TestVerifyRunsCallsEngineEveryIteration` in
[`greenci/main_test.go`](greenci/main_test.go) asserts the engine is invoked N
times (not once), so this cannot silently regress into a cached `RawReport`.

### `--compare` — the A-vs-B verdict

The point of the whole project in one command: a clean patch keeps a business
rule in one place, a risky patch fans it out. `--compare` builds both reports
through the exact same pipeline and prints one table:

```
$ make compare
========================================================================
 GREEN CI LIES — PATCH COMPARISON (A vs B)
========================================================================
 Metric                   | Patch A (clean) | Patch B (risky) | Delta
--------------------------+-----------------+-----------------+--------
 Risk Score               | 0/100 [LOW]     | 74/100 [HIGH]   | +74 [!]
 Sites Needed per Change  | 1               | 3               | +2 [!]
 Duplicated Rule Clusters | 0               | 1               | +1 [!]
 Affected Entry Points    | 0               | 3 (fragmented)  | +3 [!]
 Max Nesting Depth        | 1               | 1               | 0
--------------------------+-----------------+-----------------+--------
Verdict: prefer Patch A — changing a business rule touches 1 site
instead of 3 (eliminates partial-update drift).
========================================================================
```

Rows are derived from the two `FinalReport` values, so the table, the verdict and
the JSON can never disagree. `--format json` is rejected on purpose: a comparison
is a review artefact; use `--out` to persist `ComparisonReport` instead.

Exit codes are unchanged — a comparison that finds a regression is still a
successful run (`0`). Combine with `--fail-on` on a normal run to gate CI.

### `--markdown` — the PR comment

```bash
make markdown          # -> review.md
```

Produces the same evidence a reviewer gets in the terminal, formatted for GitHub:
risk badge, per-finding table (rule hash, sites to update, entry points), why it
matters, the offending snippet in a fenced block, and a "Verify locally
(100% reproducible)" footer with the SHA-256 and one `docker run` command.

The badge shows the **effective** risk level, so a MEDIUM report holding one HIGH
finding renders as `🔴 HIGH RISK` with an explicit note that it fails
`--fail-on high` — the review can never contradict the gate.

Output is deterministic (no timestamps, no absolute paths, no map iteration), so
re-running on unchanged code posts a byte-identical comment instead of churning.

### The reproduce footer

The terminal report ends with an explicit reproduce command:

```
Reproduce & verify determinism:
  docker run --rm --network none -v "$PWD:/workspace" greenci --target
  'greenci/testdata/patch_b' --verify-runs 5
```

It is printed only by the text renderer, never embedded in the JSON, so the
machine-readable contract stays free of host-specific paths.

### SARIF paths are relative to the working directory

`artifactLocation.uri` is emitted relative to the **working directory**, not to
`--target`. With `--target greenci/testdata/patch_b` the URI is
`greenci/testdata/patch_b/src/api.ts`, which is what VS Code resolves when the
repository root is open.

This matters because the repository root really contains an unrelated `src/`
(Python analyzer code): a bare `src/api.ts` would silently point at the wrong
file. URIs are deliberately kept relative rather than absolute with
`originalUriBaseIds`, so a report generated on one machine still opens on another;
an absolute or parent-escaping `--target` falls back to target-relative URIs.

## Engine contract (`RawReport`)

The engine emits one JSON object. Findings describing the *same* duplicated
business rule must be grouped into a single incident (optionally sharing
`rule_hash`) and must report how many independent definitions exist, so the
report can express **change amplification**.

```json
{
  "target": "testdata/patch_b",
  "risk_score": 84,
  "risk_level": "HIGH",
  "metrics": { "duplication_count": 3, "max_nesting_depth": 2, "magic_numbers": 0,
               "diff_bloat_ratio": 1.0, "empty_test_asserts": 1 },
  "findings": [
    {
      "rule_id": "RULE_FRAGMENTATION",
      "rule_hash": "9f2c1a",
      "severity": "HIGH",
      "weight": 45,
      "message": "The order dispatch eligibility rule is re-implemented in three independent places.",
      "impact": "A new requirement applied to the portal leaves api and batch unprotected.",
      "business_rule": "Order dispatch eligibility (o => o.ready && !o.hold)",
      "rule_definitions": 3,
      "entry_points": ["portal", "api", "batch"],
      "location": { "file": "src/portal.ts", "start_line": 2, "end_line": 2 },
      "related_locations": [
        { "file": "src/api.ts", "start_line": 4, "end_line": 4 },
        { "file": "src/batch.ts", "start_line": 2, "end_line": 2 }
      ]
    }
  ],
  "metadata": {
    "tool_version": "0.1.0", "rules_version": "1.0.0",
    "rules_hash": "dab990149f3862fd", "analyzed_files_count": 3,
    "languages_detected": ["typescript"]
  }
}
```

`rule_definitions` is the "Sites needed to update this rule" number and
`entry_points` drives the affected-surface list in both the terminal report and
SARIF properties. Paths are relative to `--target`.

### Accepted aliases and ignored fields

The real engine output was validated against this CLI and runs unchanged:

| Engine emits | Our behaviour |
| --- | --- |
| `target` **or** `target_path` | both accepted; `--target` wins for display so an absolute Windows path never leaks into the report |
| `metadata` (`tool_version`, `rules_version`, `rules_hash`, `analyzed_files_count`, `languages_detected`) | preserved and echoed as `engine` in the JSON report and as SARIF `runs[0].invocations[0].properties` |
| `summary`, `passed_gate` | ignored — we compute our own summary and gate so the wording stays consistent |
| `location.snippet`, `location.symbol_name` | ignored — snippets are re-read from disk so they always match the checked-out code |

`metadata` is optional: leave it out and the `engine` key simply disappears from
the output.

### For the engine side (Participants 1–2)

A file that is valid for this CLI is checked in at
[`greenci/testdata/raw_report_b.json`](greenci/testdata/raw_report_b.json) — use
it as the reference shape. The bridge is tolerant, not brittle:

- **Required per finding:** `rule_id`, `severity`, `location.file`.
- **Required top level:** `risk_score` (0–100) and `risk_level`.
- **Recommended:** `rule_hash` (groups occurrences of one business rule),
  `business_rule`, `rule_definitions`, `entry_points`, `related_locations`,
  `metadata`.
- **Missing fields never abort the run:** the finding is reported with a warning
  on stderr, so a half-finished engine still produces a usable report.
- **Keep `risk_level` consistent with your findings.** `--fail-on` compares the
  threshold against the worse of `risk_level` and the most severe finding, so a
  `MEDIUM` report containing a `HIGH` finding still trips `--fail-on high` (and
  the message names that finding). If the aggregate level flips to `MEDIUM`
  while individual findings stay `HIGH`, say so explicitly rather than lowering
  the severity.
- Ordered determinism is ours: findings are sorted and normalised regardless of
  the order the engine emitted them, so `--verify-runs` stays stable.
- Paths must stay inside `--target`; anything escaping it is rejected.
- **stderr is yours, stdout is ours:** diagnostics/tracebacks go to stderr (they
  are surfaced verbatim in our error message), stdout must be one clean JSON
  object. Anything extra on stdout breaks decoding.
- **Determinism starts on your side.** `--verify-runs` re-runs your analyzer and
  compares hashes, so anything varying between runs shows up as drift. Concretely:
  sort findings before printing, do not embed timestamps/absolute paths/durations,
  and iterate files in sorted order. Our builder re-sorts everything it can, but
  a `risk_score` computed from an unordered `set` will still flap.
- **`get_parser("typescript")` must not hit the network at scan time.** If you
  use `tree-sitter-language-pack`, either prefetch in the image (already done in
  our Dockerfile for `typescript`, `tsx`, `javascript`) or add your languages to
  that `prefetch([...])` list. A container run with `--network none` is the test.

### Integration checklist (send to Participants 1, 2 and 4)

1. **How do we start your analyzer?** Exact command (`python3 analyzer/main.py`
   or `node analyzer/main.js`) and the dependency manifest (`requirements.txt`
   or `package.json`). A requirements file at the repo root or in `analyzer/` is
   auto-baked into the image together with the tree-sitter grammars; a Node
   stack needs one base-image swap in the Dockerfile.
   *Verified against the real analyzer branch: Python +
   `tree-sitter-language-pack` runs the full chain offline in a non-root
   container, 5/5 identical hashes. The manifest is now `requirements.txt`
   (the misspelled name is still accepted).*
2. **Benchmark layout** — settled: `benchmarks/<case>/patch_a` and
   `benchmarks/<case>/patch_b`, six cases, listed in `benchmarks/manifest.json`.
   `make bench`, `make bench-compare` and `make docker-bench` use them; the
   dashboard lists each `patch_*` as its own target. `make demo-a`/`demo-b`
   still use the `greenci/testdata` fixture pair.
3. **Is all of your diagnostics on stderr**, with only the JSON report on
   stdout? That is what makes the error messages readable and the JSON decodable.

Already done on this side: CLI, tests, SARIF, Docker, determinism proof — all
waiting on the engine output. The reference shape is
[`greenci/testdata/raw_report_b.json`](greenci/testdata/raw_report_b.json).

## Layout

```
Makefile                      portable aliases (build/test/demo/sarif/verify/docker)
Dockerfile                    multi-stage; bakes requirements.txt + tree-sitter grammars
greenci/
  main.go                     CLI flags, orchestration, --verify-runs, --fail-on
  internal/greenci/
    types.go                  engine + final report contract
    evidence.go               cached, bounds-safe snippet extraction
    report.go                 build + deterministic normalisation
    json.go                   HTML-unescaped JSON rendering
    terminal.go               ANSI/TTY-aware risk report
    sarif.go                  SARIF 2.1.0 export
    runner.go                 os/exec engine runner (timeout, stderr)
    policy.go                 --fail-on threshold evaluation
    process_unix.go           process-group kill on timeout
  internal/webapi/            JSON API: routing, target sandbox, pipeline, exports
  cmd/greenci-web/            dashboard server (separate binary, CLI flags untouched)
  testdata/patch_b/           Portal / API / Batch demo scenario
web/                          dashboard UI: React 19 + Vite (see "Frontend layout")
  index.html                  the Vite shell (#root, favicon, noscript fallback)
  src/main.jsx                createRoot + SessionProvider + Dashboard
  src/api/client.js           the only place that speaks HTTP
  src/lib/                    request cache, per-endpoint hooks, rules, formatting
  src/state/session.jsx       reducer: tabs, targets, fail-on, context, runs, rules
  src/components/             shell, controls (incl. rules file picker), primitives
  src/views/                  one component per tab
  src/styles/app.css          the complete visual system
  dist/                       build output, served by greenci-web (git-ignored)
rules.json                    analyzer rules; mirrored by the UI's sandbox
requirements.txt              pinned analyzer dependencies (baked into the image)
analyzer/main.py              analyzer CLI: AST + rules -> RawReport JSON on stdout
src/                          parser (tree-sitter -> UIR), rule engine, models
TestBenches/                  analyzer unit tests (unittest)
benchmarks/
  manifest.json               expected risk level per patch
  run_benchmarks.py           benchmark gate (levels + 5x SHA-256)
  <case>/patch_a, patch_b     clean vs risky variant, same exported API
  <case>/tests/               one node:test suite run against both variants
.github/workflows/ci.yml      Go, green benchmarks, analyzer gate, air-gapped Docker
```
