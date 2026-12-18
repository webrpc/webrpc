# Use webrpc-gen binary from the root of the project.
export PATH = $(shell echo $$PWD/../../bin:$$PATH)

.PHONY: all build generate test

all:
	@awk -F'[ :]' '!/^all:/ && /^([A-z_-]+):/ {print "make " $$1}' Makefile

build:
	make -C ../../ build

generate: build
	webrpc-gen -schema=../schema/test.ridl -target=dart -client -service=TestApiRest -out=./lib/rest.gen.dart

# End-to-end interoperability tests of the Dart client generator (requires the Dart SDK).
test:
	./test.sh
