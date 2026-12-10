# Use webrpc-gen binary from the root of the project.
export PATH = $(shell echo $$PWD/../../bin:$$PATH)

all:
	@awk -F'[ :]' '!/^all:/ && /^([A-z_-]+):/ {print "make " $$1}' Makefile

generate:
	webrpc-gen -schema=service.ridl -target=typescript -client -out=./webapp/src/client.gen.ts
	webrpc-gen -schema=service.ridl -target=typescript -server -out=./webapp/src/server.gen.ts
	webrpc-gen -schema=webapp/tests/bigint.ridl -target=typescript -client -out=./webapp/tests/bigint.gen.ts
	webrpc-gen -schema=webapp/tests/bigint-output.ridl -target=typescript -client -out=./webapp/tests/bigintOutput.gen.ts

run:
	cd webapp && pnpm install && pnpm dev

test:
	cd webapp && pnpm install --frozen-lockfile && pnpm exec tsc --noEmit && pnpm exec vitest run
