.PHONY: build test verify

build:
	go build -trimpath -o bin/syncshell-tui ./cmd/syncshell-tui

test:
	go test ./...

verify:
	scripts/verify.sh
