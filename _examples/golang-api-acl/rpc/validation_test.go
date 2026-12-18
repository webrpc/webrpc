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

	_, err = client.PlaceOrder(ctx, proto.PlaceOrderRequest{ProductId: "", Quantity: 0})

	var rpcErr proto.WebrpcError
	var details proto.InvalidPayloadDetails
	if !errors.As(err, &rpcErr) || !errors.As(err, &details) {
		t.Fatalf("got %v, want WebrpcError with InvalidPayloadDetails", err)
	}
	if rpcErr.Code != 1005 || rpcErr.HTTPStatus != http.StatusBadRequest {
		t.Errorf("error = %+v, want code 1005, status 400", rpcErr)
	}
	got := map[string]string{}
	for _, v := range details.Violations {
		got[v.Field] = v.Code
	}
	if len(got) != 2 || got["productId"] != "required" || got["quantity"] != "out_of_range" {
		t.Errorf("violations = %v, want productId required and quantity out_of_range", got)
	}

	if _, err := client.PlaceOrder(ctx, proto.PlaceOrderRequest{ProductId: "prod-1", Quantity: 2}); err != nil {
		t.Errorf("valid order: %v", err)
	}
}
