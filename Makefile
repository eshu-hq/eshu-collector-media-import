# Local CI parity for github.com/eshu-hq/eshu-collector-media-import.
GO ?= go
GOLANGCI_LINT_VERSION ?= v2.13.0

export CGO_ENABLED := 0

.PHONY: build test race vet lint tidy-check boundary conformance pre-push

build:
	$(GO) build ./...

test:
	$(GO) test -count=1 ./...

race:
	CGO_ENABLED=1 $(GO) test -race -count=1 ./...

vet:
	$(GO) vet ./...

lint:
	$(GO) run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_LINT_VERSION) run ./...

tidy-check:
	$(GO) mod tidy -diff

boundary:
	$(GO) test -count=1 -run 'TestNoCoreModuleImports|TestGAEshuPins|TestNoDatabaseDriverImports|TestDirectoryCap40NonTestGoFiles|TestFileCap500Lines' .

conformance:
	$(GO) test ./... -run TestProducerFixtureConformance -count=1

pre-push: vet lint tidy-check boundary conformance build test
