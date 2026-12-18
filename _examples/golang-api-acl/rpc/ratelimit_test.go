package rpc

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/webrpc/webrpc/_examples/golang-api-acl/proto"
)

func TestRateLimitedErrorDetails(t *testing.T) {
	handler, err := New(testSecret, NewState(), WithRateLimit(2, time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(handler)
	defer srv.Close()
	client := proto.NewStoreClient(srv.URL, srv.Client())

	for i := 0; i < 2; i++ {
		if _, err := client.ListProducts(context.Background(), proto.ListProductsRequest{}); err != nil {
			t.Fatalf("call %d within limit: %v", i+1, err)
		}
	}
	_, err = client.ListProducts(context.Background(), proto.ListProductsRequest{})

	var rpcErr proto.WebrpcError
	var details proto.RateLimitedDetails
	if !errors.As(err, &rpcErr) || !errors.As(err, &details) {
		t.Fatalf("got %v, want WebrpcError with RateLimitedDetails", err)
	}
	if rpcErr.Code != 1004 || rpcErr.HTTPStatus != http.StatusTooManyRequests || rpcErr.RequestID == "" {
		t.Errorf("error = %+v, want code 1004, status 429, requestId set", rpcErr)
	}
	if details.Limit != 2 || details.Remaining != 0 || details.RetryAfter < 0 || details.RetryAfter > 60 {
		t.Errorf("details = %+v, want limit 2, remaining 0, retryAfter in [0, 60]", details)
	}
}

// Middleware errors bypass the generated server, so requestId is added by onError.
func TestMiddlewareErrorCarriesRequestID(t *testing.T) {
	handler, err := New(testSecret, NewState())
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(handler)
	defer srv.Close()

	ctx, err := proto.WithHTTPRequestHeaders(context.Background(), http.Header{"Authorization": {"Bearer not-a-jwt"}})
	if err != nil {
		t.Fatal(err)
	}
	_, err = proto.NewStoreClient(srv.URL, srv.Client()).GetProfile(ctx, proto.GetProfileRequest{})

	var rpcErr proto.WebrpcError
	if !errors.As(err, &rpcErr) || rpcErr.HTTPStatus != http.StatusUnauthorized || rpcErr.RequestID == "" {
		t.Errorf("got %v, want 401 WebrpcError with requestId", err)
	}
}
