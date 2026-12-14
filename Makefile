.PHONY: fmt fmt-check vet test build migrate python-test web-install web-typecheck web-build check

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
	go build -trimpath -ldflags "-s -w" -o dist/guiche-migrate ./cmd/guiche-migrate
	go build -trimpath -ldflags "-s -w" -o dist/guiche-admin ./cmd/guiche-admin
	go build -trimpath -ldflags "-s -w" -o dist/guiche-worker ./cmd/guiche-worker
	go build -trimpath -ldflags "-s -w" -o dist/guiche-executor ./cmd/guiche-executor

migrate:
	@test -n "$GQ_DATABASE_URL" || (echo "GQ_DATABASE_URL is required"; exit 1)
	go run ./cmd/guiche-migrate

python-test:
	cd python && PYTHONPATH=. python -m unittest discover -s tests -v

web-install:
	cd web && npm install --no-audit --no-fund

web-typecheck:
	cd web && npm run typecheck

web-build:
	cd web && npm run build

check: fmt-check vet test python-test web-typecheck web-build


.PHONY: build-worker
build-worker:
	mkdir -p dist
	go build -trimpath -ldflags "-s -w" -o dist/guiche-worker ./cmd/guiche-worker
