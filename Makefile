VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo "dev")
COMMIT  ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo "none")
DATE    ?= $(shell date -u +"%Y-%m-%dT%H:%M:%SZ")

MODULE   = github.com/dreamorosi/mog
LDFLAGS  = -s -w \
	-X $(MODULE)/internal/cmd.Version=$(VERSION) \
	-X $(MODULE)/internal/cmd.Commit=$(COMMIT) \
	-X $(MODULE)/internal/cmd.Date=$(DATE)

BINARY   = ./bin/mog

# Storage namespace of `make build` output. A development binary keeps its own
# config directory and credential-store entries, so it never touches the
# tokens of an installed mog. `make install` always builds with the release
# namespace, mog.
NAMESPACE ?= mog-dev

.PHONY: build sign test lint install clean version

build:
	go build -ldflags '$(LDFLAGS) -X $(MODULE)/internal/config.Namespace=$(NAMESPACE)' \
		-o $(BINARY) ./cmd/mog

# Sign bin/mog with MOG_CODESIGN_IDENTITY so macOS keeps its Keychain grant
# across rebuilds (macOS only). See docs/development.md.
sign:
	scripts/macos-dev-sign.sh $(BINARY)

test:
	go test -race -count=1 ./...

lint:
	golangci-lint run ./...

install:
	go build -ldflags '$(LDFLAGS)' -o $(shell go env GOPATH)/bin/mog ./cmd/mog

clean:
	rm -rf ./bin

version:
	@echo "Version: $(VERSION)"
	@echo "Commit:  $(COMMIT)"
	@echo "Date:    $(DATE)"
