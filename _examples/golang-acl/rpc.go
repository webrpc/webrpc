package main

import (
	"context"
	"fmt"
	"sync"

	"github.com/webrpc/webrpc/_examples/golang-acl/proto"
)

// State holds in-memory sample data for the example services.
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

// LookupUser returns a copy of the user record, if it exists.
func (st *State) LookupUser(userID string) (*proto.User, bool) {
	st.mu.RLock()
	defer st.mu.RUnlock()

	u, ok := st.users[userID]
	if !ok {
		return nil, false
	}
	cp := *u
	return &cp, true
}

type StoreRPC struct {
	state *State
}

func (s *StoreRPC) Ping(ctx context.Context) error {
	return nil
}

func (s *StoreRPC) ListProducts(ctx context.Context) ([]*proto.Product, error) {
	s.state.mu.RLock()
	defer s.state.mu.RUnlock()

	out := make([]*proto.Product, len(s.state.products))
	copy(out, s.state.products)
	return out, nil
}

func (s *StoreRPC) GetProfile(ctx context.Context) (*proto.User, error) {
	sess := SessionFromContext(ctx)

	s.state.mu.RLock()
	defer s.state.mu.RUnlock()

	u, ok := s.state.users[sess.UserID]
	if !ok {
		return nil, proto.ErrNotFound.WithCausef("user %q not found", sess.UserID)
	}
	cp := *u
	return &cp, nil
}

func (s *StoreRPC) PlaceOrder(ctx context.Context, productID string, quantity uint32) (*proto.Order, error) {
	sess := SessionFromContext(ctx)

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
		UserId:    sess.UserID,
		ProductId: productID,
		Quantity:  quantity,
	}
	s.state.orders = append(s.state.orders, ord)
	cp := *ord
	return &cp, nil
}

// ListOrders enforces a fine-grained check using the session from ctx:
// regular users may only read their own orders, while admins may read anyone's.
func (s *StoreRPC) ListOrders(ctx context.Context, userID string) ([]*proto.Order, error) {
	sess := SessionFromContext(ctx)
	if sess.Type != SessionAdmin && sess.UserID != userID {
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
	return out, nil
}

type AdminRPC struct {
	state *State
}

func (a *AdminRPC) ListUsers(ctx context.Context) ([]*proto.User, error) {
	a.state.mu.RLock()
	defer a.state.mu.RUnlock()

	out := make([]*proto.User, 0, len(a.state.users))
	for _, u := range a.state.users {
		cp := *u
		out = append(out, &cp)
	}
	return out, nil
}

func (a *AdminRPC) BanUser(ctx context.Context, userID string) (*proto.User, error) {
	a.state.mu.Lock()
	defer a.state.mu.Unlock()

	u, ok := a.state.users[userID]
	if !ok {
		return nil, proto.ErrNotFound.WithCausef("user %q not found", userID)
	}
	u.Banned = true
	cp := *u
	return &cp, nil
}
