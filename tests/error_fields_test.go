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
	"fmt"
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

		var typed client.UnexpectedValueError
		require.True(t, errors.As(err, &typed))
		require.NotNil(t, typed.Details)
		require.Len(t, typed.Details.Issues, 1)
		assert.Equal(t, "required", typed.Details.Issues[0].Code)
		assert.Equal(t, "req-123", typed.RequestID)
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

	var got server.UnexpectedValueError
	require.NoError(t, json.Unmarshal(raw, &got))
	assert.Equal(t, "req-1", got.RequestID)
	assert.Equal(t, 8, got.Code)
	require.NotNil(t, got.Details)
	require.Len(t, got.Details.Issues, 1)
	assert.Equal(t, "is required", got.Details.Issues[0].Message)
}

// With -fixEmptyArrays an unset required list goes out as [], as in a struct response.
func TestWebrpcErrorUnsetRequiredDetailsSendEmptyList(t *testing.T) {
	raw, err := json.Marshal(errorfieldsfix.ErrRejected.WithDetails(errorfieldsfix.RejectedDetails{}))
	require.NoError(t, err)
	assert.Contains(t, string(raw), `"reasons":[]`)

	// Marshal fills nil lists on a copy: the error's own details are not rewritten.
	sent := errorfieldsfix.ErrRejected.WithDetails(errorfieldsfix.RejectedDetails{})
	_, err = json.Marshal(sent)
	require.NoError(t, err)
	assert.Nil(t, sent.Details.Reasons)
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

// A client checks whether details came with the error: unset details are nil, not zero.
func TestErrorsAsUnsetDetailsIsNil(t *testing.T) {
	raw, err := json.Marshal(server.ErrUnexpectedValue)
	require.NoError(t, err)
	assert.NotContains(t, string(raw), "details")

	var got server.UnexpectedValueError
	require.NoError(t, json.Unmarshal(raw, &got))
	assert.Nil(t, got.Details)

	var typed server.UnexpectedValueError
	require.True(t, errors.As(got, &typed))
	assert.Nil(t, typed.Details)

	// A plain WebrpcError target works for every schema, also through a stream's pointer.
	var rpcErr server.WebrpcError
	require.True(t, errors.As(&got, &rpcErr))
	assert.Equal(t, 8, rpcErr.Code)
}

// Details of another error do not compile: WithDetails is typed per error.
func TestWithDetailsIsTypedAndPromotesWebrpcError(t *testing.T) {
	issues := []*server.ErrorIssue{{Code: "required", Message: "is required"}}
	err := server.ErrUnexpectedValue.WithDetails(server.UnexpectedValueDetails{Issues: issues})

	var typed server.UnexpectedValueError
	require.True(t, errors.As(err, &typed))
	assert.Equal(t, issues, typed.Details.Issues)
	assert.ErrorIs(t, err, server.ErrUnexpectedValue)

	var rpcErr server.WebrpcError
	require.True(t, errors.As(err, &rpcErr))
	assert.Equal(t, 8, rpcErr.Code)

	// A plain WebrpcError with the code is not the typed error.
	assert.False(t, errors.As(server.WebrpcError{Code: 8}, &typed))
}

// WithDetails and WithCause keep both, in either order.
func TestWithDetailsAndWithCauseKeepBoth(t *testing.T) {
	cause := errors.New("boom")
	d := server.UnexpectedValueDetails{Issues: []*server.ErrorIssue{{Code: "required"}}}
	for _, err := range []error{
		server.ErrUnexpectedValue.WithDetails(d).WithCause(cause),
		server.ErrUnexpectedValue.WithCause(cause).WithDetails(d),
		server.ErrUnexpectedValue.WithDetails(d).WithCausef("%w", cause),
	} {
		var typed server.UnexpectedValueError
		require.True(t, errors.As(err, &typed))
		require.NotNil(t, typed.Details)
		assert.ErrorIs(t, err, cause)
		assert.ErrorIs(t, err, server.ErrUnexpectedValue)
		assert.Equal(t, "boom", typed.Cause)
	}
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

	var typed errorfieldsstream.DeniedError
	require.True(t, errors.As(err, &typed))
	require.NotNil(t, typed.Details)
	assert.Equal(t, []string{"no access to k"}, typed.Details.Reasons)
	assert.Equal(t, "req-stream", typed.RequestID)
}

// A cause's details must not reach the wire when the outer error has another code.
func TestWebrpcErrorBodyDropsCauseDetails(t *testing.T) {
	err := errorfieldsstream.ErrWebrpcInternalError.WithCause(errorfieldsstream.ErrDenied.WithDetails(errorfieldsstream.DeniedDetails{Reasons: []string{"secret"}}))
	rec := httptest.NewRecorder()
	errorfieldsstream.RespondWithError(rec, err)
	assert.NotContains(t, rec.Body.String(), "details")
	assert.NotContains(t, rec.Body.String(), "secret")
}

func TestRespondWithErrorWritesDetailsAndStatus(t *testing.T) {
	rec := httptest.NewRecorder()
	errorfieldsstream.RespondWithError(rec, errorfieldsstream.ErrDenied.WithDetails(errorfieldsstream.DeniedDetails{Reasons: []string{"nope"}}))
	assert.Equal(t, errorfieldsstream.ErrDenied.HTTPStatus, rec.Code)
	assert.Contains(t, rec.Body.String(), `"reasons":["nope"]`)
}

type failWith struct {
	*server.TestServer
	err error
}

func (f failWith) SendOne(ctx context.Context, one *server.Simple) error { return f.err }

// OnError edits reach the wire for plain, pointer, wrapped and non-webrpc errors, and never touch the sentinel.
func TestOnErrorEditsReachWireForAllErrorShapes(t *testing.T) {
	denied := server.ErrUnexpectedValue.WithDetails(server.UnexpectedValueDetails{})
	for name, tc := range map[string]struct {
		err    error
		status int
		name   string
		cause  string
	}{
		"plain":         {server.ErrWebrpcBadRequest, 400, "WebrpcBadRequest", ""},
		"pointer":       {&server.ErrWebrpcInternalError, 500, "WebrpcInternalError", ""},
		"wrapped":       {fmt.Errorf("ctx: %w", server.ErrWebrpcBadRequest), 400, "WebrpcBadRequest", ""},
		"non-webrpc":    {errors.New("boom"), 400, "WebrpcEndpoint", "boom"},
		"typed":         {denied, 400, "UnexpectedValue", ""},
		"typed wrapped": {fmt.Errorf("ctx: %w", denied), 400, "UnexpectedValue", ""},
	} {
		t.Run(name, func(t *testing.T) {
			h := server.NewTestApiServer(failWith{&server.TestServer{}, tc.err}, &server.Options{
				OnError: func(r *http.Request, e *server.WebrpcError) { e.RequestID = "rid" },
			})
			rec := httptest.NewRecorder()
			req := httptest.NewRequest("POST", "/rpc/TestApi/SendOne", bytes.NewReader([]byte(`{"one":{"id":1,"name":""}}`)))
			req.Header.Set("Content-Type", "application/json")
			h.ServeHTTP(rec, req)
			assert.Equal(t, tc.status, rec.Code)
			var body map[string]any
			require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
			assert.Equal(t, tc.name, body["error"])
			assert.Equal(t, "rid", body["requestId"])
			if tc.cause != "" {
				assert.Equal(t, tc.cause, body["cause"])
			}
		})
	}
	assert.Empty(t, server.ErrWebrpcBadRequest.RequestID)
	assert.Empty(t, denied.RequestID)
	assert.Empty(t, server.ErrUnexpectedValue.RequestID)
}

// An OnError hook that swaps the error must not send the replaced error's details.
func TestOnErrorReplacingErrorDropsOldDetails(t *testing.T) {
	h := server.NewTestApiServer(failWith{&server.TestServer{}, server.ErrUnexpectedValue.WithDetails(server.UnexpectedValueDetails{})}, &server.Options{
		OnError: func(r *http.Request, e *server.WebrpcError) { *e = server.ErrWebrpcInternalError },
	})
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/rpc/TestApi/SendOne", bytes.NewReader([]byte(`{"one":{"id":1,"name":""}}`)))
	req.Header.Set("Content-Type", "application/json")
	h.ServeHTTP(rec, req)
	assert.Equal(t, 500, rec.Code)
	var body map[string]any
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	assert.Equal(t, "WebrpcInternalError", body["error"])
	assert.NotContains(t, body, "details")
}
