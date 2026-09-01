# terraform-provider-mattermost
BINARY  := terraform-provider-mattermost
VERSION ?= dev
GOBIN   := $(shell go env GOPATH)/bin

.PHONY: default
default: check

## check: the full gate — format, vet, lint, test.
.PHONY: check
check: fmt vet lint test

## build: compile the provider binary.
.PHONY: build
build:
	go build -ldflags "-X main.version=$(VERSION)" -o $(BINARY) .

## install: build into the Go bin directory.
.PHONY: install
install:
	go install -ldflags "-X main.version=$(VERSION)" .

## fmt: apply gofmt and goimports.
.PHONY: fmt
fmt:
	gofmt -w -s ./internal .
	@command -v $(GOBIN)/goimports >/dev/null && $(GOBIN)/goimports -w ./internal . || true

## vet: run go vet.
.PHONY: vet
vet:
	go vet ./...

## lint: run golangci-lint with every linter enabled.
.PHONY: lint
lint:
	$(GOBIN)/golangci-lint run ./...

## test: unit tests with the race detector. Needs no credentials.
.PHONY: test
test:
	go test -race -count=1 ./...

## cover: unit tests with a coverage report.
.PHONY: cover
cover:
	go test -count=1 -coverprofile=coverage.out ./...
	go tool cover -func=coverage.out | tail -1

## testacc: acceptance tests against a real Mattermost server.
## Reads credentials from .env; see that file for what is needed.
.PHONY: testacc
testacc:
	set -a; . ./.env; set +a; TF_ACC=1 go test -count=1 -timeout 60m -v ./internal/provider/

## clean-sandbox: remove everything the acceptance suite has left on the server.
## An ordinary `make testacc` run does this for itself; this is for tidying up
## after a run that was interrupted.
.PHONY: clean-sandbox
clean-sandbox:
	set -a; . ./.env; set +a; TF_ACC=1 go test -count=1 -v \
		-run TestSweepLeftovers ./internal/provider/

## coverage-api: check the provider against the documented API surface.
.PHONY: coverage-api
coverage-api:
	python3 internal/apispec/coverage.py

## docs: regenerate the registry documentation.
.PHONY: docs
docs:
	$(GOBIN)/tfplugindocs generate --provider-name mattermost

## tools: install the development tools this Makefile expects.
.PHONY: tools
tools:
	go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@latest
	go install github.com/hashicorp/terraform-plugin-docs/cmd/tfplugindocs@latest
	go install golang.org/x/tools/cmd/goimports@latest

## help: list the targets.
.PHONY: help
help:
	@grep -E '^## ' $(MAKEFILE_LIST) | sed 's/## //'
