.PHONY: test integration services-catalog compose-down generate generate-check fetch-spec spec-drift extract-test docs docs-links docs-serve

# docs builds the site served at homeassistant-go.taumatix.dev into _site/.
docs:
	go run ./cmd/docs -out _site

# docs-links also fetches every page the site links to elsewhere (network).
docs-links:
	go run ./cmd/docs -out _site -check-links

docs-serve: docs
	python3 -m http.server --directory _site --bind 127.0.0.1 8000

test:
	go test ./...

# One environment for the root and api test binaries (-p 1 runs them in turn). With
# HA_GO_TEST_URL/HA_GO_TEST_BROKER set the harness uses those and compose is never touched.
integration:
	HA_GO_TEST_KEEP=1 go test -tags integration -p 1 -timeout 30m -count=1 ./... ; rc=$$?; \
	if [ -z "$$HA_GO_TEST_URL" ]; then $(MAKE) compose-down; fi; exit $$rc

# services-catalog re-takes api/testdata/services.json from the pinned Home
# Assistant (the same environment as `make integration`). Review the diff, then
# run 'make generate'.
services-catalog:
	HA_GO_DUMP_SERVICES="$(CURDIR)/api/testdata/services.json" HA_GO_TEST_KEEP=1 go test -tags integration -count=1 -run TestDumpServiceCatalog ./internal/test/catalog/ ; rc=$$?; \
	if [ -z "$$HA_GO_TEST_URL" ]; then $(MAKE) compose-down; fi; exit $$rc

compose-down:
	docker compose --project-name ha-test --file internal/test/testdata/docker-compose.yaml down --volumes --remove-orphans

# generate rebuilds domains/ and icons/ from the committed spec
# (internal/gen/spec/core), the service catalog and the curation. It is offline.
generate:
	go generate ./...

# generate-check fails when the checked-in generated files differ from what the
# committed inputs produce (changed, missing or stray files alike).
generate-check: generate
	@if [ -n "$$(git status --porcelain -- domains icons mqtt/internal)" ]; then \
		git status --short -- domains icons mqtt/internal; \
		echo "generated files drifted from their inputs: run 'make generate' and commit the result"; \
		exit 1; \
	fi

# fetch-spec reads the spec out of Home Assistant core by importing it inside
# the pinned image (Apple `container`, else docker): entity domains, MQTT
# discovery schemas and tables, REST views, WebSocket commands and icon names.
# It is the only target that reads upstream besides services-catalog. Review the
# diff of internal/gen/spec/core, then run 'make generate' and commit it all.
fetch-spec:
	internal/gen/extract/run.sh internal/gen/spec/core

# spec-drift fails when the image named by HA_GO_TEST_HA_TAG declares something
# else than the committed spec; the diff says what. The manifest names the
# image, so it differs by design and is not compared.
spec-drift: fetch-spec
	@git add --intent-to-add internal/gen/spec/core
	git diff --exit-code --stat --patch HEAD -- internal/gen/spec/core ':!internal/gen/spec/core/manifest.json'

# extract-test checks the extractor's rules and refusals with the standard
# library's unittest, so it needs neither Home Assistant nor a Python package.
extract-test:
	cd internal/gen/extract && PYTHONDONTWRITEBYTECODE=1 python3 -m unittest -v test_extract
