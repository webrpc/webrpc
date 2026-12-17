package tests

//go:generate webrpc-gen -schema=./schema/test.ridl -target=json -out=./schema/test.gen.json
//go:generate webrpc-gen -schema=./schema/test.ridl -target=debug -out=./schema/test.debug.gen.txt
//go:generate webrpc-gen -schema=./schema/openapi_wire.ridl -target=openapi -apiVersion=v0.1.0 -securityAnnotation=@auth "-securitySchemes={'ApiKeyAuth': {'type': 'apiKey', 'in': 'header', 'name': 'X-Key'}, 'JWT': {'type': 'http', 'scheme': 'bearer'}}" -out=./openapi/wire.gen.yaml
//go:generate webrpc-gen -schema=./schema/test.ridl -target=golang -pkg=client -client -out=./client/client.gen.go
//go:generate webrpc-gen -schema=./schema/test.ridl -target=golang -pkg=server -server -out=./server/server.gen.go

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/webrpc/webrpc/tests/client"
	"github.com/webrpc/webrpc/tests/pathcase"
	pathcaserest "github.com/webrpc/webrpc/tests/pathcase/rest"
	"github.com/webrpc/webrpc/tests/server"
	"github.com/webrpc/webrpc/tests/stream"
)

func TestInteroperability(t *testing.T) {
	srv := httptest.NewServer(server.NewTestApiServer(&server.TestServer{}))
	defer srv.Close()

	err := client.RunTests(context.Background(), srv.URL)
	assert.NoError(t, err)
}

func TestRESTInteroperability(t *testing.T) {
	srv := httptest.NewServer(server.NewTestApiRestServer(server.NewTestRESTServer()))
	defer srv.Close()

	err := client.RunRESTTests(context.Background(), srv.URL)
	assert.NoError(t, err)
}

func TestPathCaseInteroperability(t *testing.T) {
	srv := httptest.NewServer(pathcase.NewPathCaseServer(&pathcase.Impl{}))
	defer srv.Close()

	err := pathcase.RunTests(context.Background(), srv.URL)
	assert.NoError(t, err)
}

func TestStreamInteroperability(t *testing.T) {
	srv := httptest.NewServer(stream.NewStreamServer(&stream.Impl{}))
	defer srv.Close()

	require.NoError(t, stream.Wait(srv.URL, 5*time.Second))
	err := stream.RunTests(context.Background(), srv.URL)
	assert.NoError(t, err)
}

// An empty 2xx response, as a proxy may give, must not count as a ready server.
func TestStreamWaitRejectsEmptyResponse(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer srv.Close()

	require.Error(t, stream.Wait(srv.URL, 300*time.Millisecond))
}

func TestPathCaseRestInteroperability(t *testing.T) {
	srv := httptest.NewServer(pathcaserest.NewPathCaseRestServer(&pathcaserest.Impl{}))
	defer srv.Close()

	ctx := context.Background()
	c := pathcaserest.NewPathCaseRestClient(srv.URL, srv.Client())

	// Unrouted RPC methods answer on their camelCase paths.
	name, err := c.GetUser(ctx, 7)
	require.NoError(t, err)
	assert.Equal(t, "user-7", name)
	require.NoError(t, c.Ping(ctx))

	// Routed method answers on GET /v1/Users exactly as written.
	names, err := c.ListUsers(ctx)
	require.NoError(t, err)
	assert.Equal(t, []string{"alice", "bob"}, names)

	// Literal default path of unrouted method 404s, and both spellings of
	// routed method's default path 404.
	for _, p := range []string{
		"/v1/PathCaseRest/GetUser",
		"/v1/pathCaseRest/listUsers",
		"/v1/PathCaseRest/ListUsers",
	} {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, srv.URL+p, bytes.NewReader([]byte(`{}`)))
		require.NoError(t, err)
		req.Header.Set("Content-Type", "application/json")
		resp, err := srv.Client().Do(req)
		require.NoError(t, err)
		resp.Body.Close()
		assert.Equal(t, http.StatusNotFound, resp.StatusCode, "POST %s", p)
	}
}
