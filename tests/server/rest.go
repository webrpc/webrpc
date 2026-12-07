package server

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"
)

// TestRESTServer implements the TestApiRest service, whose methods are served
// on REST routes (verb + path template) instead of the default webrpc
// dispatch.
type TestRESTServer struct {
	mu    sync.Mutex
	items map[uint64]*Item
}

func NewTestRESTServer() *TestRESTServer {
	return &TestRESTServer{items: map[uint64]*Item{}}
}

func (s *TestRESTServer) GetItem(ctx context.Context, req GetItemRequest) (*GetItemResponse, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	item, ok := s.items[req.Id]
	if !ok {
		return nil, ErrUnexpectedValue.WithCausef("no item %d", req.Id)
	}
	copied := *item
	if req.Details != nil && *req.Details {
		copied.Name += " (details)"
	}
	return &GetItemResponse{Item: &copied}, nil
}

func (s *TestRESTServer) ListItems(ctx context.Context, req ListItemsRequest) (*ListItemsResponse, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	// Echo the decoded query params back as a synthetic item, so the client
	// can assert the query string decoding.
	echo := fmt.Sprintf("q=%v tags=%v limit=%d", req.Q != nil, req.Tags, req.Limit)
	items := []*Item{{Id: 0, Name: echo}}
	for _, item := range s.items {
		items = append(items, item)
	}
	return &ListItemsResponse{Items: items}, nil
}

func (s *TestRESTServer) CreateItem(ctx context.Context, req CreateItemRequest) (*CreateItemResponse, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if req.Item == nil {
		return nil, ErrMissingArgument.WithCausef("item is required")
	}
	item := *req.Item
	s.items[item.Id] = &item
	return &CreateItemResponse{Item: &item}, nil
}

func (s *TestRESTServer) UpdateItem(ctx context.Context, id uint64, name string) (*Item, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	item, ok := s.items[id]
	if !ok {
		return nil, ErrUnexpectedValue.WithCausef("no item %d", id)
	}
	item.Name = name
	return item, nil
}

func (s *TestRESTServer) PatchItem(ctx context.Context, id uint64, name *string) (*Item, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	item, ok := s.items[id]
	if !ok {
		return nil, ErrUnexpectedValue.WithCausef("no item %d", id)
	}
	if name != nil {
		item.Name = *name
	}
	return item, nil
}

func (s *TestRESTServer) UpsertItem(ctx context.Context, item *Item) (*Item, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if item == nil {
		return nil, ErrMissingArgument.WithCausef("item is required")
	}
	_, exists := s.items[item.Id]
	s.items[item.Id] = item
	// Multi-code route (declared 200|201): the handler owns WriteHeader —
	// 201 on create, the declared default 200 on update.
	if exists {
		ResponseWriterFromContext(ctx).WriteHeader(200)
	} else {
		ResponseWriterFromContext(ctx).WriteHeader(201)
	}
	return item, nil
}

func (s *TestRESTServer) DeleteItem(ctx context.Context, id uint64) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, ok := s.items[id]; !ok {
		return ErrUnexpectedValue.WithCausef("no item %d", id)
	}
	delete(s.items, id)
	// Multi-code bodyless route (declared 200|204, empty response): the
	// handler owns WriteHeader and the route never carries a body. ID 10
	// picks 200, so a bodyless 200 also reaches the TS client.
	if id == 10 {
		ResponseWriterFromContext(ctx).WriteHeader(200)
	} else {
		ResponseWriterFromContext(ctx).WriteHeader(204)
	}
	return nil
}

func (s *TestRESTServer) PurgeItems(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.items = map[uint64]*Item{}
	return nil
}

func (s *TestRESTServer) QueryItems(ctx context.Context, q string) ([]*Item, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	items := []*Item{}
	for _, item := range s.items {
		if strings.Contains(item.Name, q) {
			items = append(items, item)
		}
	}
	return items, nil
}

func (s *TestRESTServer) EchoParams(ctx context.Context, str string, num int64, flag bool, fl float64, ts time.Time, status Status, tags []string, opt *string) (string, error) {
	optStr := "<nil>"
	if opt != nil {
		optStr = *opt
	}
	return fmt.Sprintf("str=%s num=%d flag=%v fl=%v ts=%s status=%s tags=%v opt=%s",
		str, num, flag, fl, ts.UTC().Format(time.RFC3339), status, tags, optStr), nil
}

func (s *TestRESTServer) GetChild(ctx context.Context, id uint64, childId uint64) (string, error) {
	return fmt.Sprintf("/items/%d/children/%d", id, childId), nil
}

func (s *TestRESTServer) GetItemStatus(ctx context.Context, id uint64) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	item, ok := s.items[id]
	if !ok {
		return "", ErrUnexpectedValue.WithCausef("no item %d", id)
	}
	return fmt.Sprintf("latest status of item %d: %s", id, item.Name), nil
}

func (s *TestRESTServer) ResetItems(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.items = map[uint64]*Item{}
	return nil
}

func (s *TestRESTServer) RpcMethod(ctx context.Context, id uint64) (*Item, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	item, ok := s.items[id]
	if !ok {
		return nil, ErrUnexpectedValue.WithCausef("no item %d", id)
	}
	return item, nil
}

func (s *TestRESTServer) LookupItem(ctx context.Context, id uint64) (*Item, error) {
	return s.RpcMethod(ctx, id)
}

func (s *TestRESTServer) FindItems(ctx context.Context, q string) ([]*Item, error) {
	return s.QueryItems(ctx, q)
}

func (s *TestRESTServer) EchoBigInt(ctx context.Context, id BigInt, n BigInt) (BigInt, BigInt, error) {
	return id, n, nil
}
