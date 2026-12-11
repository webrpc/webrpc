all:
	@awk -F'[ :]' '!/^all:/ && /^([A-z_-]+):/ {print "make " $$1}' Makefile

test:
	cd ../../_examples/tanstack-query/webapp && pnpm install --frozen-lockfile
	cd ../../_examples/webrpc-streaming/webapp && pnpm install --frozen-lockfile
	pnpm install --frozen-lockfile
	pnpm test
