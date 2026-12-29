VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
COMMIT ?= $(shell git rev-parse --verify -q HEAD 2>/dev/null || echo unknown)
ARCHES ?= amd64 arm64
IMAGE ?= pavilion

LDFLAGS = -s -w -X main.version=$(VERSION)
GO_BUILD = CGO_ENABLED=0 go build -trimpath -ldflags '$(LDFLAGS)'
# The root pattern ./... would also match Go files inside web/node_modules.
GO_PACKAGES = ./server/... ./cli/...
INTEROP_DIR = $(CURDIR)/bin/interop
RELEASE_DIR = bin/release

.PHONY: all web server cli build test test-go test-web lint vectors release docker clean

all: web build

build: server cli

web/node_modules/.installed: web/package.json web/bun.lock web/bunfig.toml
	cd web && bun install --frozen-lockfile
	touch $@

web: web/node_modules/.installed
	cd web && bun run build

server:
	$(GO_BUILD) -o bin/pavilion-server ./server/cmd/pavilion

cli:
	$(GO_BUILD) -o bin/pavilion ./cli/cmd/pavilion

test: test-go test-web

test-go:
	go test -race $(GO_PACKAGES)

test-web: web/node_modules/.installed
	cd web && bun run test

lint: web/node_modules/.installed
	@files=$$(gofmt -l server cli); test -z "$$files" || { echo "gofmt needed:"; echo "$$files"; exit 1; }
	go vet $(GO_PACKAGES)
	cd web && bun run typecheck && bun run lint

vectors: web/node_modules/.installed
	rm -rf $(INTEROP_DIR) && mkdir -p $(INTEROP_DIR)
	go test ./cli/internal/crypto -count=1
	go test ./cli/internal/crypto -run TestInteropWrite -count=1 -interop-out=$(INTEROP_DIR)/go.json
	cd web && PAVILION_INTEROP_IN=$(INTEROP_DIR)/go.json PAVILION_INTEROP_OUT=$(INTEROP_DIR)/ts.json bunx vitest run src/services/crypto
	go test ./cli/internal/crypto -run TestInteropOpen -count=1 -interop-in=$(INTEROP_DIR)/ts.json

release: web
	rm -rf $(RELEASE_DIR) && mkdir -p $(RELEASE_DIR)
	set -e; for arch in $(ARCHES); do \
		for item in pavilion-server:server pavilion:cli; do \
			name=$${item%%:*}; dir=$(RELEASE_DIR)/$${name}_$(VERSION)_linux_$$arch; \
			mkdir -p $$dir; \
			GOOS=linux GOARCH=$$arch $(GO_BUILD) -o $$dir/$$name ./$${item##*:}/cmd/pavilion; \
			cp README.md CHANGELOG.md $$dir/; \
			if [ $$name = pavilion-server ]; then cp docs/installation/pavilion.service docs/installation/config.example.json $$dir/; fi; \
			tar -C $(RELEASE_DIR) --sort=name --owner=0 --group=0 --numeric-owner --mtime=@$${SOURCE_DATE_EPOCH:-0} -cf - $${dir##*/} | gzip -9n > $$dir.tar.gz; \
			rm -r $$dir; \
		done; \
	done
	cd $(RELEASE_DIR) && sha256sum *.tar.gz > SHA256SUMS

docker:
	docker build -f deployments/docker/Dockerfile --build-arg VERSION=$(VERSION) --build-arg COMMIT=$(COMMIT) -t $(IMAGE):$(VERSION) .

clean:
	rm -rf bin
