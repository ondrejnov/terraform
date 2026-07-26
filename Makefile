GO ?= go
PROVIDER_DIR := provider-lvm
BINARY := terraform-provider-lvm
VERSION ?= dev

.DEFAULT_GOAL := help

.PHONY: help fmt fmt-check test test-acc vet build docs check clean

help:
	@printf '%s\n' \
		'Usage: make <target>' \
		'' \
		'  fmt        Format Go source files' \
		'  fmt-check  Verify that Go source files are formatted' \
		'  test       Run unit tests' \
		'  test-acc   Run acceptance tests' \
		'  vet        Run go vet' \
		'  build      Build the provider (VERSION=dev by default)' \
		'  docs       Generate provider documentation' \
		'  check      Run formatting checks, tests, vet, and build' \
		'  clean      Remove generated build and test artifacts'

fmt:
	cd $(PROVIDER_DIR) && $(GO) fmt ./...

fmt-check:
	@files="$$(gofmt -l $(PROVIDER_DIR))"; \
	if [ -n "$$files" ]; then \
		printf 'The following files need formatting:\n%s\n' "$$files"; \
		exit 1; \
	fi

test:
	cd $(PROVIDER_DIR) && $(GO) test ./...

test-acc:
	cd $(PROVIDER_DIR) && TF_ACC=1 $(GO) test ./internal/provider -run TestAcc -v

vet:
	cd $(PROVIDER_DIR) && $(GO) vet ./...

build:
	cd $(PROVIDER_DIR) && $(GO) build -trimpath \
		-ldflags "-X main.version=$(VERSION)" \
		-o $(BINARY) .

docs:
	cd $(PROVIDER_DIR) && $(GO) generate .

check: fmt-check test vet build

clean:
	rm -f $(PROVIDER_DIR)/$(BINARY) $(PROVIDER_DIR)/coverage.out
