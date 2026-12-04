.PHONY: build test verify

build:
	go build ./cmd/openeverest-mcp

test:
	go test ./...

verify:
	go test ./...
	go vet ./...
