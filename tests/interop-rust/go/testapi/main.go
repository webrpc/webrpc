// Command testapi serves the exported TestApi RPC or REST handlers from
// github.com/webrpc/webrpc/tests/server, binding an ephemeral port (-port=0)
// and publishing its bound host:port via -addr-file only after net.Listen succeeds.
package main

import (
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"

	"github.com/webrpc/webrpc/tests/server"
)

func main() {
	port := flag.Int("port", 0, "listen port (0 for ephemeral)")
	addrFile := flag.String("addr-file", "", "write bound host:port to this file after listen succeeds")
	rest := flag.Bool("rest", false, "serve TestApiRest instead of TestApi")
	flag.Parse()

	var handler http.Handler = server.NewTestApiServer(&server.TestServer{})
	kind := "TestApi"
	if *rest {
		handler = server.NewTestApiRestServer(server.NewTestRESTServer())
		kind = "TestApiRest"
	}

	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", *port))
	if err != nil {
		log.Fatal(err)
	}
	bound := ln.Addr().String()
	if *addrFile != "" {
		tmp := *addrFile + ".tmp"
		if err := os.WriteFile(tmp, []byte(bound+"\n"), 0600); err != nil {
			log.Fatal(err)
		}
		if err := os.Rename(tmp, *addrFile); err != nil {
			log.Fatal(err)
		}
	}
	log.Printf("serving %s at http://%s", kind, bound)
	if err := http.Serve(ln, handler); err != nil {
		log.Fatal(err)
	}
}
