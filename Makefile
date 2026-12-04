.PHONY: build test verify release-dist

VERSION ?= dev
DIST_DIR ?= dist

build:
	go build ./cmd/openeverest-mcp

test:
	go test ./...

verify:
	go test -race ./...
	go vet ./...

release-dist:
	./hack/release-dist.sh "$(VERSION)" "$(DIST_DIR)"
