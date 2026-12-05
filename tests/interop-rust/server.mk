SERVER_TEST_SCHEMA = ../schema/test.ridl
FILTER_SERVER_TEST_SCHEMA = awk 'BEGIN { print "\# Code generated from $(SERVER_TEST_SCHEMA) without its REST service. DO NOT EDIT.\n" } { sub(/[ \t]+$$/, "") } /^service TestApiRest/ {skip = 1; next} skip && /^[a-z]/ {skip = 0} !skip'

generate-server:
	$(FILTER_SERVER_TEST_SCHEMA) $(SERVER_TEST_SCHEMA) > ./test-server.ridl
	webrpc-gen -schema=./test-server.ridl -target=rust -server -out=./src/test_server.gen.rs
	webrpc-gen -schema=./server-rpc.ridl -target=rust -server -out=./src/server_rpc.gen.rs
	webrpc-gen -schema=./server-files.ridl -target=rust -server -out=./src/server_files.gen.rs
	webrpc-gen -schema=./server-files.ridl -target=rust -client -reqwest=false -out=./src/server_files_client.gen.rs
	webrpc-gen -schema=./files-types.ridl -target=rust -out=./src/files_types.gen.rs
