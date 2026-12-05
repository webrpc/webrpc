# Use webrpc-gen binary from the root of the project.
export PATH = $(shell echo $$PWD/../../bin:$$PATH)

export CLIPPY_FLAGS ?= -D warnings

.PHONY: all build generate generate-wire generate-server generate-client test

all:
	@awk -F'[ :]' '!/^all:/ && /^([A-z_-]+):/ {print "make " $$1}' Makefile

build:
	make -C ../../ build

generate: build generate-wire generate-server generate-client

generate-wire: build
	webrpc-gen -schema=./wire.ridl -target=rust -out=./src/wire.gen.rs
	webrpc-gen -schema=./bigcode.json -target=rust -out=./src/bigcode.gen.rs

test: build
	./test.sh

include server.mk
include client.mk
