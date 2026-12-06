package tests

//go:generate webrpc-gen -schema=./schema/arg_names.ridl -target=golang -pkg=argnames -client -server -out=./argnames/argnames.gen.go

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/webrpc/webrpc/tests/argnames"
)

// argNamesServer joins its arguments in order, so a test sees which value
// arrived under which name.
type argNamesServer struct{}

func (argNamesServer) Echo(_ context.Context, a, b, c, d, e string) (string, string, error) {
	return a + "," + b + "," + c, d + "," + e, nil
}

func (argNamesServer) Route(_ context.Context, a, b, c, d, e string) (string, error) {
	return strings.Join([]string{a, b, c, d, e}, ","), nil
}

func (argNamesServer) Upload(_ context.Context, a, b string, f *argnames.WebrpcFile) (string, error) {
	data, err := io.ReadAll(f.Body)
	return a + "," + b + "," + string(data), err
}

func (argNamesServer) Feed(_ context.Context, a, b, c string, stream argnames.FeedStreamWriter) error {
	return stream.Write(a, b, c)
}

func (argNamesServer) Pair(_ context.Context, a, b string, stream argnames.PairStreamWriter) error {
	return stream.Write(a, b)
}

func (argNamesServer) Split(_ context.Context, in argnames.Halves) (*argnames.Reply, error) {
	return &argnames.Reply{Value: in.C + "," + in.C_}, nil
}

func (argNamesServer) Watch(_ context.Context, in argnames.Ctx, stream argnames.WatchStreamWriter) error {
	return stream.Write(&argnames.Reply{Value: in.Value})
}

func (argNamesServer) Loop(_ context.Context, in argnames.I, stream argnames.LoopStreamWriter) error {
	return stream.Write(&in)
}

func (argNamesServer) Size(_ context.Context, in argnames.Len, stream argnames.SizeStreamWriter) error {
	return stream.Write(&in)
}

func (argNamesServer) Alloc(_ context.Context, in argnames.Make, stream argnames.AllocStreamWriter) error {
	return stream.Write(&in)
}

// TestArgNamesLikeGoLocals checks that arguments and outputs named like the
// generated code's own locals (ctx, err, r, w, ...) compile and keep their
// JSON names (#583).
func TestArgNamesLikeGoLocals(t *testing.T) {
	srv := httptest.NewServer(argnames.NewArgNamesServer(argNamesServer{}))
	defer srv.Close()
	api := argnames.NewArgNamesClient(srv.URL, http.DefaultClient)
	ctx := context.Background()

	if a, b, err := api.Echo(ctx, "1", "2", "3", "4", "5"); err != nil || a != "1,2,3" || b != "4,5" {
		t.Errorf("Echo = %q, %q, %v; want 1,2,3 and 4,5", a, b, err)
	}
	if got, err := api.Route(ctx, "1", "2", "3", "4", "5"); err != nil || got != "1,2,3,4,5" {
		t.Errorf("Route = %q, %v; want 1,2,3,4,5", got, err)
	}
	file := &argnames.WebrpcFile{Name: "f.txt", Body: io.NopCloser(strings.NewReader("3"))}
	if got, err := api.Upload(ctx, "1", "2", file); err != nil || got != "1,2,3" {
		t.Errorf("Upload = %q, %v; want 1,2,3", got, err)
	}
	reader, err := api.Feed(ctx, "1", "2", "3")
	if err != nil {
		t.Fatalf("Feed: %v", err)
	}
	if a, b, c, err := reader.Read(); err != nil || a+b+c != "123" {
		t.Errorf("Feed Read = %q, %q, %q, %v; want 1, 2, 3", a, b, c, err)
	}
	pair, err := api.Pair(ctx, "1", "2")
	if err != nil {
		t.Fatalf("Pair: %v", err)
	}
	if a, b, err := pair.Read(); err != nil || a != "1" || b != "2" {
		t.Errorf("Pair Read = %q, %q, %v; want 1, 2", a, b, err)
	}
	if got, err := api.Split(ctx, argnames.Halves{C: "1", C_: "2"}); err != nil || got.Value != "1,2" {
		t.Errorf("Split = %+v, %v; want 1,2", got, err)
	}
	// The succinct argument named ctx is the request body, not the context.
	watch, err := api.Watch(ctx, argnames.Ctx{Value: "kept"})
	if err != nil {
		t.Fatalf("Watch: %v", err)
	}
	if got, err := watch.Read(); err != nil || got.Value != "kept" {
		t.Errorf("Watch Read = %+v, %v; want kept", got, err)
	}
	loop, err := api.Loop(ctx, argnames.I{Value: "i"})
	if err != nil {
		t.Fatalf("Loop: %v", err)
	}
	if got, err := loop.Read(); err != nil || got.Value != "i" {
		t.Errorf("Loop Read = %+v, %v; want i", got, err)
	}
	size, err := api.Size(ctx, argnames.Len{Value: "len"})
	if err != nil {
		t.Fatalf("Size: %v", err)
	}
	if got, err := size.Read(); err != nil || got.Value != "len" {
		t.Errorf("Size Read = %+v, %v; want len", got, err)
	}
	alloc, err := api.Alloc(ctx, argnames.Make{Value: "make"})
	if err != nil {
		t.Fatalf("Alloc: %v", err)
	}
	if got, err := alloc.Read(); err != nil || got.Value != "make" {
		t.Errorf("Alloc Read = %+v, %v; want make", got, err)
	}

	// The wire keeps the schema's names.
	wire := []struct {
		method, path, body, want string
	}{
		{"POST", "/rpc/ArgNames/Echo", `{"ctx":"1","c":"2","in":"3","out":"4","err":"5"}`, `{"ctx":"1,2,3","out":"4,5"}`},
		{"GET", "/rpc/route/1/2/3?ub=4&resp=5", "", `{"ctx":"1,2,3,4,5"}`},
		{"POST", "/rpc/ArgNames/Feed", `{"ctx":"1","buf":"2","stream":"3"}`, `{"ctx":"1","w":"2","err":"3"}`},
		{"POST", "/rpc/ArgNames/Pair", `{"r":"1","r_":"2"}`, `{"ctx":"1","ctx_":"2"}`},
		{"GET", "/rpc/split/1/2", "", `{"value":"1,2"}`},
		{"POST", "/rpc/ArgNames/Watch", `{"value":"kept"}`, `{"value":"kept"}`},
	}
	for _, tt := range wire {
		req, _ := http.NewRequest(tt.method, srv.URL+tt.path, strings.NewReader(tt.body))
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("%s %s: %v", tt.method, tt.path, err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), tt.want) {
			t.Errorf("%s %s = %d %s; want 200 with %s", tt.method, tt.path, resp.StatusCode, body, tt.want)
		}
	}
}
