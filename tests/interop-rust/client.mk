generate-client: build
	webrpc-gen -schema=../schema/test.ridl -target=rust -client -out=./src/test_client.gen.rs
	webrpc-gen -schema=./client-files.ridl -target=rust -client -out=./src/client_files.gen.rs
	webrpc-gen -schema=./client-rest.ridl -target=rust -client -out=./src/client_rest.gen.rs
	webrpc-gen -schema=../schema/stream.ridl -target=rust -client -out=./src/stream_client.gen.rs
