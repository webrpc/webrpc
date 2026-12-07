# Use webrpc-gen binary from the root of the project.
export PATH = $(shell echo $$PWD/../../bin:$$PATH)

all:
	@awk -F'[ :]' '!/^all:/ && /^([A-z_-]+):/ {print "make " $$1}' Makefile

build:
	make -C ../../ build

generate: build
	webrpc-gen -schema=./proto/api.ridl -target=golang -pkg=proto -server -client -out=./proto/api.gen.go

run:
	go run .

test:
	go test -v -race ./...
