GO ?= go
BIN ?= bin/localdns

# Pure-Go net resolver; avoids cgo-linked binaries on new macOS + old Go.
export CGO_ENABLED ?= 0

.PHONY: build test vet run clean

build:
	$(GO) build -o $(BIN) ./cmd/localdns

test:
	$(GO) test ./...

vet:
	$(GO) vet ./...

run: build
	./$(BIN) serve

clean:
	rm -rf bin
