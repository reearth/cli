.PHONY: build test lint golden reference snapshot

build:
	go build -o bin/reearth ./cmd/reearth

test:
	go test ./...

golden:
	go test ./cmd/reearth -run TestCommandSurface -update

# The site at cli.reearth.io, in _site/: docs/ and the command reference of
# this checkout. Open _site/index.html, or serve it with
# `python3 -m http.server -d _site`.
reference:
	rm -rf _site && mkdir _site && cp -R docs/. _site/
	go test ./cmd/reearth -run '^TestCommandReference$$' -count=1 -reference=$(CURDIR)/_site/index.html

lint:
	golangci-lint run ./...

snapshot:
	goreleaser release --snapshot --clean --skip=publish,sign
