GO ?= go
PREFIX ?= $(HOME)/.local
BINDIR ?= $(PREFIX)/bin

.PHONY: help install
help:
	@printf '%s\n' 'make install  Build and install kubenav (default: ~/.local/bin)'

install:
	@set -eu; \
	dir="$(BINDIR)"; \
	target="$$dir/kubenav"; \
	mkdir -p "$$dir"; \
	if [ -L "$$target" ] || { [ -e "$$target" ] && [ ! -f "$$target" ]; }; then \
		printf 'Cannot replace non-regular install target: %s\n' "$$target" >&2; \
		exit 1; \
	fi; \
	tmp=$$(mktemp "$$dir/.kubenav.XXXXXXXX"); \
	trap 'rm -f "$$tmp"' 0; \
	trap 'exit 1' HUP INT TERM; \
	GO111MODULE=on CGO_ENABLED=1 "$(GO)" build -mod=readonly -o "$$tmp" ./cmd/kubenav; \
	chmod 0755 "$$tmp"; \
	mv -f "$$tmp" "$$target"; \
	printf 'Installed %s\n' "$$target"
