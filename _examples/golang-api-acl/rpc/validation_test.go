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

func TestPlaceOrderReportsAllViolations(t *testing.T) {
	token, err := MintToken(testSecret, "user-1", "alice@example.com", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	handler, err := New(Options{JWTSecret: testSecret, State: NewState()})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(handler)
	defer srv.Close()
	ctx, err := proto.WithHTTPRequestHeaders(context.Background(), http.Header{"Authorization": {"Bearer " + token}})
	if err != nil {
		t.Fatal(err)
	}
	client := proto.NewStoreClient(srv.URL, srv.Client())

	_, err = client.PlaceOrder(ctx, "", 0)

	var invalid proto.InvalidPayloadError
	if !errors.As(err, &invalid) || invalid.Details == nil {
		t.Fatalf("got %v, want InvalidPayloadError with details", err)
	}
	if invalid.Code != 1005 || invalid.HTTPStatus != http.StatusBadRequest {
		t.Errorf("error = %+v, want code 1005, status 400", invalid.WebrpcError)
	}
	got := map[string]string{}
	for _, v := range invalid.Details.Violations {
		got[v.Field] = v.Code
	}
	if len(got) != 2 || got["productId"] != "required" || got["quantity"] != "out_of_range" {
		t.Errorf("violations = %v, want productId required and quantity out_of_range", got)
	}

	if _, err := client.PlaceOrder(ctx, "prod-1", 2); err != nil {
		t.Errorf("valid order: %v", err)
	}
}
