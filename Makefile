export PATH = $(shell echo $$PWD/bin:$$PATH)

# Version stamped into the binaries. Falls back to a dev version in
# checkouts with no git tags (e.g. fork PR checkouts in CI).
VERSION ?= $(shell git describe --tags 2>/dev/null || echo v0.0.0-dev)

all:
	@echo "****************************************"
	@echo "**              webrpc                **"
	@echo "****************************************"
	@echo "make <cmd>"
	@echo ""
	@echo "commands:"
	@awk -F'[ :]' '/^#+/ {comment=$$0; gsub(/^#+[ ]*/, "", comment)} !/^(_|all:)/ && /^([A-Za-z_-]+):/ && !seen[$$1]++ {printf "  %-24s %s\n", $$1, (comment ? "- " comment : ""); comment=""} !/^#+/ {comment=""}' Makefile

# Build webrpc-gen
build:
	CGO_ENABLED=0 go build -ldflags="-s -w -X github.com/webrpc/webrpc.VERSION=$(VERSION)" -o ./bin/webrpc-gen ./cmd/webrpc-gen

# Build webrpc-test
build-test:
	CGO_ENABLED=0 go build -ldflags="-s -w -X github.com/webrpc/webrpc.VERSION=$(VERSION)" -o ./bin/webrpc-test ./cmd/webrpc-test

# Install webrpc-gen and webrpc-test binaries locally
install:
	CGO_ENABLED=0 go install -ldflags="-s -w -X github.com/webrpc/webrpc.VERSION=$(VERSION)" ./cmd/webrpc-gen
	CGO_ENABLED=0 go install -ldflags="-s -w -X github.com/webrpc/webrpc.VERSION=$(VERSION)" ./cmd/webrpc-test

clean:
	rm -rf ./bin

# Regenerate examples and tests using the embedded templates (see gen/ folder)
generate: build
	go generate -v -x ./...
	for i in _examples/*; do echo $$i; make -C $$i generate || exit 1; done
	make -C tests/interop-web generate
	make -C tests/tanstack-query generate
	make -C tests/interop-csharp generate
	make -C tests/interop-python generate
	make -C tests/interop-rust generate
	# Replace webrpc version in all generated files to avoid git conflicts.
	git grep -l "$(VERSION)" | xargs perl -i -pe "s/\@$(VERSION)//g"
	# Also drop stamps from an older build, which the VERSION strip above misses.
	files=$$(git grep -l "webrpc-gen@" -- '*.gen.*'); [ -z "$$files" ] || perl -i -pe 's/(webrpc-gen)\@\S+/$$1/g' $$files
	perl -i -ne "print unless /$(VERSION)/" tests/schema/test.debug.gen.txt

# Upgrade Go dependencies
dep-upgrade-all:
	go get -u go@1.25 ./...

# Run git diff and fail on any local changes
diff:
	git diff --color --ignore-all-space --ignore-blank-lines --exit-code

# Run all tests
test: test-go test-sonic test-examples test-interoperability test-interop test-tanstack

# Test generated TypeScript client helpers against TanStack Query
test-tanstack:
	$(MAKE) -C tests/tanstack-query test

# Run headless Chromium smoke tests against the webapp examples (not part of make test)
.PHONY: test-smoke
test-smoke:
	$(MAKE) -C tests/browser-smoke test

# Run Go tests
test-go: generate
	go test -v ./...

# Run sonic wire-format tests (separate Go module, keeps sonic out of the root go.mod)
test-sonic:
	cd tests/sonic && go test ./...

# Run example tests (separate Go modules, skipped by ./..., and the streaming webapp's tests; requires node and pnpm)
test-examples:
	make -C _examples/webrpc-streaming test
	cd _examples/webrpc-streaming/webapp && pnpm install --frozen-lockfile && pnpm exec tsc --noEmit && pnpm exec vitest run
	cd _examples/hello-webrpc/webapp && pnpm install --frozen-lockfile && pnpm exec tsc --noEmit && pnpm exec parcel build --no-cache --dist-dir "$$(mktemp -d)" index.html
	make -C _examples/tanstack-query test
	cd _examples/golang-basics && go test ./...
	make -C _examples/node-js test
	cd _examples/golang-api-acl && go test ./...

# Run interoperability test suite
test-interoperability: build-test
	echo "Running interoperability test suite"; \
		./bin/webrpc-test -server -port=9988 -timeout=2s & \
		until nc -z localhost 9988; do sleep 0.1; done; \
		./bin/webrpc-test -client -url=http://localhost:9988; \
		wait

# Run TypeScript/JavaScript and C# <-> Go interoperability tests (requires node and the .NET SDK)
test-interop:
	make -C tests/interop-web test
	make -C tests/interop-csharp test

# Update ridl golden examples
update-ridl-test-golden-examples:
	cd ./schema/ridl && go test -update=./_example/example1-golden.json
	cd ./schema/ridl && go test -update=./_example/example2-golden.json
