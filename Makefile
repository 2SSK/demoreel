.PHONY: build fmt lint test test-integration test-browser check cover

build:
	go build -trimpath -ldflags "-s -w" -o bin/demoreel ./cmd/demoreel

fmt:
	gofmt -w ./cmd ./internal

lint:
	@test -z "$$(gofmt -l ./cmd ./internal)" || (gofmt -l ./cmd ./internal; exit 1)
	golangci-lint run ./...

test:
	go test -race -coverprofile=coverage.out ./...

test-integration:
	go test -race -tags integration ./...

test-browser:
	go test -race -tags browser ./internal/browser/...

cover: test
	go tool cover -func=coverage.out | tail -1

check: lint test
