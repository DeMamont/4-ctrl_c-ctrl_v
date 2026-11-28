# syntax=docker/dockerfile:1

# ---- build stage -----------------------------------------------------------
FROM golang:1.24-alpine AS builder

WORKDIR /src

# Dependencies first so the module cache survives source edits.
COPY greenci/go.mod greenci/go.sum ./greenci/
RUN cd greenci && go mod download

COPY greenci/ ./greenci/
RUN cd greenci && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/greenci .

# ---- engine dependencies stage ---------------------------------------------
# Debian slim (glibc), not Alpine/musl. This matters for the planned analyzer
# stack (Python + tree-sitter-language-pack): its only published wheels are
# abi3-manylinux_2_34, so on musl pip falls back to compiling every grammar
# (~163s, needs gcc + musl-dev + python3-dev) instead of a 4s wheel install.
#
# The manifest is optional. Until the analyzer is merged this stage is a no-op;
# as soon as requirements.txt appears at the repo root or in analyzer/, the
# engine's dependencies and grammars are baked in with no Dockerfile edit.
FROM python:3.12-slim AS engine-deps

WORKDIR /ctx

ENV PIP_ROOT_USER_ACTION=ignore \
    XDG_CACHE_HOME=/opt/engine/cache

COPY . .

RUN set -eux; \
    mkdir -p /opt/engine; \
    installed=0; \
    for req in /ctx/requirements.txt /ctx/analyzer/requirements.txt; do \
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
    prefetch(["typescript", "tsx", "javascript"])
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
    XDG_CACHE_HOME=/opt/engine/cache \
    PYTHONUNBUFFERED=1 \
    PYTHONDONTWRITEBYTECODE=1

COPY --from=builder /out/greenci /usr/local/bin/greenci
COPY --chown=greenci:greenci greenci/testdata/ /app/testdata/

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
ENTRYPOINT ["greenci"]
CMD ["--from-raw", "/app/testdata/raw_report_b.json", "--target", "/app/testdata/patch_b"]
