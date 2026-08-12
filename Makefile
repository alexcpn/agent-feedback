.PHONY: build test run

GOCACHE ?= /tmp/af-go-cache

build:
	GOCACHE=$(GOCACHE) go build -buildvcs=false ./cmd/af-control

test:
	GOCACHE=$(GOCACHE) go test ./...

run:
	GOCACHE=$(GOCACHE) go run -buildvcs=false ./cmd/af-control
