package main

import (
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/go-chi/jwtauth/v5"

	"github.com/webrpc/webrpc/_examples/golang-acl/proto"
)

const devJWTSecret = "dev-secret-change-me"

func NewRouter(tokenAuth *jwtauth.JWTAuth, state *State) http.Handler {
	r := chi.NewRouter()
	r.Use(middleware.RequestID)
	r.Use(middleware.Logger)
	r.Use(middleware.Recoverer)

	// 1. Parse and verify the Authorization: Bearer token, if present.
	r.Use(jwtauth.Verifier(tokenAuth))
	// 2. Map token claims to a Session (Public/User/Admin); reject bad/expired/banned tokens.
	r.Use(SessionMiddleware(state))
	// 3. Enforce per-method ACL before the webrpc handler runs.
	r.Use(ACLMiddleware)

	r.Handle("/v1/Store/*", proto.NewStoreServer(&StoreRPC{state: state}))
	r.Handle("/v1/Admin/*", proto.NewAdminServer(&AdminRPC{state: state}))
	return r
}

func loadJWTSecret(warn bool) string {
	if s := os.Getenv("JWT_SECRET"); s != "" {
		return s
	}
	if warn {
		log.Println("WARNING: JWT_SECRET is not set; using built-in dev-only secret — do not use in production")
	}
	return devJWTSecret
}

func main() {
	addr := flag.String("addr", "127.0.0.1:4242", "HTTP listen address")
	mintRole := flag.String("token", "", "mint a dev JWT for the given role (user or admin) and exit")
	mintUser := flag.String("user", "", "subject user ID when using -token (defaults to user-1 or admin-1)")
	flag.Parse()

	tokenAuth := jwtauth.New("HS256", []byte(loadJWTSecret(*mintRole == "")), nil)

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
		tok, err := MintToken(tokenAuth, userID, email, *mintRole, time.Hour)
		if err != nil {
			log.Fatal(err)
		}
		fmt.Println(tok)
		return
	}

	if err := ValidateACL(); err != nil {
		log.Fatalf("invalid ACL configuration: %v", err)
	}

	log.Printf("listening on %s", *addr)
	if err := http.ListenAndServe(*addr, NewRouter(tokenAuth, NewState())); err != nil {
		log.Fatal(err)
	}
}
