package tests

//go:generate webrpc-gen -schema=./schema/error_fields.ridl -target=golang -pkg=errorfields -client -out=./errorfields/errorfields.gen.go
//go:generate webrpc-gen -schema=./schema/error_fields.ridl -target=golang -pkg=errorfieldsfix -server -fixEmptyArrays -out=./errorfieldsfix/errorfieldsfix.gen.go
//go:generate webrpc-gen -schema=./schema/error_fields_stream.ridl -target=golang -pkg=errorfieldsstream -client -server -out=./errorfieldsstream/errorfieldsstream.gen.go
//go:generate webrpc-gen -schema=./schema/error_fields_global.ridl -target=golang -pkg=errorfieldsglobalfix -server -fixEmptyArrays -out=./errorfieldsglobalfix/errorfieldsglobalfix.gen.go

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/webrpc/webrpc/tests/client"
	"github.com/webrpc/webrpc/tests/errorfields"
	"github.com/webrpc/webrpc/tests/errorfieldsfix"
	"github.com/webrpc/webrpc/tests/errorfieldsglobalfix"
	"github.com/webrpc/webrpc/tests/errorfieldsstream"
	"github.com/webrpc/webrpc/tests/server"
)

// unexpectedValueWithDetails answers every SendOne with UnexpectedValue and details.
type unexpectedValueWithDetails struct {
	*server.TestServer
}

func (unexpectedValueWithDetails) SendOne(ctx context.Context, one *server.Simple) error {
	return server.ErrUnexpectedValue.WithDetails(server.UnexpectedValueDetails{
		Issues: []*server.ErrorIssue{{Code: "required", Message: "is required"}},
	})
}

func TestErrorFieldsOverJSON(t *testing.T) {
	srv := httptest.NewServer(server.NewTestApiServer(unexpectedValueWithDetails{&server.TestServer{}}, &server.Options{
		OnError: func(r *http.Request, rpcErr *server.WebrpcError) {
			rpcErr.RequestID = "req-123"
		},
	}))
	defer srv.Close()

	t.Run("client reads fields and details", func(t *testing.T) {
		c := client.NewTestApiClient(srv.URL, http.DefaultClient)
		err := c.SendOne(context.Background(), &client.Simple{Id: 1})

		require.True(t, errors.Is(err, client.ErrUnexpectedValue))
		var rpcErr client.WebrpcError
		require.True(t, errors.As(err, &rpcErr))
		assert.Equal(t, "req-123", rpcErr.RequestID)

		var details client.UnexpectedValueDetails
		require.True(t, errors.As(err, &details))
		require.Len(t, details.Issues, 1)
		assert.Equal(t, "required", details.Issues[0].Code)
	})

	t.Run("wire nests details, global fields stay flat", func(t *testing.T) {
		resp, err := http.Post(srv.URL+"/rpc/TestApi/SendOne", "application/json", bytes.NewReader([]byte(`{"one":{"id":1,"name":""}}`)))
		require.NoError(t, err)
		defer resp.Body.Close()

		var body map[string]any
		require.NoError(t, json.NewDecoder(resp.Body).Decode(&body))
		assert.Equal(t, "UnexpectedValue", body["error"])
		assert.Equal(t, "req-123", body["requestId"])
		assert.NotContains(t, body, "issues")
		details, ok := body["details"].(map[string]any)
		require.True(t, ok, "details object")
		assert.Contains(t, details, "issues")
	})
}

func TestWebrpcErrorDetailsRoundTrip(t *testing.T) {
	sent := server.ErrUnexpectedValue.WithDetails(server.UnexpectedValueDetails{
		Issues: []*server.ErrorIssue{{Code: "required", Message: "is required"}},
	})
	sent.RequestID = "req-1"

	raw, err := json.Marshal(sent)
	require.NoError(t, err)

	var got server.WebrpcError
	require.NoError(t, json.Unmarshal(raw, &got))
	assert.Equal(t, "req-1", got.RequestID)
	assert.Equal(t, 8, got.Code)

	var details server.UnexpectedValueDetails
	require.True(t, errors.As(got, &details))
	require.Len(t, details.Issues, 1)
	assert.Equal(t, "is required", details.Issues[0].Message)
}

// With -fixEmptyArrays an unset required list goes out as [], as in a struct response.
func TestWebrpcErrorUnsetRequiredDetailsSendEmptyList(t *testing.T) {
	raw, err := json.Marshal(errorfieldsfix.ErrRejected.WithDetails(errorfieldsfix.RejectedDetails{}))
	require.NoError(t, err)
	assert.Contains(t, string(raw), `"reasons":[]`)

	// WithDetails stores a copy: the caller's value is not rewritten.
	d := errorfieldsfix.RejectedDetails{}
	_, err = json.Marshal(errorfieldsfix.ErrRejected.WithDetails(d))
	require.NoError(t, err)
	assert.Nil(t, d.Reasons)
}

// With -fixEmptyArrays an unset required global list goes out as [], with or without details.
func TestWebrpcErrorUnsetRequiredGlobalListSendsEmptyList(t *testing.T) {
	raw, err := json.Marshal(errorfieldsfix.ErrRejected)
	require.NoError(t, err)
	assert.Contains(t, string(raw), `"tags":[]`)

	raw, err = json.Marshal(errorfieldsglobalfix.ErrPlain)
	require.NoError(t, err)
	assert.Contains(t, string(raw), `"tags":[]`)

	raw, err = json.Marshal(errorfields.ErrThrottled)
	require.NoError(t, err)
	assert.Contains(t, string(raw), `"tags":null`)
}

// Without -fixEmptyArrays details match a struct response: a nil list is null.
func TestWebrpcErrorUnsetRequiredDetailsDefaultSendNull(t *testing.T) {
	raw, err := json.Marshal(errorfields.ErrRejected.WithDetails(errorfields.RejectedDetails{}))
	require.NoError(t, err)
	assert.Contains(t, string(raw), `"reasons":null`)
}

func TestWebrpcErrorWithoutDetailsKeepsBaseJSON(t *testing.T) {
	raw, err := json.Marshal(server.ErrUnexpectedValue)
	require.NoError(t, err)
	assert.NotContains(t, string(raw), "details")
}

// A client checks whether details came with the error: unset details are absent, not zero.
func TestErrorsAsUnsetDetailsIsFalse(t *testing.T) {
	var details server.UnexpectedValueDetails
	assert.False(t, errors.As(server.ErrUnexpectedValue, &details))

	raw, err := json.Marshal(server.ErrUnexpectedValue)
	require.NoError(t, err)
	assert.NotContains(t, string(raw), "details")

	var got server.WebrpcError
	require.NoError(t, json.Unmarshal(raw, &got))
	assert.False(t, errors.As(got, &details))
	assert.False(t, errors.As(&got, &details))

	// A plain WebrpcError target works for every schema, also through a stream's pointer.
	var rpcErr server.WebrpcError
	require.True(t, errors.As(&got, &rpcErr))
	assert.Equal(t, 8, rpcErr.Code)
}

// Pointer details must reach errors.As as values, the form the decoder yields.
func TestWithDetailsAcceptsPointerAndValue(t *testing.T) {
	issues := []*server.ErrorIssue{{Code: "required", Message: "is required"}}
	for _, d := range []server.ErrorDetails{
		server.UnexpectedValueDetails{Issues: issues},
		&server.UnexpectedValueDetails{Issues: issues},
	} {
		err := server.ErrUnexpectedValue.WithDetails(d)

		var details server.UnexpectedValueDetails
		require.True(t, errors.As(err, &details))
		assert.Equal(t, issues, details.Issues)
	}
}

func TestWithDetailsPanicsOnNilPointer(t *testing.T) {
	var d *server.UnexpectedValueDetails
	assert.PanicsWithValue(t, "webrpc: WithDetails got a nil *UnexpectedValueDetails, pass a UnexpectedValueDetails value", func() {
		server.ErrUnexpectedValue.WithDetails(d)
	})
}

// Optional-only details that are all empty still send a details object.
func TestWebrpcErrorOptionalOnlyDetailsMarshalValidJSON(t *testing.T) {
	zero, empty := uint32(0), ""
	for _, details := range []errorfields.ThrottledDetails{{}, {RetryAfter: &zero, Hint: &empty}} {
		raw, err := json.Marshal(errorfields.ErrThrottled.WithDetails(details))
		require.NoError(t, err)
		require.True(t, json.Valid(raw), string(raw))
		assert.Contains(t, string(raw), `"details":{`)
	}
}

func TestWithDetailsPanicsOnOtherErrorCode(t *testing.T) {
	assert.Panics(t, func() {
		server.ErrRateLimited.WithDetails(server.UnexpectedValueDetails{})
	})
}

// The stream reader decodes each error line into *WebrpcError, the same way.
func TestWebrpcErrorDetailsDecodeAsStreamLine(t *testing.T) {
	line := []byte(`{"webrpcError":{"error":"UnexpectedValue","code":8,"msg":"unexpected value","status":400,"requestId":"req-9","details":{"issues":[{"code":"required","message":"is required"}]}}}`)

	var out struct {
		WebrpcError *server.WebrpcError `json:"webrpcError"`
	}
	require.NoError(t, json.Unmarshal(line, &out))
	require.NotNil(t, out.WebrpcError)
	assert.Equal(t, "req-9", out.WebrpcError.RequestID)

	var details server.UnexpectedValueDetails
	require.True(t, errors.As(out.WebrpcError, &details))
	assert.Equal(t, "required", details.Issues[0].Code)
}

type deniedFeed struct{}

func (deniedFeed) Watch(ctx context.Context, key string, stream errorfieldsstream.WatchStreamWriter) error {
	return errorfieldsstream.ErrDenied.WithDetails(errorfieldsstream.DeniedDetails{Reasons: []string{"no access to " + key}})
}

// A Go server stream's error carries the OnError fields and the details to the client.
func TestStreamErrorCarriesFieldsAndDetails(t *testing.T) {
	srv := httptest.NewServer(errorfieldsstream.NewFeedServer(deniedFeed{}, &errorfieldsstream.Options{
		OnError: func(r *http.Request, rpcErr *errorfieldsstream.WebrpcError) {
			rpcErr.RequestID = "req-stream"
		},
	}))
	defer srv.Close()

	stream, err := errorfieldsstream.NewFeedClient(srv.URL, srv.Client()).Watch(context.Background(), "k")
	require.NoError(t, err)

	_, err = stream.Read()
	require.True(t, errors.Is(err, errorfieldsstream.ErrDenied), "%v", err)

	var rpcErr errorfieldsstream.WebrpcError
	require.True(t, errors.As(err, &rpcErr))
	assert.Equal(t, "req-stream", rpcErr.RequestID)

	var details errorfieldsstream.DeniedDetails
	require.True(t, errors.As(err, &details))
	assert.Equal(t, []string{"no access to k"}, details.Reasons)
}
