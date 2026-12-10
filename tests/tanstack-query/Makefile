.PHONY: generate test

generate:
	$(MAKE) -C ../.. build
	../../bin/webrpc-gen -schema=service.ridl -target=typescript -client -server -out=./service.gen.ts

test:
	npm ci --no-audit --no-fund
	npm test
