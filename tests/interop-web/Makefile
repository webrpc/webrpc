# Use webrpc-gen binary from the root of the project.
export PATH = $(shell echo $$PWD/../../bin:$$PATH)

RIDL = ../../_examples/golang-basics/example.ridl
REST_RIDL = ../schema/test.ridl

all:
	@awk -F'[ :]' '!/^all:/ && /^([A-z_-]+):/ {print "make " $$1}' Makefile

build:
	make -C ../../ build

build-test:
	make -C ../../ build-test

generate: build
	webrpc-gen -schema=$(RIDL) -target=typescript -client -service=Example -out=./client.gen.ts
	webrpc-gen -schema=$(RIDL) -target=typescript -server -service=Example -out=./server.gen.ts
	webrpc-gen -schema=$(RIDL) -target=javascript -client -service=Example -out=./client.gen.mjs
	webrpc-gen -schema=$(RIDL) -target=javascript -server -service=Example -out=./server.gen.mjs
	webrpc-gen -schema=./succinct-input.json -target=typescript -client -server -out=./succinctInput.gen.ts
	webrpc-gen -schema=./succinct-input.json -target=javascript -client -server -out=./succinctInput.gen.mjs
	webrpc-gen -schema=./validate.ridl -target=typescript -server -out=./validate.gen.ts
	webrpc-gen -schema=./ts-names.ridl -target=typescript -client -server -out=./tsNames.gen.ts
	webrpc-gen -schema=./upload-names.ridl -target=typescript -client -out=./uploadNames.gen.ts
	webrpc-gen -schema=./http.ridl -target=typescript -server -out=./http.gen.ts
	webrpc-gen -schema=./validate.ridl -target=javascript -server -out=./validate.gen.mjs
	webrpc-gen -schema=./jsserver.ridl -target=javascript -client -server -out=./jsserver.gen.mjs
	webrpc-gen -schema=./validate.ridl -target=golang -client -pkg=main -out=./validateclient/client.gen.go
	webrpc-gen -schema=./validate-aliases.ridl -target=typescript -client -server -out=./validateAliases.gen.ts
	webrpc-gen -schema=./bigint.ridl -target=typescript -client -out=./bigintClient.gen.ts
	webrpc-gen -schema=./bigint.ridl -target=typescript -server -out=./bigintServer.gen.ts
	webrpc-gen -schema=./error-bigint.ridl -target=typescript -client -out=./errorBigintClient.gen.ts
	webrpc-gen -schema=./error-bigint.ridl -target=typescript -server -out=./errorBigintServer.gen.ts
	webrpc-gen -schema=./bigint.ridl -target=javascript -client -out=./bigintClient.gen.mjs
	webrpc-gen -schema=./bigint.ridl -target=javascript -server -out=./bigintServer.gen.mjs
	webrpc-gen -schema=$(REST_RIDL) -target=typescript -client -service=TestApiRest -out=./restClient.gen.ts
	webrpc-gen -schema=$(REST_RIDL) -target=typescript -server -service=TestApiRest -out=./restServer.gen.ts
	webrpc-gen -schema=./rest-params.ridl -target=typescript -client -service=ParamRest -out=./paramRestClient.gen.ts
	webrpc-gen -schema=./rest-params.ridl -target=typescript -server -service=ParamRest -out=./paramRestServer.gen.ts
	webrpc-gen -schema=../schema/pathcase.ridl -target=typescript -client -out=./pathcaseClient.gen.ts
	webrpc-gen -schema=../schema/pathcase.ridl -target=typescript -server -out=./pathcaseServer.gen.ts
	webrpc-gen -schema=../schema/pathcase.ridl -target=javascript -client -out=./pathcaseClient.gen.mjs
	webrpc-gen -schema=../schema/pathcase.ridl -target=javascript -server -out=./pathcaseServer.gen.mjs
	webrpc-gen -schema=../schema/pathcase_rest.ridl -target=typescript -server -out=./pathcaseRestServer.gen.ts
	webrpc-gen -schema=../schema/stream.ridl -target=typescript -client -out=./streamClient.gen.ts
	webrpc-gen -schema=../schema/stream.ridl -target=typescript -server -out=./streamServer.gen.ts
	webrpc-gen -schema=$(REST_RIDL) -target=javascript -server -service=TestApiRest -out=./restServer.gen.mjs
	webrpc-gen -schema=./rest-params.ridl -target=javascript -server -service=ParamRest -out=./paramRestServer.gen.mjs
	webrpc-gen -schema=../schema/stream.ridl -target=javascript -server -out=./streamServer.gen.mjs
	webrpc-gen -schema=./succinct.json -target=typescript -client -server -out=./succinct.gen.ts
	webrpc-gen -schema=./succinct.json -target=javascript -client -out=./succinct.gen.mjs
	webrpc-gen -schema=$(REST_RIDL) -target=javascript -client -service=TestApiRest -out=./restClient.gen.mjs
	webrpc-gen -schema=./rest-params.ridl -target=javascript -client -service=ParamRest -out=./paramRestClient.gen.mjs
	webrpc-gen -schema=../schema/stream.ridl -target=javascript -client -out=./streamClient.gen.mjs
	webrpc-gen -schema=./keys.ridl -target=typescript -client -server -out=./keys.gen.ts
	webrpc-gen -schema=./succinctOnly.ridl -target=typescript -client -out=./succinctOnly.gen.ts
	webrpc-gen -schema=./keys.ridl -target=javascript -client -server -out=./keys.gen.mjs

# End-to-end interoperability tests of the file upload/download wire contract
# between the Go and TypeScript/JavaScript generators.
test: build-test
	npm install --no-audit --no-fund --no-package-lock --include=optional
	npm test
	@set -eu; out=$$(mktemp -d); trap 'rm -rf "$$out"' EXIT; \
	  ./node_modules/.bin/tsc --project tsconfig.names.json --outDir "$$out"; \
	  node "$$out/ts-names-test.js"
