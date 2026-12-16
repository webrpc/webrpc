package tests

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
			rpcErr.RequestId = "req-123"
		},
	}))
	defer srv.Close()

	t.Run("client reads fields and details", func(t *testing.T) {
		c := client.NewTestApiClient(srv.URL, http.DefaultClient)
		err := c.SendOne(context.Background(), &client.Simple{Id: 1})

		require.True(t, errors.Is(err, client.ErrUnexpectedValue))
		var rpcErr client.WebrpcError
		require.True(t, errors.As(err, &rpcErr))
		assert.Equal(t, "req-123", rpcErr.RequestId)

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
	sent.RequestId = "req-1"

	raw, err := json.Marshal(sent)
	require.NoError(t, err)

	var got server.WebrpcError
	require.NoError(t, json.Unmarshal(raw, &got))
	assert.Equal(t, "req-1", got.RequestId)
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

	var details server.UnexpectedValueDetails
	assert.False(t, errors.As(server.ErrUnexpectedValue, &details))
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
	assert.Equal(t, "req-9", out.WebrpcError.RequestId)

	var details server.UnexpectedValueDetails
	require.True(t, errors.As(out.WebrpcError, &details))
	assert.Equal(t, "required", details.Issues[0].Code)
}
