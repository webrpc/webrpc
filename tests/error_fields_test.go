package tests

//go:generate webrpc-gen -schema=./schema/error_fields.ridl -target=golang -pkg=errorfields -client -out=./errorfields/errorfields.gen.go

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

	t.Run("wire keeps fields flat next to base keys", func(t *testing.T) {
		resp, err := http.Post(srv.URL+"/rpc/TestApi/SendOne", "application/json", bytes.NewReader([]byte(`{"one":{"id":1,"name":""}}`)))
		require.NoError(t, err)
		defer resp.Body.Close()

		var body map[string]any
		require.NoError(t, json.NewDecoder(resp.Body).Decode(&body))
		assert.Equal(t, "UnexpectedValue", body["error"])
		assert.Equal(t, "req-123", body["requestId"])
		assert.Contains(t, body, "issues")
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

func TestWebrpcErrorUnsetRequiredDetailsSendNull(t *testing.T) {
	raw, err := json.Marshal(server.ErrUnexpectedValue.WithDetails(server.UnexpectedValueDetails{}))
	require.NoError(t, err)
	assert.Contains(t, string(raw), `"issues":null`)
}

func TestWebrpcErrorWithoutDetailsKeepsBaseJSON(t *testing.T) {
	raw, err := json.Marshal(server.ErrUnexpectedValue)
	require.NoError(t, err)
	assert.NotContains(t, string(raw), "issues")
}

// An unset details reads as its zero value, in process and after the wire.
func TestErrorsAsUnsetDetailsMatchesWire(t *testing.T) {
	var details server.UnexpectedValueDetails
	require.True(t, errors.As(server.ErrUnexpectedValue, &details))
	assert.Nil(t, details.Issues)

	raw, err := json.Marshal(server.ErrUnexpectedValue)
	require.NoError(t, err)
	var got server.WebrpcError
	require.NoError(t, json.Unmarshal(raw, &got))
	require.True(t, errors.As(got, &details))

	assert.False(t, errors.As(server.ErrRateLimited, &details))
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

// Optional-only details that are all empty would leave a dangling comma.
func TestWebrpcErrorOptionalOnlyDetailsMarshalValidJSON(t *testing.T) {
	zero, empty := uint32(0), ""
	for _, details := range []errorfields.ThrottledDetails{{}, {RetryAfter: &zero, Hint: &empty}} {
		raw, err := json.Marshal(errorfields.ErrThrottled.WithDetails(details))
		require.NoError(t, err)
		require.True(t, json.Valid(raw), string(raw))
	}
}

func TestWithDetailsPanicsOnOtherErrorCode(t *testing.T) {
	assert.Panics(t, func() {
		server.ErrRateLimited.WithDetails(server.UnexpectedValueDetails{})
	})
}

// The stream reader decodes each error line into *WebrpcError, the same way.
func TestWebrpcErrorDetailsDecodeAsStreamLine(t *testing.T) {
	line := []byte(`{"webrpcError":{"error":"UnexpectedValue","code":8,"msg":"unexpected value","status":400,"requestId":"req-9","issues":[{"code":"required","message":"is required"}]}}`)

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

func TestRespondWithErrorRunsOnError(t *testing.T) {
	srv := server.NewTestApiServer(&server.TestServer{}, &server.Options{
		OnError: func(r *http.Request, rpcErr *server.WebrpcError) {
			rpcErr.RequestID = "req-m"
		},
	})
	rec := httptest.NewRecorder()
	srv.RespondWithError(rec, httptest.NewRequest(http.MethodPost, "/rpc/TestApi/SendOne", nil), server.ErrUnexpectedValue)

	var body map[string]any
	require.NoError(t, json.NewDecoder(rec.Body).Decode(&body))
	assert.Equal(t, "UnexpectedValue", body["error"])
	assert.Equal(t, "req-m", body["requestId"])
}
