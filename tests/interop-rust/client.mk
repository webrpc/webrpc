CLIENT_TEST_SCHEMA = ../schema/test.ridl
FILTER_CLIENT_TEST_SCHEMA = awk 'BEGIN { print "\# Code generated from $(CLIENT_TEST_SCHEMA) without its REST service. DO NOT EDIT.\n" } { sub(/[ \t]+$$/, "") } /^service TestApiRest/ {skip = 1; next} skip && /^[a-z]/ {skip = 0} !skip'

generate-client: build
	$(FILTER_CLIENT_TEST_SCHEMA) $(CLIENT_TEST_SCHEMA) > ./test-client.ridl
	webrpc-gen -schema=./test-client.ridl -target=rust -client -out=./src/test_client.gen.rs
	webrpc-gen -schema=./client-files.ridl -target=rust -client -out=./src/client_files.gen.rs
