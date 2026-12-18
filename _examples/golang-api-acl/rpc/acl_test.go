package rpc

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/jwtauth/v5"

	"github.com/webrpc/webrpc/_examples/golang-api-acl/proto"
)

const testSecret = "test-jwt-secret"

func TestACLVerify(t *testing.T) {
	if err := rpcMethodACL.Verify(proto.WebRPCServices); err != nil {
		t.Fatalf("rpcMethodACL.Verify() failed: %v", err)
	}
}

func TestACLMatrix(t *testing.T) {
	userToken, err := MintToken(testSecret, "user-1", "alice@example.com", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	adminToken, err := MintToken(testSecret, "admin-1", "admin@example.com", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	expiredToken, err := MintToken(testSecret, "user-1", "alice@example.com", -time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	badSigToken, err := MintToken("wrong-secret", "user-1", "alice@example.com", time.Hour)
	if err != nil {
		t.Fatal(err)
	}

	handler, err := New(testSecret, NewState())
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(handler)
	defer srv.Close()

	type caller struct {
		name       string
		authHeader string
	}
	callers := []caller{
		{name: "no_token", authHeader: ""},
		{name: "user", authHeader: "Bearer " + userToken},
		{name: "admin", authHeader: "Bearer " + adminToken},
		{name: "expired", authHeader: "Bearer " + expiredToken},
		{name: "bad_signature", authHeader: "Bearer " + badSigToken},
		{name: "empty_bearer", authHeader: "Bearer "},
	}

	type methodCase struct {
		path   string
		body   string
		expect map[string]int
	}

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
				"empty_bearer":  http.StatusUnauthorized,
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
				"empty_bearer":  http.StatusUnauthorized,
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
				"empty_bearer":  http.StatusUnauthorized,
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
				"empty_bearer":  http.StatusUnauthorized,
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
				"empty_bearer":  http.StatusUnauthorized,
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
				"empty_bearer":  http.StatusUnauthorized,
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
				"empty_bearer":  http.StatusUnauthorized,
			},
		},
	}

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
				if c.authHeader != "" {
					req.Header.Set("Authorization", c.authHeader)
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

				if wantStatus == http.StatusUnauthorized {
					if got := resp.Header.Get("WWW-Authenticate"); got != "Bearer" {
						t.Fatalf("WWW-Authenticate = %q, want %q", got, "Bearer")
					}
				}

				if wantStatus == http.StatusUnauthorized || wantStatus == http.StatusForbidden {
					var rpcErr proto.WebrpcError
					if err := json.NewDecoder(resp.Body).Decode(&rpcErr); err != nil {
						t.Fatalf("decode error body: %v", err)
					}
					wantCode := proto.ErrUnauthorized.Code
					switch {
					case wantStatus == http.StatusForbidden:
						wantCode = proto.ErrPermissionDenied.Code
					case c.name == "expired":
						wantCode = proto.ErrSessionExpired.Code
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
	userToken, err := MintToken(testSecret, "user-1", "alice@example.com", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	adminToken, err := MintToken(testSecret, "admin-1", "admin@example.com", time.Hour)
	if err != nil {
		t.Fatal(err)
	}

	handler, err := New(testSecret, NewState())
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(handler)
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

	// User cannot read another user's orders (fine-grained handler check -> 403).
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

func TestBannedUserTokenRejected(t *testing.T) {
	userToken, err := MintToken(testSecret, "user-1", "alice@example.com", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	adminToken, err := MintToken(testSecret, "admin-1", "admin@example.com", time.Hour)
	if err != nil {
		t.Fatal(err)
	}

	handler, err := New(testSecret, NewState())
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(handler)
	defer srv.Close()

	storeClient := proto.NewStoreClient(srv.URL, srv.Client())
	adminClient := proto.NewAdminClient(srv.URL, srv.Client())

	userCtx, err := proto.WithHTTPRequestHeaders(context.Background(), http.Header{
		"Authorization": {"Bearer " + userToken},
	})
	if err != nil {
		t.Fatal(err)
	}
	adminCtx, err := proto.WithHTTPRequestHeaders(context.Background(), http.Header{
		"Authorization": {"Bearer " + adminToken},
	})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := storeClient.GetProfile(userCtx); err != nil {
		t.Fatalf("GetProfile before ban: %v", err)
	}

	banned, err := adminClient.BanUser(adminCtx, "user-1")
	if err != nil {
		t.Fatalf("BanUser: %v", err)
	}
	if !banned.Banned {
		t.Fatalf("expected user-1 to be banned")
	}

	// Pre-existing valid token is rejected immediately via the user-store lookup.
	if _, err := storeClient.GetProfile(userCtx); !errors.Is(err, proto.ErrPermissionDenied) {
		t.Fatalf("GetProfile after ban: got %v, want ErrPermissionDenied", err)
	}
	if err := storeClient.Ping(userCtx); !errors.Is(err, proto.ErrPermissionDenied) {
		t.Fatalf("Ping after ban: got %v, want ErrPermissionDenied", err)
	}
}

func TestForgedAdminClaimIgnored(t *testing.T) {
	// Sign a token for regular user "user-1" that claims role="admin".
	tokenAuth := jwtauth.New("HS256", []byte(testSecret), nil)
	now := time.Now().UTC()
	_, forgedToken, err := tokenAuth.Encode(map[string]any{
		"sub":   "user-1",
		"email": "alice@example.com",
		"role":  "admin",
		"iat":   now.Unix(),
		"exp":   now.Add(time.Hour).Unix(),
	})
	if err != nil {
		t.Fatal(err)
	}

	handler, err := New(testSecret, NewState())
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(handler)
	defer srv.Close()

	adminClient := proto.NewAdminClient(srv.URL, srv.Client())
	ctx, err := proto.WithHTTPRequestHeaders(context.Background(), http.Header{
		"Authorization": {"Bearer " + forgedToken},
	})
	if err != nil {
		t.Fatal(err)
	}

	// Session must derive role from UserStore ("user"), not the JWT claim ("admin").
	if _, err := adminClient.ListUsers(ctx); !errors.Is(err, proto.ErrPermissionDenied) {
		t.Fatalf("Admin.ListUsers with forged admin claim: got %v, want ErrPermissionDenied", err)
	}
}

type failingUserStore struct{ err error }

func (f failingUserStore) GetUser(_ context.Context, _ string) (*proto.User, error) {
	return nil, f.err
}

func TestUserStoreErrorDoesNotLeakCause(t *testing.T) {
	userToken, err := MintToken(testSecret, "user-1", "alice@example.com", time.Hour)
	if err != nil {
		t.Fatal(err)
	}

	opts := AuthOptions{
		JWTSecret: testSecret,
		UserStore: failingUserStore{err: errors.New("db password=secret connection refused")},
	}
	srv := httptest.NewServer((&RPC{}).routes(opts))
	defer srv.Close()

	req, err := http.NewRequest(http.MethodPost, srv.URL+"/v1/Store/GetProfile", bytes.NewBufferString(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+userToken)

	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500 (body: %s)", resp.StatusCode, body)
	}
	if strings.Contains(string(body), "secret") || strings.Contains(string(body), "connection refused") {
		t.Fatalf("response body leaked internal store error: %s", body)
	}
	var rpcErr proto.WebrpcError
	if err := json.Unmarshal(body, &rpcErr); err != nil {
		t.Fatalf("decode error body: %v", err)
	}
	if rpcErr.Code != proto.ErrWebrpcInternalError.Code {
		t.Fatalf("error code = %d (%s), want %d", rpcErr.Code, rpcErr.Name, proto.ErrWebrpcInternalError.Code)
	}
}

func TestSessionRequiresUserStore(t *testing.T) {
	defer func() {
		if r := recover(); r == nil {
			t.Fatal("expected Session with nil UserStore to panic")
		}
	}()
	Session(AuthOptions{JWTSecret: testSecret})
}

// The middlewares fail closed: a rejected request never reaches the next handler.
func TestRejectedRequestNeverReachesPlainHandler(t *testing.T) {
	badSigToken, err := MintToken("wrong-secret", "user-1", "alice@example.com", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	bannedState := NewState()
	bannedState.users["user-2"].Banned = true
	bannedToken, err := MintToken(testSecret, "user-2", "bob@example.com", time.Hour)
	if err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name       string
		token      string
		state      *State
		wantStatus int
		wantCode   int
	}{
		{"bad_signature", badSigToken, NewState(), http.StatusUnauthorized, proto.ErrUnauthorized.Code},
		{"banned", bannedToken, bannedState, http.StatusForbidden, proto.ErrPermissionDenied.Code},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			opts := AuthOptions{JWTSecret: testSecret, UserStore: tc.state}
			var reached bool
			plain := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { reached = true })

			req := httptest.NewRequest(http.MethodPost, "/v1/Store/Ping", nil)
			req.Header.Set("Authorization", "Bearer "+tc.token)
			rec := httptest.NewRecorder()
			VerifyToken(opts)(Session(opts)(plain)).ServeHTTP(rec, req)

			if reached {
				t.Fatal("rejected request reached the next handler")
			}
			if rec.Code != tc.wantStatus {
				t.Errorf("status = %d, want %d", rec.Code, tc.wantStatus)
			}
			var rpcErr proto.WebrpcError
			if err := json.Unmarshal(rec.Body.Bytes(), &rpcErr); err != nil {
				t.Fatalf("decode error body: %v", err)
			}
			if rpcErr.Code != tc.wantCode {
				t.Errorf("error code = %d, want %d", rpcErr.Code, tc.wantCode)
			}
			if tc.wantStatus == http.StatusUnauthorized && rec.Header().Get("WWW-Authenticate") != "Bearer" {
				t.Error("401 without WWW-Authenticate: Bearer")
			}
		})
	}
}

func TestRejectedAccountDoesNotLeakReason(t *testing.T) {
	handler, err := New(testSecret, NewState())
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(handler)
	defer srv.Close()

	adminToken, err := MintToken(testSecret, "admin-1", "admin@example.com", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	adminCtx, err := proto.WithHTTPRequestHeaders(context.Background(), http.Header{"Authorization": {"Bearer " + adminToken}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := proto.NewAdminClient(srv.URL, srv.Client()).BanUser(adminCtx, "user-1"); err != nil {
		t.Fatal(err)
	}

	for _, sub := range []string{"user-1", "ghost-9"} {
		token, err := MintToken(testSecret, sub, "x@example.com", time.Hour)
		if err != nil {
			t.Fatal(err)
		}
		req, err := http.NewRequest(http.MethodPost, srv.URL+"/v1/Store/GetProfile", bytes.NewBufferString(`{}`))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+token)
		resp, err := srv.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil {
			t.Fatal(err)
		}
		var raw map[string]any
		if err := json.Unmarshal(body, &raw); err != nil {
			t.Fatal(err)
		}
		if _, ok := raw["cause"]; ok {
			t.Fatalf("%s: body carries a cause: %s", sub, body)
		}
		if strings.Contains(string(body), sub) {
			t.Fatalf("%s: body names the account: %s", sub, body)
		}
	}
}

func TestAccessControlFailsClosedWithoutSession(t *testing.T) {
	r := httptest.NewRequest(http.MethodPost, "/v1/Store/Ping", nil)
	if err := AccessControl(rpcMethodACL, r); !errors.Is(err, proto.ErrUnauthorized) {
		t.Fatalf("got %v, want ErrUnauthorized", err)
	}
}
