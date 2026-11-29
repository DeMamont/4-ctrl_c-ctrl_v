# Portable "aliases" for the whole team: no shell setup required.
#
#   make build     - compile the CLI into ./bin/greenci
#   make test      - run the Go test suite
#   make demo      - self-contained demo, no Python engine needed
#   make sarif     - write ./report.sarif for VS Code / GitHub code scanning
#   make verify    - prove 100% reproducibility (5 runs, identical SHA-256)
#   make compare   - one table: Patch A (1 site) vs Patch B (3 sites)
#   make markdown  - write review.md, a GitHub review comment
#   make docker-demo - run the same demo inside the container
#   make web       - build and serve the dashboard on http://localhost:8080
#   make web-dev   - Vite dev server with hot reload, proxying the Go API
#   make docker-web - the same dashboard from the image, port 8080
#   make bench-test - green CI: benchmark unit tests pass for patch A and B
#   make bench     - benchmark gate: expected risk levels + 5x SHA-256 per patch
#   make bench-compare - greenci --compare on every benchmark pair
#   make docker-bench - the benchmark gate inside the image, air-gapped
#
# Targets that need the analyzer engine are guarded: they print a hint instead
# of failing when analyzer/main.py is not present in this checkout.

BIN      := bin/greenci
WEBBIN   := bin/greenci-web
MODULE   := greenci
PATCH_A  := $(MODULE)/testdata/patch_a
PATCH_B  := $(MODULE)/testdata/patch_b
TARGET   := $(PATCH_B)
RULES    := rules.json
# The analyzer runs from the project venv when `make engine-deps` created one,
# and from the interpreter on PATH otherwise. Recursive (`=`) on purpose: the
# venv may only appear while this very make run executes its prerequisites.
VENV     := .venv
VENV_PY  := $(VENV)/bin/python3
ENGINE_PY = $(shell test -x $(VENV_PY) && echo $(VENV_PY) || echo python3)
ENGINE    = $(ENGINE_PY) analyzer/main.py
SAMPLE   := $(MODULE)/testdata/raw_report_b.json
OUT_JSON := report.json
OUT_SARIF:= report.sarif
OUT_MD   := review.md
IMAGE    := greenci
WEB_ADDR ?= 127.0.0.1:8080
# SELinux hosts (Fedora/RHEL) deny container access to bind mounts unless the
# volume is relabelled with ":z"; elsewhere the flag is a harmless no-op but is
# left out to avoid touching the working tree's labels. Auto-detected, override
# with `make docker-engine DOCKER_VOL_OPTS=`.
DOCKER_VOL_OPTS ?= $(shell getenforce 2>/dev/null | grep -qi enforcing && echo ':z')
# The analyzer manifest is spelled requirments.txt (sic) in this repo; accept both
# so the handoff does not depend on the typo being fixed first.
ENGINE_DEPS := $(firstword $(wildcard requirements.txt requirments.txt analyzer/requirements.txt analyzer/requirments.txt))
# Installing the analyzer deps is a one-off: the stamp records that the venv
# already matches the manifest, so `make web` stays fast on every later run.
ENGINE_STAMP := $(VENV)/.engine-deps
PYTHON    ?= python3

.DEFAULT_GOAL := build

.PHONY: all build test vet fmt verify demo demo-json sarif demo-a demo-b compare markdown \
        bench-test bench bench-compare docker-bench docker-freeze \
        engine-check engine-deps engine-auto \
        web web-dev web-ui web-build docker-build docker-demo docker-verify \
        docker-engine docker-compare docker-markdown docker-web docker-info \
        docker-offline docker-offline-verify clean

all: build test

build:
	cd $(MODULE) && go build -trimpath -o ../$(BIN) .

# The dashboard is a second binary: the CLI keeps its flags and exit codes.
web-build:
	cd $(MODULE) && go build -trimpath -o ../$(WEBBIN) ./cmd/greenci-web

# The dashboard UI is a React app built by Vite; the server serves web/dist.
# `npm ci` is used when the lockfile exists so a build is reproducible, and
# `--omit=dev` is not: Vite itself is a build-time dependency.
WEB_DIR  := web
WEB_DIST := $(WEB_DIR)/dist

web-ui:
	@test -f $(WEB_DIR)/package.json || { echo "$(WEB_DIR)/package.json not found"; exit 1; }
	cd $(WEB_DIR) && if [ -f package-lock.json ]; then npm ci; else npm install; fi
	cd $(WEB_DIR) && npm run build
	@test -f $(WEB_DIST)/index.html || { echo "vite build produced no $(WEB_DIST)/index.html"; exit 1; }

test:
	cd $(MODULE) && go test -count=1 ./...

vet:
	cd $(MODULE) && go vet ./...

fmt:
	cd $(MODULE) && gofmt -l -w .

# Reproducibility proof: five runs must produce the same SHA-256.
verify: build
	$(BIN) --from-raw $(SAMPLE) --target $(TARGET) --format json --verify-runs 5

# Self-contained demo of the "Green CI Lies" report.
demo: build
	$(BIN) --from-raw $(SAMPLE) --target $(TARGET)

demo-json: build
	$(BIN) --from-raw $(SAMPLE) --target $(TARGET) --format json --out $(OUT_JSON)

# SARIF 2.1.0 for VS Code / GitHub code scanning.
sarif: build
	$(BIN) --from-raw $(SAMPLE) --target $(TARGET) --format none --sarif $(OUT_SARIF)
	@echo "wrote $(OUT_SARIF)"

# The analyzer needs tree-sitter + tree-sitter-language-pack, which the image
# bakes in but a bare host usually does not. Install them into a project venv so
# a plain `make web` can actually parse an attached file (see engine-deps).
engine-deps:
	@test -f analyzer/main.py || { \
		echo "analyzer/main.py not found - nothing to install for"; \
		exit 1; }
	@test -f $(ENGINE_DEPS) || { \
		echo "no analyzer manifest found (expected $(ENGINE_DEPS))"; \
		exit 1; }
	@if [ -x $(VENV_PY) ] && [ -f $(ENGINE_STAMP) ] && [ $(ENGINE_STAMP) -nt $(ENGINE_DEPS) ]; then \
		echo "analyzer deps already installed in $(VENV)/ (engine: $(ENGINE))"; \
		exit 0; \
	fi; \
	test -x $(VENV_PY) || $(PYTHON) -m venv $(VENV) && \
	$(VENV_PY) -m pip install --quiet --disable-pip-version-check -r $(ENGINE_DEPS) && \
	$(VENV_PY) analyzer/main.py --help >/dev/null && \
	touch $(ENGINE_STAMP) && \
	echo "analyzer deps installed into $(VENV)/ (engine: $(VENV_PY) analyzer/main.py)"

# `make web` installs the analyzer when it can, because attaching a file is the
# one dashboard action that genuinely needs it. A host without python3 still
# gets the dashboard, in fixture mode, and the UI says so.
engine-auto:
	@$(MAKE) --no-print-directory engine-deps || { \
		echo "continuing without the analyzer: the dashboard will replay the captured"; \
		echo "fixtures and refuse an attached file until 'make engine-deps' succeeds."; \
	}

# The analyzer needs tree-sitter-language-pack, which the image bakes in but a
# bare host usually does not. Fail with a pointer to the venv or the container
# targets instead of letting the CLI surface a ModuleNotFoundError traceback.
engine-check:
	@test -f analyzer/main.py || { \
		echo "analyzer/main.py not found - run 'make demo' or 'make sarif' for the engine-free demo"; \
		exit 1; }
	@$(ENGINE) --help >/dev/null 2>&1 || { \
		echo "the analyzer cannot start on this host (missing Python deps)."; \
		echo "install them with 'make engine-deps', or use the container:"; \
		echo "make docker-compare / make docker-markdown / make docker-engine"; \
		exit 1; }

# Real engine runs against the two benchmark patches (requires analyzer/).
demo-a: build engine-check
	$(BIN) --engine "$(ENGINE)" --target $(PATCH_A) --rules $(RULES)

demo-b: build engine-check
	$(BIN) --engine "$(ENGINE)" --target $(PATCH_B) --rules $(RULES) --sarif $(OUT_SARIF)

# The headline demo: one table that proves patch A needs 1 edit per rule change
# while patch B needs 3.
compare: build engine-check
	$(BIN) --engine "$(ENGINE)" --target $(PATCH_A) --compare $(PATCH_B) --rules $(RULES)

# GitHub-flavoured review comment for the risky patch.
markdown: build engine-check
	$(BIN) --engine "$(ENGINE)" --target $(PATCH_B) --rules $(RULES) \
		--format none --markdown $(OUT_MD)
	@echo "wrote $(OUT_MD)"

docker-build:
	docker build -t $(IMAGE) .

# The image ships the CLI plus fixtures, so the demo needs no Python engine.
docker-demo:
	docker run --rm $(IMAGE)

docker-verify:
	docker run --rm $(IMAGE) --from-raw /app/testdata/raw_report_b.json \
		--target /app/testdata/patch_b --format json --verify-runs 5

# Real engine on a mounted checkout. --user keeps the generated files owned by
# you instead of uid 10001; without a mount the CLI runs as non-root anyway.
docker-engine:
	docker run --rm --user "$(shell id -u):$(shell id -g)" \
		-v "$(PWD):/workspace$(DOCKER_VOL_OPTS)" $(IMAGE) \
		--target $(PATCH_B) --rules rules.json --engine "python3 analyzer/main.py"

# Container variants of the two presentation targets: these always work because
# the image carries the analyzer, its grammars and the rules file.
docker-compare: docker-build
	docker run --rm --network none --user "$(shell id -u):$(shell id -g)" \
		-v "$(PWD):/workspace$(DOCKER_VOL_OPTS)" $(IMAGE) \
		--target $(PATCH_A) --compare $(PATCH_B) --rules rules.json \
		--engine "python3 analyzer/main.py"

docker-markdown: docker-build
	docker run --rm --network none --user "$(shell id -u):$(shell id -g)" \
		-v "$(PWD):/workspace$(DOCKER_VOL_OPTS)" $(IMAGE) \
		--target $(PATCH_B) --rules rules.json --format none --markdown $(OUT_MD) \
		--engine "python3 analyzer/main.py"
	@echo "wrote $(OUT_MD)"

# The local dashboard: the CLI pipeline behind a JSON API, plus the built UI.
# Opens on http://$(WEB_ADDR). The analyzer is installed into .venv on the first
# run so an attached file can be parsed; without python3 it falls back to the
# captured fixtures and every tab says so.
web: web-build web-ui engine-auto
	$(WEBBIN) --addr $(WEB_ADDR) --workspace . --engine "$(ENGINE)" --rules $(RULES)

# Hot reload while editing the UI: Vite serves web/ and proxies /api to a
# second terminal running `make web` (or the binary directly). Nothing extra is
# configured because both ports are fixed: server 8080, Vite 5173.
web-dev:
	cd $(WEB_DIR) && if [ -f package-lock.json ]; then npm ci; else npm install; fi
	cd $(WEB_DIR) && npm run dev

# The same dashboard from the image. It carries the analyzer, its grammars, the
# rules file and the baked fixtures, so every tab works without a mount or an
# outbound connection. Publishing a port needs the default network (a published
# port is unreachable under --network none); the dashboard itself still makes no
# network calls. Bound to loopback on purpose: it can read targets in the mount.
docker-web: docker-build
	docker run --rm -p $(WEB_ADDR):8080 \
		--user "$(shell id -u):$(shell id -g)" \
		-v "$(PWD):/workspace$(DOCKER_VOL_OPTS)" \
		--entrypoint /usr/local/bin/greenci-web $(IMAGE) \
		--addr 0.0.0.0:8080 --workspace /workspace \
		--engine "python3 analyzer/main.py" --rules rules.json
	@echo "dashboard: http://$(WEB_ADDR)"

# Info for the handoff: what the image will bake in on the next build.
docker-info:
	@echo "image:          $(IMAGE)"
	@echo "volume opts:    '$(DOCKER_VOL_OPTS)'"
	@echo "engine deps:    $(or $(ENGINE_DEPS),none yet - engine-free demo only)"
	@echo "grammars:       typescript, tsx, javascript (prefetched when the pack is present)"

# Proof the image needs no network: the whole pipeline must work air-gapped.
docker-offline:
	docker run --rm --network none $(IMAGE)

# Full air-gapped chain: real analyzer + bundled fixtures + determinism check.
docker-offline-verify:
	docker run --rm --network none $(IMAGE) --from-raw /app/testdata/raw_report_b.json \
		--target /app/testdata/patch_b --format json --verify-runs 5

# ---- benchmarks (benchmarks/<case>/patch_a vs patch_b) ----------------------
BENCH_CASES := $(sort $(patsubst %/patch_a/,%,$(wildcard benchmarks/*/patch_a/)))

# Green CI: one node:test suite per case, run against both variants. Needs only
# Node >= 20, no npm install.
bench-test:
	cd benchmarks && node --test

# The benchmark gate: every patch is scanned 5x by the real analyzer; fails on
# hash drift, on an unexpected risk level, or when B does not score above A.
bench: engine-check
	$(ENGINE_PY) benchmarks/run_benchmarks.py --rules $(RULES)

# The headline table for every pair, through the Go CLI.
bench-compare: build engine-check
	@for case in $(BENCH_CASES); do \
		$(BIN) --engine "$(ENGINE)" --rules $(RULES) \
			--target $$case/patch_a --compare $$case/patch_b || exit $$?; \
	done

# The same gate inside the image: analyzer, grammars and benchmarks are baked
# in, so this needs neither a mount nor the network.
docker-bench: docker-build
	docker run --rm --network none $(IMAGE) bench

# Prints the exact analyzer dependency versions resolved in the image; paste
# them into requirements.txt to pin the transitive ones too.
docker-freeze: docker-build
	docker run --rm --entrypoint pip $(IMAGE) freeze --path /opt/engine/lib/python3.12/site-packages

clean:
	rm -rf bin $(OUT_JSON) $(OUT_SARIF) $(OUT_MD) $(WEB_DIST)
