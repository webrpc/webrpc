package rpc

import (
	"context"
	"fmt"
	"regexp"
	"sync"

	"github.com/webrpc/webrpc/_examples/golang-api-acl/proto"
)

// State holds in-memory sample data and implements UserStore.
type State struct {
	mu       sync.RWMutex
	products []*proto.Product
	users    map[string]*proto.User
	orders   []*proto.Order
}

func NewState() *State {
	return &State{
		products: []*proto.Product{
			{Id: "prod-1", Name: "Coffee Beans", PriceCents: 1800},
			{Id: "prod-2", Name: "Ceramic Mug", PriceCents: 2400},
		},
		users: map[string]*proto.User{
			"user-1":  {Id: "user-1", Email: "alice@example.com", Role: "user"},
			"user-2":  {Id: "user-2", Email: "bob@example.com", Role: "user"},
			"admin-1": {Id: "admin-1", Email: "admin@example.com", Role: "admin"},
		},
		orders: []*proto.Order{
			{Id: "ord-1", UserId: "user-1", ProductId: "prod-1", Quantity: 2},
			{Id: "ord-2", UserId: "user-2", ProductId: "prod-2", Quantity: 1},
		},
	}
}

// GetUser implements UserStore for Session middleware.
func (st *State) GetUser(_ context.Context, userID string) (*proto.User, error) {
	st.mu.RLock()
	defer st.mu.RUnlock()

	u, ok := st.users[userID]
	if !ok {
		return nil, nil
	}
	cp := *u
	return &cp, nil
}

func (s *RPC) Ping(_ context.Context, _ proto.PingRequest) (*proto.PingResponse, error) {
	return &proto.PingResponse{}, nil
}

func (s *RPC) ListProducts(_ context.Context, _ proto.ListProductsRequest) (*proto.ListProductsResponse, error) {
	s.state.mu.RLock()
	defer s.state.mu.RUnlock()

	out := make([]*proto.Product, len(s.state.products))
	copy(out, s.state.products)
	return &proto.ListProductsResponse{Products: out}, nil
}

func (s *RPC) GetProfile(ctx context.Context, _ proto.GetProfileRequest) (*proto.GetProfileResponse, error) {
	u, ok := GetUser(ctx)
	if !ok {
		return nil, proto.ErrUnauthorized
	}
	cp := *u
	return &proto.GetProfileResponse{User: &cp}, nil
}

func (s *RPC) PlaceOrder(ctx context.Context, req proto.PlaceOrderRequest) (*proto.PlaceOrderResponse, error) {
	u, ok := GetUser(ctx)
	if !ok {
		return nil, proto.ErrUnauthorized
	}
	if vs := validatePlaceOrder(req); len(vs) > 0 {
		return nil, proto.ErrInvalidPayload.WithDetails(proto.InvalidPayloadDetails{Violations: vs})
	}
	productID, quantity := req.ProductId, req.Quantity

	s.state.mu.Lock()
	defer s.state.mu.Unlock()

	var found bool
	for _, p := range s.state.products {
		if p.Id == productID {
			found = true
			break
		}
	}
	if !found {
		return nil, proto.ErrNotFound.WithCausef("product %q not found", productID)
	}

	ord := &proto.Order{
		Id:        fmt.Sprintf("ord-%d", len(s.state.orders)+1),
		UserId:    u.Id,
		ProductId: productID,
		Quantity:  quantity,
	}
	s.state.orders = append(s.state.orders, ord)
	cp := *ord
	return &proto.PlaceOrderResponse{Order: &cp}, nil
}

// ListOrders enforces a fine-grained ownership check using the session from ctx:
// regular users may only read their own orders, while admins may read anyone's.
func (s *RPC) ListOrders(ctx context.Context, req proto.ListOrdersRequest) (*proto.ListOrdersResponse, error) {
	userID := req.UserId
	sessionType, _ := GetSessionType(ctx)
	u, _ := GetUser(ctx)
	if sessionType != SessionType_Admin && (u == nil || u.Id != userID) {
		return nil, proto.ErrPermissionDenied.WithCausef("cannot list orders for user %q", userID)
	}

	s.state.mu.RLock()
	defer s.state.mu.RUnlock()

	out := []*proto.Order{}
	for _, ord := range s.state.orders {
		if ord.UserId == userID {
			cp := *ord
			out = append(out, &cp)
		}
	}
	return &proto.ListOrdersResponse{Orders: out}, nil
}

const (
	maxProductIDLen = 32
	maxQuantity     = 100
)

var productIDFormat = regexp.MustCompile(`^prod-[0-9]+$`)

// validatePlaceOrder returns every violation at once, so a client can fix them in one round trip.
func validatePlaceOrder(req proto.PlaceOrderRequest) []*proto.FieldViolation {
	var vs []*proto.FieldViolation
	add := func(field, code, message string) {
		vs = append(vs, &proto.FieldViolation{Field: field, Code: code, Message: message})
	}

	switch {
	case req.ProductId == "":
		add("productId", "required", "Choose a product.")
	case len(req.ProductId) > maxProductIDLen:
		add("productId", "too_long", fmt.Sprintf("Product ID can be at most %d characters.", maxProductIDLen))
	case !productIDFormat.MatchString(req.ProductId):
		add("productId", "invalid_format", "Product ID looks like prod-1.")
	}
	if req.Quantity < 1 || req.Quantity > maxQuantity {
		add("quantity", "out_of_range", fmt.Sprintf("Order between 1 and %d items.", maxQuantity))
	}
	return vs
}
