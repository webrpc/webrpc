.PHONY: generate test

generate:
	$(MAKE) -C ../.. build
	../../bin/webrpc-gen -schema=service.ridl -target=typescript -client -server -out=./service.gen.ts
	../../bin/webrpc-gen -schema=catalog.ridl -target=javascript -client -out=./catalog.gen.mjs

test:
	npm ci --no-audit --no-fund
	npm test
