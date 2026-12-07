package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-chi/jwtauth/v5"

	"github.com/webrpc/webrpc/_examples/golang-acl/proto"
)

func TestACLCompleteness(t *testing.T) {
	if err := ValidateACL(); err != nil {
		t.Fatalf("ValidateACL() failed: %v", err)
	}
}

func TestACLMatrix(t *testing.T) {
	tokenAuth := jwtauth.New("HS256", []byte(devJWTSecret), nil)
	wrongAuth := jwtauth.New("HS256", []byte("wrong-secret"), nil)

	userToken, err := MintToken(tokenAuth, "user-1", "alice@example.com", "user", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	adminToken, err := MintToken(tokenAuth, "admin-1", "admin@example.com", "admin", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	expiredToken, err := MintToken(tokenAuth, "user-1", "alice@example.com", "user", -time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	badSigToken, err := MintToken(wrongAuth, "user-1", "alice@example.com", "user", time.Hour)
	if err != nil {
		t.Fatal(err)
	}

	srv := httptest.NewServer(NewRouter(tokenAuth, NewState()))
	defer srv.Close()

	type caller struct {
		name  string
		token string
	}
	callers := []caller{
		{name: "no_token", token: ""},
		{name: "user", token: userToken},
		{name: "admin", token: adminToken},
		{name: "expired", token: expiredToken},
		{name: "bad_signature", token: badSigToken},
	}

	type methodCase struct {
		path   string
		body   string
		expect map[string]int
	}

	// Every method in Store and Admin × {no_token, user, admin, expired, bad_signature}.
	// Expired and bad-signature tokens are always rejected with 401 (never downgraded to public).
	methods := []methodCase{
		{
			path: "/v1/Store/Ping",
			body: `{}`,
			expect: map[string]int{
				"no_token":      http.StatusOK,
				"user":          http.StatusOK,
				"admin":         http.StatusOK,
				"expired":       http.StatusUnauthorized,
				"bad_signature": http.StatusUnauthorized,
			},
		},
		{
			path: "/v1/Store/ListProducts",
			body: `{}`,
			expect: map[string]int{
				"no_token":      http.StatusOK,
				"user":          http.StatusOK,
				"admin":         http.StatusOK,
				"expired":       http.StatusUnauthorized,
				"bad_signature": http.StatusUnauthorized,
			},
		},
		{
			path: "/v1/Store/GetProfile",
			body: `{}`,
			expect: map[string]int{
				"no_token":      http.StatusUnauthorized,
				"user":          http.StatusOK,
				"admin":         http.StatusOK,
				"expired":       http.StatusUnauthorized,
				"bad_signature": http.StatusUnauthorized,
			},
		},
		{
			path: "/v1/Store/PlaceOrder",
			body: `{"productId":"prod-1","quantity":1}`,
			expect: map[string]int{
				"no_token":      http.StatusUnauthorized,
				"user":          http.StatusOK,
				"admin":         http.StatusForbidden,
				"expired":       http.StatusUnauthorized,
				"bad_signature": http.StatusUnauthorized,
			},
		},
		{
			path: "/v1/Store/ListOrders",
			body: `{"userId":"user-1"}`,
			expect: map[string]int{
				"no_token":      http.StatusUnauthorized,
				"user":          http.StatusOK,
				"admin":         http.StatusOK,
				"expired":       http.StatusUnauthorized,
				"bad_signature": http.StatusUnauthorized,
			},
		},
		{
			path: "/v1/Admin/ListUsers",
			body: `{}`,
			expect: map[string]int{
				"no_token":      http.StatusUnauthorized,
				"user":          http.StatusForbidden,
				"admin":         http.StatusOK,
				"expired":       http.StatusUnauthorized,
				"bad_signature": http.StatusUnauthorized,
			},
		},
		{
			path: "/v1/Admin/BanUser",
			body: `{"userId":"user-2"}`,
			expect: map[string]int{
				"no_token":      http.StatusUnauthorized,
				"user":          http.StatusForbidden,
				"admin":         http.StatusOK,
				"expired":       http.StatusUnauthorized,
				"bad_signature": http.StatusUnauthorized,
			},
		},
	}

	// Ensure the test table itself covers every method in proto.WebrpcMethods().
	covered := map[string]bool{}
	for _, mc := range methods {
		covered[mc.path] = true
	}
	for path := range proto.WebrpcMethods() {
		if !covered[path] {
			t.Fatalf("TestACLMatrix is missing method %s", path)
		}
	}

	for _, mc := range methods {
		for _, c := range callers {
			t.Run(mc.path+"/"+c.name, func(t *testing.T) {
				req, err := http.NewRequest(http.MethodPost, srv.URL+mc.path, bytes.NewBufferString(mc.body))
				if err != nil {
					t.Fatal(err)
				}
				req.Header.Set("Content-Type", "application/json")
				if c.token != "" {
					req.Header.Set("Authorization", "Bearer "+c.token)
				}

				resp, err := srv.Client().Do(req)
				if err != nil {
					t.Fatal(err)
				}
				defer resp.Body.Close()

				wantStatus := mc.expect[c.name]
				if resp.StatusCode != wantStatus {
					t.Fatalf("status = %d, want %d", resp.StatusCode, wantStatus)
				}

				if wantStatus == http.StatusUnauthorized || wantStatus == http.StatusForbidden {
					var rpcErr proto.WebRPCError
					if err := json.NewDecoder(resp.Body).Decode(&rpcErr); err != nil {
						t.Fatalf("decode error body: %v", err)
					}
					wantCode := proto.ErrUnauthorized.Code
					if wantStatus == http.StatusForbidden {
						wantCode = proto.ErrPermissionDenied.Code
					}
					if rpcErr.Code != wantCode {
						t.Fatalf("error code = %d (%s), want %d", rpcErr.Code, rpcErr.Name, wantCode)
					}
				}
			})
		}
	}
}

func TestFineGrainedListOrders(t *testing.T) {
	tokenAuth := jwtauth.New("HS256", []byte(devJWTSecret), nil)
	userToken, err := MintToken(tokenAuth, "user-1", "alice@example.com", "user", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	adminToken, err := MintToken(tokenAuth, "admin-1", "admin@example.com", "admin", time.Hour)
	if err != nil {
		t.Fatal(err)
	}

	srv := httptest.NewServer(NewRouter(tokenAuth, NewState()))
	defer srv.Close()

	storeClient := proto.NewStoreClient(srv.URL, srv.Client())

	userCtx, err := proto.WithHTTPRequestHeaders(context.Background(), http.Header{
		"Authorization": {"Bearer " + userToken},
	})
	if err != nil {
		t.Fatal(err)
	}

	// User can read their own orders.
	orders, err := storeClient.ListOrders(userCtx, "user-1")
	if err != nil {
		t.Fatalf("user listing own orders: %v", err)
	}
	if len(orders) != 1 || orders[0].UserId != "user-1" {
		t.Fatalf("unexpected own orders: %+v", orders)
	}

	// User cannot read another user's orders (fine-grained handler check -> 403 PermissionDenied).
	_, err = storeClient.ListOrders(userCtx, "user-2")
	if !errors.Is(err, proto.ErrPermissionDenied) {
		t.Fatalf("user listing other user's orders: got %v, want ErrPermissionDenied", err)
	}

	// Admin can read any user's orders.
	adminCtx, err := proto.WithHTTPRequestHeaders(context.Background(), http.Header{
		"Authorization": {"Bearer " + adminToken},
	})
	if err != nil {
		t.Fatal(err)
	}
	orders, err = storeClient.ListOrders(adminCtx, "user-2")
	if err != nil {
		t.Fatalf("admin listing user-2 orders: %v", err)
	}
	if len(orders) != 1 || orders[0].UserId != "user-2" {
		t.Fatalf("unexpected admin orders: %+v", orders)
	}
}
