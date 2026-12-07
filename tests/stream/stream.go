package stream

//go:generate webrpc-gen -schema=../schema/stream.ridl -target=golang -pkg=stream -client -server -out=./stream.gen.go

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/google/go-cmp/cmp"
)

func ptr[T any](v T) *T { return &v }

var countdownBaseTime = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

type streamShapesItem struct {
	Kind    StreamKind
	State   *StreamState
	Data    []byte
	OptData []byte
	Node    *StreamNode
	OptNode *StreamNode
	Note    *string
}

func expectedShapeItem(i uint32) streamShapesItem {
	if i%2 == 0 {
		return streamShapesItem{
			Kind:    StreamKindWarn,
			State:   ptr(StreamStateOpen),
			Data:    []byte{0x00, 0x01, 0xfe, 0xff},
			OptData: []byte{0x42},
			Node: &StreamNode{
				Id:     i + 1,
				Parent: &StreamNode{Id: 100},
				Next:   &StreamNode{Id: 101},
			},
			OptNode: &StreamNode{Id: 200},
			Note:    ptr("present"),
		}
	}
	return streamShapesItem{
		Kind:    StreamKindError,
		State:   nil,
		Data:    []byte{},
		OptData: nil,
		Node:    &StreamNode{Id: i + 1},
		OptNode: nil,
		Note:    nil,
	}
}

func expectedShapeSuccinctItem(i uint32) *StreamShapesResponse {
	it := expectedShapeItem(i)
	tags := []string{}
	if i%2 == 0 {
		tags = []string{"t1", "t2"}
	}
	return &StreamShapesResponse{
		Kind:    it.Kind,
		State:   it.State,
		Data:    it.Data,
		OptData: it.OptData,
		Node:    it.Node,
		OptNode: it.OptNode,
		Tags:    tags,
		Note:    it.Note,
	}
}

type Impl struct{}

func (s *Impl) Countdown(ctx context.Context, from uint32, stream CountdownStreamWriter) error {
	for n := from; n > 0; n-- {
		if err := stream.Write(n, countdownBaseTime.Add(time.Duration(n)*time.Second)); err != nil {
			return err
		}
	}
	return nil
}

func (s *Impl) Watch(ctx context.Context, req WatchRequest, stream WatchStreamWriter) error {
	for i := uint32(0); i < req.Count; i++ {
		if err := stream.Write(&WatchResponse{Key: req.Key, Seq: i + 1}); err != nil {
			return err
		}
	}
	return nil
}

func (s *Impl) CountdownFail(ctx context.Context, from uint32, stream CountdownFailStreamWriter) error {
	if err := stream.Write(from); err != nil {
		return err
	}
	return ErrCountdownFailed.WithCausef("failed after %d", from)
}

func (s *Impl) Pulse(ctx context.Context, count uint32, stream PulseStreamWriter) error {
	for i := uint32(0); i < count; i++ {
		if err := stream.Write(); err != nil {
			return err
		}
	}
	return nil
}

func (s *Impl) FailImmediately(ctx context.Context, stream FailImmediatelyStreamWriter) error {
	return ErrImmediateFail.WithCausef("failed before first item")
}

func (s *Impl) NullList(ctx context.Context, stream NullListStreamWriter) error {
	// Deliberately send a nil slice so JSON null goes over the wire.
	if err := stream.Write(nil); err != nil {
		return err
	}
	return stream.Write([]string{"a", "b"})
}

func (s *Impl) StreamShapes(ctx context.Context, count uint32, stream StreamShapesStreamWriter) error {
	for i := uint32(0); i < count; i++ {
		it := expectedShapeItem(i)
		if err := stream.Write(it.Kind, it.State, it.Data, it.OptData, it.Node, it.OptNode, it.Note); err != nil {
			return err
		}
	}
	return nil
}

func (s *Impl) StreamShapesSuccinct(ctx context.Context, req StreamShapesRequest, stream StreamShapesSuccinctStreamWriter) error {
	for i := uint32(0); i < req.Count; i++ {
		if err := stream.Write(expectedShapeSuccinctItem(i)); err != nil {
			return err
		}
	}
	return nil
}

// Wait polls a Stream server until Countdown(1) sends its item and then ends
// cleanly. An empty 2xx response, as a proxy may give before the server is up,
// does not count as ready.
func Wait(serverURL string, timeout time.Duration) error {
	c := NewStreamClient(serverURL, &http.Client{})

	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	for {
		if probe(ctx, c) {
			return nil
		}

		select {
		case <-ctx.Done():
			return fmt.Errorf("wait: test server (%v) still not ready after %v", serverURL, timeout)

		case <-time.After(100 * time.Millisecond):
		}
	}
}

// probe makes one attempt. Its context is cancelled on return, so a failed
// attempt cannot leave a response body open.
func probe(ctx context.Context, c StreamClient) bool {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	s, err := c.Countdown(ctx, 1)
	if err != nil {
		return false
	}
	n, at, err := s.Read()
	if err != nil || n != 1 || !at.Equal(countdownBaseTime.Add(time.Second)) {
		return false
	}
	_, _, err = s.Read()
	return errors.Is(err, ErrWebrpcStreamFinished)
}

// RunTests calls a Stream server and checks every streaming method.
func RunTests(ctx context.Context, url string) error {
	client := NewStreamClient(url, &http.Client{Timeout: 10 * time.Second})

	// Countdown(3)
	{
		stream, err := client.Countdown(ctx, 3)
		if err != nil {
			return fmt.Errorf("Countdown(3) open: %w", err)
		}
		for wantN := uint32(3); wantN > 0; wantN-- {
			n, at, err := stream.Read()
			if err != nil {
				return fmt.Errorf("Countdown(3) read %d: %w", wantN, err)
			}
			wantAt := countdownBaseTime.Add(time.Duration(wantN) * time.Second)
			if n != wantN || !at.Equal(wantAt) {
				return fmt.Errorf("Countdown(3) got (%d, %v), want (%d, %v)", n, at, wantN, wantAt)
			}
		}
		if _, _, err := stream.Read(); !errors.Is(err, ErrWebrpcStreamFinished) {
			return fmt.Errorf("Countdown(3) expected stream finished, got %v", err)
		}
	}

	// Countdown(0) — empty stream
	{
		stream, err := client.Countdown(ctx, 0)
		if err != nil {
			return fmt.Errorf("Countdown(0) open: %w", err)
		}
		if _, _, err := stream.Read(); !errors.Is(err, ErrWebrpcStreamFinished) {
			return fmt.Errorf("Countdown(0) expected stream finished, got %v", err)
		}
	}

	// Watch (succinct)
	{
		stream, err := client.Watch(ctx, WatchRequest{Key: "alpha", Count: 2})
		if err != nil {
			return fmt.Errorf("Watch open: %w", err)
		}
		for wantSeq := uint32(1); wantSeq <= 2; wantSeq++ {
			resp, err := stream.Read()
			if err != nil {
				return fmt.Errorf("Watch read %d: %w", wantSeq, err)
			}
			want := &WatchResponse{Key: "alpha", Seq: wantSeq}
			if diff := cmp.Diff(want, resp); diff != "" {
				return fmt.Errorf("Watch read %d diff (-want +got):\n%s", wantSeq, diff)
			}
		}
		if _, err := stream.Read(); !errors.Is(err, ErrWebrpcStreamFinished) {
			return fmt.Errorf("Watch expected stream finished, got %v", err)
		}
	}

	// CountdownFail (error mid-stream)
	{
		stream, err := client.CountdownFail(ctx, 5)
		if err != nil {
			return fmt.Errorf("CountdownFail open: %w", err)
		}
		n, err := stream.Read()
		if err != nil {
			return fmt.Errorf("CountdownFail first read: %w", err)
		}
		if n != 5 {
			return fmt.Errorf("CountdownFail first item: got %d, want 5", n)
		}
		_, err = stream.Read()
		var rpcErr *WebRPCError
		if !errors.As(err, &rpcErr) || rpcErr.Code != ErrCountdownFailed.Code || rpcErr.Cause != "failed after 5" {
			return fmt.Errorf("CountdownFail expected ErrCountdownFailed (%d, cause %q), got %v", ErrCountdownFailed.Code, "failed after 5", err)
		}
		if _, err := stream.Read(); !errors.Is(err, ErrWebrpcStreamFinished) {
			return fmt.Errorf("CountdownFail expected stream finished after error, got %v", err)
		}
	}

	// Pulse (no outputs)
	{
		stream, err := client.Pulse(ctx, 3)
		if err != nil {
			return fmt.Errorf("Pulse open: %w", err)
		}
		for i := 0; i < 3; i++ {
			if err := stream.Read(); err != nil {
				return fmt.Errorf("Pulse read %d: %w", i, err)
			}
		}
		if err := stream.Read(); !errors.Is(err, ErrWebrpcStreamFinished) {
			return fmt.Errorf("Pulse expected stream finished, got %v", err)
		}
	}

	// FailImmediately (error before first item)
	{
		stream, err := client.FailImmediately(ctx)
		if err != nil {
			return fmt.Errorf("FailImmediately open: %w", err)
		}
		_, err = stream.Read()
		var rpcErr *WebRPCError
		if !errors.As(err, &rpcErr) || rpcErr.Code != ErrImmediateFail.Code || rpcErr.Cause != "failed before first item" {
			return fmt.Errorf("FailImmediately expected ErrImmediateFail (%d, cause %q), got %v", ErrImmediateFail.Code, "failed before first item", err)
		}
		if _, err := stream.Read(); !errors.Is(err, ErrWebrpcStreamFinished) {
			return fmt.Errorf("FailImmediately expected stream finished after error, got %v", err)
		}
	}

	// NullList (required list sent as null by Go server, empty by Rust server)
	{
		stream, err := client.NullList(ctx)
		if err != nil {
			return fmt.Errorf("NullList open: %w", err)
		}
		first, err := stream.Read()
		if err != nil {
			return fmt.Errorf("NullList first read: %w", err)
		}
		if len(first) != 0 {
			return fmt.Errorf("NullList first item: expected empty/nil slice, got %v", first)
		}
		second, err := stream.Read()
		if err != nil {
			return fmt.Errorf("NullList second read: %w", err)
		}
		if diff := cmp.Diff([]string{"a", "b"}, second); diff != "" {
			return fmt.Errorf("NullList second item diff (-want +got):\n%s", diff)
		}
		if _, err := stream.Read(); !errors.Is(err, ErrWebrpcStreamFinished) {
			return fmt.Errorf("NullList expected stream finished, got %v", err)
		}
	}

	// StreamShapes (multi-output)
	{
		stream, err := client.StreamShapes(ctx, 2)
		if err != nil {
			return fmt.Errorf("StreamShapes open: %w", err)
		}
		for i := uint32(0); i < 2; i++ {
			kind, state, data, optData, node, optNode, note, err := stream.Read()
			if err != nil {
				return fmt.Errorf("StreamShapes read %d: %w", i, err)
			}
			got := streamShapesItem{
				Kind:    kind,
				State:   state,
				Data:    data,
				OptData: optData,
				Node:    node,
				OptNode: optNode,
				Note:    note,
			}
			want := expectedShapeItem(i)
			if diff := cmp.Diff(want, got); diff != "" {
				return fmt.Errorf("StreamShapes read %d diff (-want +got):\n%s", i, diff)
			}
		}
		if _, _, _, _, _, _, _, err := stream.Read(); !errors.Is(err, ErrWebrpcStreamFinished) {
			return fmt.Errorf("StreamShapes expected stream finished, got %v", err)
		}
	}

	// StreamShapesSuccinct (succinct)
	{
		stream, err := client.StreamShapesSuccinct(ctx, StreamShapesRequest{Count: 2})
		if err != nil {
			return fmt.Errorf("StreamShapesSuccinct open: %w", err)
		}
		for i := uint32(0); i < 2; i++ {
			got, err := stream.Read()
			if err != nil {
				return fmt.Errorf("StreamShapesSuccinct read %d: %w", i, err)
			}
			want := expectedShapeSuccinctItem(i)
			if diff := cmp.Diff(want, got); diff != "" {
				return fmt.Errorf("StreamShapesSuccinct read %d diff (-want +got):\n%s", i, diff)
			}
		}
		if _, err := stream.Read(); !errors.Is(err, ErrWebrpcStreamFinished) {
			return fmt.Errorf("StreamShapesSuccinct expected stream finished, got %v", err)
		}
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
		Handler: NewStreamServer(&Impl{}),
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
