.DEFAULT_GOAL := help
.PHONY: help format format-check lint test build package-dev package-release verify clean

PLUGIN := artist-radio

help: ## List the targets
	@grep -E '^[a-z-]+:.*##' $(MAKEFILE_LIST) | sed 's/:.*## /: /'

format: ## Format the code
	gofmt -w .

format-check: ## Fail if any file needs formatting
	@files="$$(gofmt -l .)"; if [ -n "$$files" ]; then echo "$$files"; exit 1; fi

lint: ## Run go vet
	go vet ./...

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

clean: ## Remove build output
	rm -f plugin.wasm $(PLUGIN).ndp $(PLUGIN).ndp.sha256
