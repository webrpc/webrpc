# Use webrpc-gen binary from the root of the project.
export PATH = $(shell echo $$PWD/../../bin:$$PATH)

.PHONY: all build generate test

all:
	@awk -F'[ :]' '!/^all:/ && /^([A-z_-]+):/ {print "make " $$1}' Makefile

build:
	make -C ../../ build

generate: build
	webrpc-gen -schema=../schema/test.ridl -target=kotlin -client -okhttpTransport -out=./src/main/kotlin/test.gen.kt

# End-to-end test of the Kotlin client against the Go REST server (requires go and JDK 17+ with gradle).
test:
	./test.sh
