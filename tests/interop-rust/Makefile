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
	webrpc-gen -schema=./wire.ridl -target=rust -client -server -out=./src/wire.gen.rs
	webrpc-gen -schema=./naming.ridl -target=rust -client -server -out=./src/naming.gen.rs
	webrpc-gen -schema=./bigcode.json -target=rust -out=./src/bigcode.gen.rs
	webrpc-gen -schema=./argmeta.json -target=rust -client -server -out=./src/argmeta.gen.rs
	webrpc-gen -schema=./argmeta-rest.json -target=rust -client -server -reqwest=false -out=./src/argmeta_rest.gen.rs
	webrpc-gen -schema=./wire.ridl -target=golang -pkg=main -server -client -out=./go/wire/wire.gen.go
	webrpc-gen -schema=./argmeta.json -target=golang -pkg=argmeta -server -client -out=./go/wire/argmeta/argmeta.gen.go
	webrpc-gen -schema=./stream.ridl -target=golang -pkg=main -server -client -out=./go/stream/stream.gen.go
	webrpc-gen -schema=../schema/test.ridl -target=rust -client -server -out=./src/combined.gen.rs
	webrpc-gen -schema=./files.ridl -target=rust -client -server -out=./src/files.gen.rs
	webrpc-gen -schema=./files.ridl -target=golang -pkg=main -server -client -out=./go/files/files.gen.go
	webrpc-gen -schema=./server-files.ridl -target=rust -client -server -out=./src/files_shapes.gen.rs
	webrpc-gen -schema=./stream.ridl -target=rust -client -server -out=./src/stream.gen.rs
	webrpc-gen -schema=./dr2-file-shapes.json -target=rust -client -server -out=./src/dr2_file_shapes.gen.rs
	webrpc-gen -schema=./dr2-stream-shapes.json -target=rust -client -server -out=./src/dr2_stream_shapes.gen.rs
	webrpc-gen -schema=./enum-maps.ridl -target=rust -client -server -reqwest=false -out=./src/enum_maps.gen.rs
	webrpc-gen -schema=./enum-map-shapes.json -target=rust -client -server -reqwest=false -out=./src/enum_map_shapes.gen.rs
	webrpc-gen -schema=./wire.ridl -target=rust -out=./crates/types-only/src/wire.gen.rs
	webrpc-gen -schema=./wire.ridl -target=rust -server -out=./crates/server-only/src/wire.gen.rs
	webrpc-gen -schema=./wire.ridl -target=rust -server -tower=false -out=./crates/server-no-tower/src/wire.gen.rs
	webrpc-gen -schema=./wire.ridl -target=rust -client -reqwest=false -out=./crates/client-custom/src/wire.gen.rs
	webrpc-gen -schema=../schema/pathcase.ridl -target=rust -client -server -out=./src/pathcase.gen.rs
	webrpc-gen -schema=../schema/pathcase_rest.ridl -target=rust -client -server -out=./src/pathcase_rest.gen.rs

test: build
	./test.sh

include server.mk
include client.mk
