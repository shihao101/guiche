.PHONY: fmt fmt-check vet test build python-test web-install web-typecheck web-build check

fmt:
	gofmt -w ./cmd ./internal

fmt-check:
	@test -z "$$(gofmt -l ./cmd ./internal)" || (gofmt -l ./cmd ./internal; exit 1)

vet:
	go vet ./...

test:
	go test -race ./...

build:
	mkdir -p dist
	go build -trimpath -ldflags "-s -w" -o dist/guiche-api ./cmd/guiche-api

python-test:
	cd python && PYTHONPATH=. python -m unittest discover -s tests -v

web-install:
	cd web && npm install --no-audit --no-fund

web-typecheck:
	cd web && npm run typecheck

web-build:
	cd web && npm run build

check: fmt-check vet test python-test web-typecheck web-build
