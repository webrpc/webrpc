package pathcase

//go:generate webrpc-gen -schema=../schema/pathcase.ridl -target=golang -pkg=pathcase -client -server -out=./pathcase.gen.go

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"
)

type Impl struct{}

func (s *Impl) GetUser(ctx context.Context, id uint64) (string, error) {
	return fmt.Sprintf("user-%d", id), nil
}

func (s *Impl) Ping(ctx context.Context) error {
	return nil
}

// RunTests exercises the generated client against a pathcase=camelCase server
// and asserts that the literal path returns 404.
func RunTests(ctx context.Context, url string) error {
	c := NewPathCaseClient(url, &http.Client{Timeout: 5 * time.Second})

	name, err := c.GetUser(ctx, 42)
	if err != nil {
		return fmt.Errorf("GetUser: %w", err)
	}
	if name != "user-42" {
		return fmt.Errorf("GetUser: got %q, want %q", name, "user-42")
	}

	if err := c.Ping(ctx); err != nil {
		return fmt.Errorf("Ping: %w", err)
	}

	// The literal (un-cased) path must 404.
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(url, "/")+"/v1/PathCase/GetUser", bytes.NewReader([]byte(`{"id":42}`)))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := (&http.Client{Timeout: 5 * time.Second}).Do(req)
	if err != nil {
		return err
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		return fmt.Errorf("POST /v1/PathCase/GetUser: got status %d, want 404", resp.StatusCode)
	}

	return nil
}

type TestServer struct {
	srv     *http.Server
	done    chan error
	timeout *time.Timer
}

func RunTestServer(addr string, timeout time.Duration) (*TestServer, error) {
	srv := &http.Server{
		Addr:    addr,
		Handler: NewPathCaseServer(&Impl{}),
	}
	ts := &TestServer{
		srv:  srv,
		done: make(chan error, 1),
	}
	if timeout > 0 {
		ts.timeout = time.AfterFunc(timeout, func() {
			_ = srv.Close()
		})
	}
	go func() {
		err := srv.ListenAndServe()
		if err == http.ErrServerClosed {
			err = nil
		}
		ts.done <- err
	}()
	return ts, nil
}

func (ts *TestServer) Wait() error {
	err := <-ts.done
	if ts.timeout != nil {
		ts.timeout.Stop()
	}
	return err
}
