package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"time"

	"github.com/webrpc/webrpc/_examples/golang-api-acl/rpc"
)

const devJWTSecret = "dev-secret-change-me"

func isLoopbackAddr(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return false
	}
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func loadJWTSecret(addr string, mintOnly bool) string {
	if s := os.Getenv("JWT_SECRET"); s != "" {
		return s
	}
	if !mintOnly {
		if !isLoopbackAddr(addr) {
			log.Fatalf("JWT_SECRET must be set when binding to non-loopback address %q (built-in dev secret is restricted to loopback)", addr)
		}
		log.Println("WARNING: JWT_SECRET is not set; using built-in dev-only secret — do not use in production")
	}
	return devJWTSecret
}

func main() {
	addr := flag.String("addr", "127.0.0.1:4242", "HTTP listen address")
	mintUser := flag.String("token", "", "mint a dev JWT for the given user ID (e.g. user-1 or admin-1) and exit")
	flag.Parse()

	secret := loadJWTSecret(*addr, *mintUser != "")

	if *mintUser != "" {
		u, err := rpc.NewState().GetUser(context.Background(), *mintUser)
		if err != nil {
			log.Fatal(err)
		}
		if u == nil {
			fmt.Fprintf(os.Stderr, "unknown user %q\n", *mintUser)
			os.Exit(1)
		}
		tok, err := rpc.MintToken(secret, u.Id, u.Email, time.Hour)
		if err != nil {
			log.Fatal(err)
		}
		fmt.Println(tok)
		return
	}

	srv, err := rpc.New(rpc.Options{JWTSecret: secret, State: rpc.NewState()})
	if err != nil {
		log.Fatalf("init rpc: %v", err)
	}

	log.Printf("listening on %s", *addr)
	if err := http.ListenAndServe(*addr, srv); err != nil {
		log.Fatal(err)
	}
}
