# Use webrpc-gen binary from the root of the project.
export PATH = $(shell echo $$PWD/../../bin:$$PATH)

CLIPPY_FLAGS ?= -D warnings

all:
	@awk -F'[ :]' '!/^all:/ && /^([A-z_-]+):/ {print "make " $$1}' Makefile

build:
	make -C ../../ build

format:
	go run github.com/webrpc/ridlfmt -w example.ridl

generate: build
	webrpc-gen -schema=example.ridl -target=rust -client -server -service=Example -out=./src/example.gen.rs

run:
	cargo run --locked

test:
	cargo fmt --check
	cargo clippy --locked --all-targets -- $(CLIPPY_FLAGS)
	cargo test --locked
