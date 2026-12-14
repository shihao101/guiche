.PHONY: fmt vet test build check

fmt:
	gofmt -w ./cmd ./internal

vet:
	go vet ./...

test:
	go test -race ./...

build:
	mkdir -p dist
	go build -trimpath -ldflags "-s -w" -o dist/guiche-api ./cmd/guiche-api

check: fmt vet test build
