all:
	@awk -F'[ :]' '!/^all:/ && /^([A-z_-]+):/ {print "make " $$1}' Makefile

generate:
	webrpc-gen -schema=service.ridl -target=javascript -server -out=./server.gen.mjs
	webrpc-gen -schema=service.ridl -target=javascript -client -out=./client.gen.mjs

run-server:
	node server.mjs

run-client:
	node client.mjs

test:
	node test.mjs
