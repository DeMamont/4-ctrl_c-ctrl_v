# Portable "aliases" for the whole team: no shell setup required.
#
#   make build     - compile the CLI into ./bin/greenci
#   make test      - run the Go test suite
#   make demo      - self-contained demo, no Python engine needed
#   make sarif     - write ./report.sarif for VS Code / GitHub code scanning
#   make verify    - prove 100% reproducibility (5 runs, identical SHA-256)
#   make docker-demo - run the same demo inside the container
#
# Targets that need the analyzer engine are guarded: they print a hint instead
# of failing when analyzer/main.py is not present in this checkout.

BIN      := bin/greenci
MODULE   := greenci
TARGET   := $(MODULE)/testdata/patch_b
RULES    := rules.json
ENGINE   := python3 analyzer/main.py
SAMPLE   := $(MODULE)/testdata/raw_report_b.json
OUT_JSON := report.json
OUT_SARIF:= report.sarif
IMAGE    := greenci
# SELinux hosts (Fedora/RHEL) deny container access to bind mounts unless the
# volume is relabelled with ":z"; elsewhere the flag is a harmless no-op but is
# left out to avoid touching the working tree's labels. Auto-detected, override
# with `make docker-engine DOCKER_VOL_OPTS=`.
DOCKER_VOL_OPTS ?= $(shell getenforce 2>/dev/null | grep -qi enforcing && echo ':z')
ENGINE_DEPS := $(firstword $(wildcard requirements.txt analyzer/requirements.txt))

.DEFAULT_GOAL := build

.PHONY: all build test vet fmt verify demo demo-json sarif demo-a demo-b engine-check docker-build docker-demo docker-verify docker-engine docker-info docker-offline docker-offline-verify clean

all: build test

build:
	cd $(MODULE) && go build -trimpath -o ../$(BIN) .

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

engine-check:
	@test -f analyzer/main.py || { \
		echo "analyzer/main.py not found - run 'make demo' or 'make sarif' for the engine-free demo"; \
		exit 1; }

# Real engine runs against the two benchmark patches (requires analyzer/).
demo-a: build engine-check
	$(BIN) --engine "$(ENGINE)" --target benchmarks/patch_a --rules $(RULES)

demo-b: build engine-check
	$(BIN) --engine "$(ENGINE)" --target benchmarks/patch_b --rules $(RULES) --sarif $(OUT_SARIF)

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
		--target benchmarks/patch_b --rules rules.json --engine "python3 analyzer/main.py"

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

clean:
	rm -rf bin $(OUT_JSON) $(OUT_SARIF)
