.PHONY: build vet test lint fmt check release-notes check-fragments
BIN := bin/buzzsaw

build:
	go build -o $(BIN) ./cmd/buzzsaw

vet:
	go vet ./...

test:
	go test -p 2 ./...

fmt:
	gofmt -s -w .

lint:
	@test -z "$$(gofmt -s -l .)" || (gofmt -s -l . && echo "gofmt needed" && exit 1)
	go vet ./...
	go run ./tools/checkdupl

check-fragments:
	go run ./tools/relnotes -check -drift

release-notes:
	@test -n "$(VERSION)" || (echo "usage: make release-notes VERSION=vX.Y.Z" && exit 2)
	go run ./tools/relnotes -version $(VERSION)

check: build lint test check-fragments
