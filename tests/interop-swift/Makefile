# Use webrpc-gen binary from the root of the project.
export PATH = $(shell echo $$PWD/../../bin:$$PATH)

.PHONY: all build generate test

all:
	@awk -F'[ :]' '!/^all:/ && /^([A-z_-]+):/ {print "make " $$1}' Makefile

build:
	make -C ../../ build

generate: build
	webrpc-gen -schema=../schema/test.ridl -target=swift -client -out=./Sources/InteropTest/test.gen.swift

# End-to-end interoperability tests of the Swift client generator (requires Swift 6).
test:
	./test.sh
