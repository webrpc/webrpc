package rest

//go:generate webrpc-gen -schema=../../schema/pathcase_rest.ridl -target=golang -pkg=rest -client -server -out=./pathcase_rest.gen.go

import (
	"context"
	"fmt"
)

type Impl struct{}

func (s *Impl) GetUser(ctx context.Context, id uint64) (string, error) {
	return fmt.Sprintf("user-%d", id), nil
}

func (s *Impl) Ping(ctx context.Context) error {
	return nil
}

func (s *Impl) ListUsers(ctx context.Context) ([]string, error) {
	return []string{"alice", "bob"}, nil
}
