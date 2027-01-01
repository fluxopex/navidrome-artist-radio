.DEFAULT_GOAL := help
.PHONY: help format format-check lint test build package-dev package-release verify integration clean

PLUGIN := artist-radio

help: ## List the targets
	@grep -E '^[a-z-]+:.*##' $(MAKEFILE_LIST) | sed 's/:.*## /: /'

format: ## Format the code
	gofmt -w .

format-check: ## Fail if any file needs formatting
	@files="$$(gofmt -l .)"; if [ -n "$$files" ]; then echo "$$files"; exit 1; fi

lint: ## Run go vet
	go vet ./...
	go vet -tags integration ./integration/...

test: ## Run the tests
	go test -race ./...

build: ## Build plugin.wasm
	GOOS=wasip1 GOARCH=wasm go build -trimpath -ldflags='-s -w' -buildmode=c-shared -o plugin.wasm .

package-dev: build ## Build artist-radio.ndp
	rm -f $(PLUGIN).ndp
	zip -q $(PLUGIN).ndp plugin.wasm manifest.json

package-release: package-dev ## Build artist-radio.ndp and its checksum
	shasum -a 256 $(PLUGIN).ndp > $(PLUGIN).ndp.sha256

verify: format-check lint test package-dev ## Run every check

integration: package-dev ## Run the tests against real Navidrome servers
	GOOS=wasip1 GOARCH=wasm go build -tags integration -trimpath -buildmode=c-shared -o integration/fakeagent/plugin.wasm ./integration/fakeagent
	rm -f integration/fakeagent/fakeagent.ndp
	cd integration/fakeagent && zip -q fakeagent.ndp plugin.wasm manifest.json
	go test -tags integration -count=1 -v ./integration

clean: ## Remove build output
	rm -f plugin.wasm $(PLUGIN).ndp $(PLUGIN).ndp.sha256 integration/fakeagent/plugin.wasm integration/fakeagent/fakeagent.ndp
