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

func TestPlaceOrderReturnsAllViolations(t *testing.T) {
	token, err := MintToken(testSecret, "user-1", "alice@example.com", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	handler, err := New(testSecret, NewState())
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

	tests := []struct {
		name string
		req  proto.PlaceOrderRequest
		want map[string]string // field -> code
	}{
		{"both_invalid", proto.PlaceOrderRequest{ProductId: "", Quantity: 0}, map[string]string{"productId": "required", "quantity": "out_of_range"}},
		{"too_long", proto.PlaceOrderRequest{ProductId: "prod-" + string(bytes.Repeat([]byte("1"), 40)), Quantity: 1}, map[string]string{"productId": "too_long"}},
		{"invalid_format", proto.PlaceOrderRequest{ProductId: "coffee", Quantity: 1}, map[string]string{"productId": "invalid_format"}},
		{"quantity_too_high", proto.PlaceOrderRequest{ProductId: "prod-1", Quantity: 1000}, map[string]string{"quantity": "out_of_range"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := client.PlaceOrder(ctx, tc.req)
			if !errors.Is(err, proto.ErrInvalidPayload) {
				t.Fatalf("got %v, want ErrInvalidPayload", err)
			}

			var details proto.InvalidPayloadDetails
			if !errors.As(err, &details) {
				t.Fatalf("errors.As(InvalidPayloadDetails) failed for %v", err)
			}
			got := map[string]string{}
			for _, v := range details.Violations {
				if v.Field == nil || v.Message == "" {
					t.Fatalf("violation without field or message: %+v", v)
				}
				got[*v.Field] = v.Code
			}
			if len(got) != len(tc.want) || len(details.Violations) != len(tc.want) {
				t.Fatalf("violations = %v, want %v", got, tc.want)
			}
			for field, code := range tc.want {
				if got[field] != code {
					t.Errorf("violation %s = %q, want %q", field, got[field], code)
				}
			}

			var rpcErr proto.WebrpcError
			if !errors.As(err, &rpcErr) || rpcErr.RequestID == "" {
				t.Errorf("requestId missing from the error: %+v", rpcErr)
			}
		})
	}

	t.Run("valid_order_passes", func(t *testing.T) {
		if _, err := client.PlaceOrder(ctx, proto.PlaceOrderRequest{ProductId: "prod-1", Quantity: 2}); err != nil {
			t.Fatalf("valid order: %v", err)
		}
	})
}

func TestInvalidPayloadWireBody(t *testing.T) {
	token, err := MintToken(testSecret, "user-1", "alice@example.com", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	handler, err := New(testSecret, NewState())
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(handler)
	defer srv.Close()

	req, err := http.NewRequest(http.MethodPost, srv.URL+"/v1/Store/PlaceOrder", bytes.NewBufferString(`{"productId":"","quantity":0}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", resp.StatusCode)
	}
	var body map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if body["error"] != "InvalidPayload" || body["requestId"] == "" || body["requestId"] == nil {
		t.Errorf("body = %v, want InvalidPayload with a requestId", body)
	}
	details, _ := body["details"].(map[string]any)
	violations, _ := details["violations"].([]any)
	if len(violations) != 2 {
		t.Fatalf("details.violations = %v, want 2 entries", details["violations"])
	}
	first, _ := violations[0].(map[string]any)
	if first["field"] != "productId" || first["code"] != "required" {
		t.Errorf("first violation = %v", first)
	}
	if _, ok := body["rateLimit"]; !ok {
		t.Error("rateLimit missing from the 400 body")
	}
}
