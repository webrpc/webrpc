# Use webrpc-gen binary from the root of the project.
export PATH = $(shell echo $$PWD/../../bin:$$PATH)

# The virtualenv from `make venv`, if present, otherwise python3 on the PATH.
PYTHON ?= $(if $(wildcard .venv/bin/python),.venv/bin/python,python3)

.PHONY: all build generate venv test

all:
	@awk -F'[ :]' '!/^all:/ && /^([A-z_-]+):/ {print "make " $$1}' Makefile

build:
	make -C ../../ build

# test.ridl is the TestApi schema without the file methods and the REST
# service, which the Python generator doesn't support.
TEST_SCHEMA = ../schema/test.ridl
FILTER_TEST_SCHEMA = awk 'BEGIN { print "\# Code generated from $(TEST_SCHEMA) without its file methods and REST service. DO NOT EDIT.\n" } /^service TestApiRest/ {skip = 1; next} skip && /^[a-z]/ {skip = 0} !skip && !/^  - (UploadFile|UploadFiles|DownloadFile|EchoFile)\(/'

generate: build
	webrpc-gen -schema=./example.ridl -target=python -client -server -out=./example.gen.py
	$(FILTER_TEST_SCHEMA) $(TEST_SCHEMA) > ./test.ridl
	webrpc-gen -schema=./test.ridl -target=python -client -server -out=./test.gen.py
	webrpc-gen -schema=./wire.ridl -target=python -client -server -out=./wire.gen.py
	webrpc-gen -schema=../schema/pathcase.ridl -target=python -client -server -out=./pathcase.gen.py

# Create ./.venv with the test dependencies (requirements-dev.txt).
venv:
	python3 -m venv .venv
	.venv/bin/pip install --quiet -r requirements-dev.txt

# End-to-end tests of the Python generator (requires Python 3.13+ and requirements-dev.txt).
test: build
	PYTHON=$(PYTHON) ./test.sh
