package rpc

import (
	"context"

	"github.com/webrpc/webrpc/_examples/golang-api-acl/proto"
)

func (s *RPC) ListUsers(_ context.Context, _ proto.ListUsersRequest) (*proto.ListUsersResponse, error) {
	s.state.mu.RLock()
	defer s.state.mu.RUnlock()

	out := make([]*proto.User, 0, len(s.state.users))
	for _, u := range s.state.users {
		cp := *u
		out = append(out, &cp)
	}
	return &proto.ListUsersResponse{Users: out}, nil
}

func (s *RPC) BanUser(_ context.Context, req proto.BanUserRequest) (*proto.BanUserResponse, error) {
	userID := req.UserId
	s.state.mu.Lock()
	defer s.state.mu.Unlock()

	u, ok := s.state.users[userID]
	if !ok {
		return nil, proto.ErrNotFound.WithCausef("user %q not found", userID)
	}
	u.Banned = true
	cp := *u
	return &proto.BanUserResponse{User: &cp}, nil
}
