// Command stream is a thin wrapper around tests/stream for the Rust interop suite.
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"

	"github.com/webrpc/webrpc/tests/stream"
)

func main() {
	port := flag.Int("port", 9999, "listen port (0 for ephemeral)")
	addrFile := flag.String("addr-file", "", "write bound host:port to this file after listen succeeds")
	isClient := flag.Bool("client", false, "run as client")
	url := flag.String("url", "", "server URL in client mode")
	flag.Parse()

	if *isClient {
		if *url == "" {
			fmt.Fprintln(os.Stderr, "-url is required with -client")
			os.Exit(1)
		}
		if err := stream.RunTests(context.Background(), *url); err != nil {
			fmt.Fprintf(os.Stderr, "FAIL: %v\n", err)
			os.Exit(1)
		}
		fmt.Println("GO STREAM CLIENT OK")
		return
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
	log.Printf("serving Stream at http://%s", bound)
	if err := http.Serve(ln, stream.NewStreamServer(&stream.Impl{})); err != nil {
		log.Fatal(err)
	}
}
