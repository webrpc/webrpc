# Use webrpc-gen binary from the root of the project.
export PATH = $(shell echo $$PWD/../../bin:$$PATH)

PYTHON ?= python3

all:
	@awk -F'[ :]' '!/^all:/ && /^([A-z_-]+):/ {print "make " $$1}' Makefile

build:
	make -C ../../ build

format:
	go run github.com/webrpc/ridlfmt@v0.4.0 -w example.ridl

generate: build
	webrpc-gen -schema=example.ridl -target=python -client -server -out=./example_gen.py

# Needs requirements.txt installed: pip install -r requirements.txt
test:
	$(PYTHON) -m ruff check .
	$(PYTHON) -m unittest -v
