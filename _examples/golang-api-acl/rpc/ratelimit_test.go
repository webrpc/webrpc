package rpc

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/webrpc/webrpc/_examples/golang-api-acl/proto"
)

func postJSON(t *testing.T, url, authHeader string) *http.Response {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, url, bytes.NewBufferString("{}"))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	if authHeader != "" {
		req.Header.Set("Authorization", authHeader)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { resp.Body.Close() })
	return resp
}

func TestRateLimitHeaders(t *testing.T) {
	handler, err := New(testSecret, NewState(), WithRateLimit(5, time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(handler)
	defer srv.Close()

	resp := postJSON(t, srv.URL+"/v1/Store/ListProducts", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	if got := resp.Header.Get("RateLimit-Limit"); got != "5" {
		t.Errorf("RateLimit-Limit = %q, want 5", got)
	}
	if got := resp.Header.Get("RateLimit-Remaining"); got != "4" {
		t.Errorf("RateLimit-Remaining = %q, want 4", got)
	}
	if got := resp.Header.Get("RateLimit-Reset"); got == "" {
		t.Error("RateLimit-Reset is missing")
	}
	if got := resp.Header.Get("Retry-After"); got != "" {
		t.Errorf("Retry-After = %q on an allowed request, want none", got)
	}
}

func TestRateLimitExceeded(t *testing.T) {
	handler, err := New(testSecret, NewState(), WithRateLimit(2, time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(handler)
	defer srv.Close()

	storeClient := proto.NewStoreClient(srv.URL, srv.Client())
	for i := 0; i < 2; i++ {
		if _, err := storeClient.ListProducts(context.Background()); err != nil {
			t.Fatalf("call %d within limit: %v", i+1, err)
		}
	}

	_, err = storeClient.ListProducts(context.Background())
	if !errors.Is(err, proto.ErrRateLimited) {
		t.Fatalf("call over limit: got %v, want ErrRateLimited", err)
	}
	var rpcErr proto.WebrpcError
	if !errors.As(err, &rpcErr) {
		t.Fatalf("errors.As(WebrpcError) failed for %v", err)
	}
	if rpcErr.RateLimit == nil || rpcErr.RateLimit.RetryAfter == nil || *rpcErr.RateLimit.RetryAfter <= 0 {
		t.Fatalf("rateLimit.retryAfter not set in error body: %+v", rpcErr.RateLimit)
	}
	if rpcErr.RequestID == "" {
		t.Error("requestId not set in error body")
	}

	resp := postJSON(t, srv.URL+"/v1/Store/ListProducts", "")
	if resp.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("raw status = %d, want 429", resp.StatusCode)
	}
	if got := resp.Header.Get("Retry-After"); got == "" || got == "0" {
		t.Errorf("Retry-After = %q, want a positive value", got)
	}
}

func TestRateLimitAuthErrorCarriesRateLimit(t *testing.T) {
	handler, err := New(testSecret, NewState())
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(handler)
	defer srv.Close()

	resp := postJSON(t, srv.URL+"/v1/Store/GetProfile", "Bearer not-a-jwt")
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", resp.StatusCode)
	}
	var body proto.WebrpcError
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if body.RateLimit == nil || body.RateLimit.Limit != defaultRateLimit {
		t.Errorf("rateLimit = %+v, want limit %d", body.RateLimit, defaultRateLimit)
	}
	if body.RequestID == "" {
		t.Error("requestId missing from 401 body")
	}
}

func TestRateLimitCountsRejectedRequests(t *testing.T) {
	handler, err := New(testSecret, NewState(), WithRateLimit(2, time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(handler)
	defer srv.Close()

	for i := 0; i < 2; i++ {
		if resp := postJSON(t, srv.URL+"/v1/Store/GetProfile", "Bearer not-a-jwt"); resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("call %d: status = %d, want 401", i+1, resp.StatusCode)
		}
	}

	resp := postJSON(t, srv.URL+"/v1/Store/GetProfile", "Bearer not-a-jwt")
	if resp.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("call over limit: status = %d, want 429", resp.StatusCode)
	}
	var body proto.WebrpcError
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if body.Code != proto.ErrRateLimited.Code || body.RequestID == "" {
		t.Errorf("body = %+v, want RateLimited with a requestId", body)
	}
}

func TestRateLimitCountsUnroutedRequests(t *testing.T) {
	handler, err := New(testSecret, NewState(), WithRateLimit(1, time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(handler)
	defer srv.Close()

	if resp := postJSON(t, srv.URL+"/v1/Nope/Missing", ""); resp.StatusCode != http.StatusNotFound {
		t.Fatalf("unrouted status = %d, want 404", resp.StatusCode)
	}
	if resp := postJSON(t, srv.URL+"/v1/Nope/Missing", ""); resp.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("second unrouted status = %d, want 429", resp.StatusCode)
	}
}

func TestRateLimitKeyedBySubject(t *testing.T) {
	handler, err := New(testSecret, NewState(), WithRateLimit(1, time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(handler)
	defer srv.Close()

	bearer := func(userID string) string {
		tok, err := MintToken(testSecret, userID, userID+"@example.com", time.Hour)
		if err != nil {
			t.Fatal(err)
		}
		return "Bearer " + tok
	}

	// Same IP, different subjects: each gets its own window.
	for _, want := range []struct {
		user   string
		status int
	}{{"user-1", 200}, {"user-2", 200}, {"user-1", 429}} {
		if resp := postJSON(t, srv.URL+"/v1/Store/GetProfile", bearer(want.user)); resp.StatusCode != want.status {
			t.Fatalf("%s: status = %d, want %d", want.user, resp.StatusCode, want.status)
		}
	}
}
