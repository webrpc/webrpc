generate-server:
	webrpc-gen -schema=../schema/test.ridl -target=rust -server -out=./src/test_server.gen.rs
	webrpc-gen -schema=./server-rpc.ridl -target=rust -server -out=./src/server_rpc.gen.rs
	webrpc-gen -schema=./server-files.ridl -target=rust -server -out=./src/server_files.gen.rs
	webrpc-gen -schema=./server-files.ridl -target=rust -client -reqwest=false -out=./src/server_files_client.gen.rs
	webrpc-gen -schema=./files-types.ridl -target=rust -out=./src/files_types.gen.rs
	webrpc-gen -schema=./server-rest.ridl -target=rust -server -out=./src/server_rest.gen.rs
	webrpc-gen -schema=./server-rest.ridl -target=rust -client -reqwest=false -out=./src/server_rest_client.gen.rs
	webrpc-gen -schema=../schema/stream.ridl -target=rust -server -out=./src/stream_server.gen.rs
