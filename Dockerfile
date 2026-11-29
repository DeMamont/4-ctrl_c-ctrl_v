# syntax=docker/dockerfile:1

# ---- build stage -----------------------------------------------------------
FROM golang:1.24-alpine AS builder

WORKDIR /src

# Dependencies first so the module cache survives source edits.
COPY greenci/go.mod greenci/go.sum ./greenci/
RUN cd greenci && go mod download

COPY greenci/ ./greenci/
RUN cd greenci && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/greenci .
# The dashboard binary ships next to the CLI. The CLI stays the entrypoint, so
# `docker run greenci` behaves exactly as before; `--entrypoint greenci-web`
# starts the HTTP server instead.
RUN cd greenci && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/greenci-web ./cmd/greenci-web

# ---- dashboard UI stage ----------------------------------------------------
# The dashboard is a React app built by Vite. It is compiled here rather than in
# the builder stage because it needs Node, and rather than on the host so that
# `docker build .` works from a clean checkout with no node_modules present.
FROM node:24-alpine AS web

WORKDIR /src/web

# The lockfile makes the install reproducible; the manifests come first so the
# npm cache layer survives edits to the UI sources.
COPY web/package.json web/package-lock.json ./
RUN npm ci

COPY web/ ./
RUN npm run build

# ---- engine dependencies stage ---------------------------------------------
# Debian slim (glibc), not Alpine/musl. This matters for the planned analyzer
# stack (Python + tree-sitter-language-pack): its only published wheels are
# abi3-manylinux_2_34, so on musl pip falls back to compiling every grammar
# (~163s, needs gcc + musl-dev + python3-dev) instead of a 4s wheel install.
#
# The manifest is optional. Until the analyzer is merged this stage is a no-op;
# as soon as a requirements file appears at the repo root or in analyzer/, the
# engine's dependencies and grammars are baked in with no Dockerfile edit.
# Both spellings are accepted: the analyzer branch currently ships
# `requirments.txt`, and a rename should not silently disable the install.
FROM python:3.12-slim AS engine-deps

WORKDIR /ctx

ENV PIP_ROOT_USER_ACTION=ignore \
    XDG_CACHE_HOME=/opt/engine/cache

COPY . .

RUN set -eux; \
    mkdir -p /opt/engine; \
    installed=0; \
    for req in /ctx/requirements.txt /ctx/analyzer/requirements.txt \
               /ctx/requirments.txt /ctx/analyzer/requirments.txt; do \
        if [ -f "$req" ]; then \
            echo "installing engine dependencies from $req"; \
            pip install --no-cache-dir --prefix=/opt/engine -r "$req"; \
            installed=1; \
        fi; \
    done; \
    if [ "$installed" -eq 0 ]; then \
        echo "no engine requirements.txt yet - engine-free demo only"; \
    fi

# tree-sitter-language-pack ships a Rust loader that downloads grammar
# bundles on first use into XDG_CACHE_HOME. Doing that at build time keeps the
# runtime fully offline: `docker run --network none` still produces a report.
# The guard lives inside Python so the heredoc stays a single shell command.
RUN set -eux; \
    PYTHONPATH=/opt/engine/lib/python3.12/site-packages python3 - <<'PY'
try:
    from tree_sitter_language_pack import prefetch
except ImportError:
    print("tree-sitter-language-pack not installed - nothing to prefetch")
else:
    prefetch(["typescript", "tsx", "javascript", "python"])
    print("grammars prefetched into the image")
PY

# The baked cache must survive `--user $(id -u):$(id -g)`, which is exactly how
# `make docker-engine` runs the image. Two constraints come from the library:
# it refuses a cache that is group/other-writable, and it must not need to write
# when every requested grammar is already present. Hence a plain read-only tree
# (0755/0644) rather than a world-writable one.
RUN set -eux; \
    cache=/opt/engine/cache/tree-sitter-language-pack; \
    if [ -d "$cache" ]; then \
        chmod -R a+rX /opt/engine/cache; \
        find "$cache" -type d -exec chmod 0755 {} +; \
        find "$cache" -type f -exec chmod 0644 {} +; \
    fi

# ---- runtime stage ---------------------------------------------------------
FROM python:3.12-slim AS runtime

# Engine dependencies, when present, live in an isolated prefix so the base
# image stays pristine and the layer stays small.
COPY --from=engine-deps /opt/engine /opt/engine

# A .pth file makes the prefix importable without PYTHONPATH overriding the
# user's own environment, so a mounted analyzer cannot shadow it by accident.
RUN set -eux; \
    site="$(python3 -c 'import site; print(site.getsitepackages()[0])')"; \
    echo "/opt/engine/lib/python3.12/site-packages" > "$site/engine.pth"; \
    groupadd -g 10001 greenci; \
    useradd -u 10001 -g 10001 -m -s /usr/sbin/nologin greenci; \
    mkdir -p /workspace; \
    chown greenci:greenci /workspace

ENV PATH=/opt/engine/bin:$PATH \
    GREENCI_BAKED_CACHE=/opt/engine/cache \
    XDG_CACHE_HOME=/opt/engine/cache \
    PYTHONUNBUFFERED=1 \
    PYTHONDONTWRITEBYTECODE=1

# tree-sitter-language-pack takes a download lock inside XDG_CACHE_HOME even
# when every requested grammar is already baked in, so the runtime user must be
# able to write there. The image cache is root-owned and read-only, and with
# `--user $(id -u):$(id -g)` the uid is not even known at build time, so the
# entrypoint copies the baked cache into a per-uid writable directory. Copying
# as the runtime user makes the new files owned by that user.
COPY --chmod=0755 <<'SH' /usr/local/bin/greenci-entrypoint
#!/bin/sh
set -e
if [ -d "${GREENCI_BAKED_CACHE:-/nonexistent}" ]; then
    run_cache="${TMPDIR:-/tmp}/greenci-cache-$(id -u)"
    if [ ! -d "$run_cache" ]; then
        mkdir -p "$run_cache"
        cp -R "$GREENCI_BAKED_CACHE/." "$run_cache/"
    fi
    export XDG_CACHE_HOME="$run_cache"
fi
# `docker run greenci bench [--runs N]` runs the benchmark gate (expected risk
# levels + SHA-256 determinism) through the same cache setup as the CLI.
if [ "${1:-}" = "bench" ]; then
    shift
    exec python3 benchmarks/run_benchmarks.py "$@"
fi
# `docker run greenci examples [-v]`: good/bad smoke samples vs expected levels.
if [ "${1:-}" = "examples" ]; then
    shift
    exec python3 examples/check_examples.py "$@"
fi
exec greenci "$@"
SH

COPY --from=builder /out/greenci /usr/local/bin/greenci
COPY --from=builder /out/greenci-web /usr/local/bin/greenci-web
COPY --chown=greenci:greenci greenci/testdata/ /app/testdata/
# The built dashboard lives next to the fixtures and is pointed at explicitly:
# the runtime workspace is a mounted checkout, which has no web/dist of its own.
COPY --from=web --chown=greenci:greenci /src/web/dist/ /app/web/
COPY --chown=greenci:greenci rules.json /app/rules.json

# The analyzer, its rules and the benchmark pairs are baked into /workspace, so
# the real engine runs with no bind mount:
#   docker run --rm --network none greenci --target benchmarks/02-shipping-label/patch_b
#   docker run --rm --network none greenci bench
# Mounting a checkout over /workspace replaces all of this with the local copy.
COPY --chown=greenci:greenci analyzer/ /workspace/analyzer/
COPY --chown=greenci:greenci src/ /workspace/src/
COPY --chown=greenci:greenci benchmarks/ /workspace/benchmarks/
COPY --chown=greenci:greenci examples/ /workspace/examples/
COPY --chown=greenci:greenci rules.json /workspace/rules.json

# The built dashboard is not part of the workspace above: it is served from
# /app so a bind mount over /workspace cannot hide it. The server is pointed at
# it explicitly, because a checkout has no web/dist of its own.
ENV GREENCI_WEB_DIR=/app/web

# /workspace is the mount point for the analyzed repository, so the defaults
# --engine "python3 analyzer/main.py" and --rules rules.json resolve against the
# mounted checkout without rewriting any path.
WORKDIR /workspace

# Non-root: no root-owned artifacts left behind in a mounted workspace.
USER greenci

LABEL org.opencontainers.image.title="greenci" \
      org.opencontainers.image.description="Deterministic Green CI Lies architectural risk report (terminal, JSON, SARIF 2.1.0)" \
      org.opencontainers.image.licenses="MIT"

# Engine-free default: the bundled fixture + demo sources, no mounts required.
# Absolute paths keep it working from any WORKDIR.
#
# The dashboard is opt-in and never changes what `docker run greenci` does:
#   docker run --rm -p 127.0.0.1:8080:8080 --network none \
#     -v "$PWD:/workspace" --entrypoint /usr/local/bin/greenci-web greenci \
#     --addr 0.0.0.0:8080 --workspace /workspace
# With no mount it falls back to the baked fixtures under /app, so the UI works
# air-gapped out of the box.
ENTRYPOINT ["/usr/local/bin/greenci-entrypoint"]
CMD ["--from-raw", "/app/testdata/raw_report_b.json", "--target", "/app/testdata/patch_b"]
