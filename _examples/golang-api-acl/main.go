package main

import (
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
	mintRole := flag.String("token", "", "mint a dev JWT for the given role (user or admin) and exit")
	mintUser := flag.String("user", "", "subject user ID when using -token (defaults to user-1 or admin-1)")
	flag.Parse()

	secret := loadJWTSecret(*addr, *mintRole != "")

	if *mintRole != "" {
		userID := *mintUser
		email := "alice@example.com"
		switch *mintRole {
		case "user":
			if userID == "" {
				userID = "user-1"
			}
		case "admin":
			if userID == "" {
				userID = "admin-1"
			}
			email = "admin@example.com"
		default:
			fmt.Fprintf(os.Stderr, "unsupported -token role %q (expected user or admin)\n", *mintRole)
			os.Exit(1)
		}
		tok, err := rpc.MintToken(secret, userID, email, time.Hour)
		if err != nil {
			log.Fatal(err)
		}
		fmt.Println(tok)
		return
	}

	srv, err := rpc.New(secret, rpc.NewState())
	if err != nil {
		log.Fatalf("init rpc: %v", err)
	}

	log.Printf("listening on %s", *addr)
	if err := http.ListenAndServe(*addr, srv); err != nil {
		log.Fatal(err)
	}
}
