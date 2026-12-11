package tests

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/webrpc/webrpc/tests/client"
	"github.com/webrpc/webrpc/tests/server"
)

// excerptOf is the rule under test: a text of 200 code points or fewer is
// whole; a longer one is its first 200 code points and then its length.
func excerptOf(text string) string {
	runes := []rune(text)
	if len(runes) <= 200 {
		return text
	}
	return string(runes[:200]) + fmt.Sprintf("\u2026 (%d chars)", len(runes))
}

// decoderError is the decoder's own error at the end of err's chain.
func decoderError(err error) error {
	for {
		next := errors.Unwrap(err)
		if next == nil {
			return err
		}
		err = next
	}
}

// A decoder's message can quote a bad value whole. The cause of the client's
// error holds an excerpt of that message, and errors.Is and errors.As still
// reach the decoder's error (#743).
func TestClientDecoderMessageExcerpt(t *testing.T) {
	long := strings.Repeat("x", 1000) + "TAIL"
	nines := strings.Repeat("9", 1000)

	for _, tc := range []struct {
		name   string
		status int
		body   string
		call   func(c client.TestApiRestClient) error
		prefix string
		long   bool
		// typeError is set when the decoder's error is a *json.UnmarshalTypeError.
		typeError bool
	}{
		{
			name: "a bigint", status: 200, body: `{"id":"` + long + `","n":"1"}`,
			prefix: "failed to unmarshal JSON response body: ", long: true,
		},
		{
			name: "a bigint of two-byte characters", status: 200, body: `{"id":"` + strings.Repeat("\u00e9", 600) + `TAIL","n":"1"}`,
			prefix: "failed to unmarshal JSON response body: ", long: true,
		},
		{
			name: "a number out of range", status: 200, body: `{"item":{"id":` + nines + `,"name":"n"}}`,
			call: func(c client.TestApiRestClient) error {
				_, err := c.RpcMethod(context.Background(), 1)
				return err
			},
			prefix: "failed to unmarshal JSON response body: ", long: true, typeError: true,
		},
		{
			name: "an error body", status: 500, body: `{"error":"WebrpcEndpoint","code":` + nines + `}`,
			prefix: "failed to unmarshal server error: ", long: true, typeError: true,
		},
		{
			// A short message is whole, with no marker.
			name: "a short value", status: 200, body: `{"id":"nope","n":"1"}`,
			prefix: "failed to unmarshal JSON response body: ",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(tc.status)
				w.Write([]byte(tc.body))
			}))
			defer srv.Close()

			c := client.NewTestApiRestClient(srv.URL, srv.Client())
			var err error
			if tc.call != nil {
				err = tc.call(c)
			} else {
				_, _, err = c.EchoBigInt(context.Background(), client.NewBigInt(1), client.NewBigInt(1))
			}
			require.ErrorIs(t, err, client.ErrWebrpcBadResponse)
			var rpcErr client.WebRPCError
			require.ErrorAs(t, err, &rpcErr)

			// The decoder's error is still there, whole.
			decoder := decoderError(err)
			assert.ErrorIs(t, err, decoder)
			if tc.typeError {
				var typeErr *json.UnmarshalTypeError
				require.ErrorAs(t, err, &typeErr)
				assert.Contains(t, typeErr.Value, nines)
			}

			assert.Equal(t, tc.prefix+excerptOf(decoder.Error()), rpcErr.Cause)
			assert.True(t, utf8.ValidString(rpcErr.Cause))
			if !tc.long {
				assert.NotContains(t, rpcErr.Cause, "\u2026")
				return
			}
			assert.Greater(t, len(decoder.Error()), 1000)
			assert.Contains(t, rpcErr.Cause, fmt.Sprintf("\u2026 (%d chars)", utf8.RuneCountInString(decoder.Error())))
			for _, text := range []string{rpcErr.Cause, err.Error(), fmt.Sprintf("%v", err), fmt.Sprintf("%+v", err)} {
				assert.NotContains(t, text, "TAIL")
				assert.NotContains(t, text, strings.Repeat("9", 201))
				assert.LessOrEqual(t, utf8.RuneCountInString(text), 400)
			}
		})
	}
}

// The server's own error for a request it can't decode quotes an excerpt of
// the bad value too: in a JSON body, and in a path or query param (#743).
func TestServerDecoderMessageExcerpt(t *testing.T) {
	srv := httptest.NewServer(server.NewTestApiRestServer(server.NewTestRESTServer()))
	defer srv.Close()

	cause := func(t *testing.T, method, path, body string) string {
		t.Helper()
		req, err := http.NewRequest(method, srv.URL+path, bytes.NewBufferString(body))
		require.NoError(t, err)
		req.Header.Set("Content-Type", "application/json")
		resp, err := srv.Client().Do(req)
		require.NoError(t, err)
		defer resp.Body.Close()
		raw, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		require.Equal(t, http.StatusBadRequest, resp.StatusCode, string(raw))
		var rpcErr struct {
			Cause string `json:"cause"`
		}
		require.NoError(t, json.Unmarshal(raw, &rpcErr))
		return rpcErr.Cause
	}

	long := strings.Repeat("x", 600) + "TAIL"

	t.Run("a JSON body", func(t *testing.T) {
		const prefix = "failed to unmarshal request data: "
		got := cause(t, http.MethodPost, "/rpc/TestApiRest/RpcMethod", `{"id":`+strings.Repeat("9", 1000)+`}`)
		require.True(t, strings.HasPrefix(got, prefix), got)
		message := strings.TrimPrefix(got, prefix)
		require.Regexp(t, `\x{2026} \(1\d\d\d chars\)$`, message)
		assert.Equal(t, 200, utf8.RuneCountInString(message[:strings.Index(message, "\u2026")]))
		assert.NotContains(t, message, strings.Repeat("9", 201))

		// A short message is whole.
		assert.NotContains(t, cause(t, http.MethodPost, "/rpc/TestApiRest/RpcMethod", `{"id":"nope"}`), "\u2026")
	})

	t.Run("a path param", func(t *testing.T) {
		assert.Equal(t, `invalid path param 'id': "nope" is not a valid bigint`, cause(t, http.MethodGet, "/rpc/items/big/nope?n=1", ""))
		assert.Equal(t,
			"invalid path param 'id': "+strconv.Quote(excerptOf(long))+" is not a valid bigint",
			cause(t, http.MethodGet, "/rpc/items/big/"+long+"?n=1", ""))
	})

	t.Run("a query param", func(t *testing.T) {
		query := url.Values{"str": {"s"}, "num": {"1"}, "flag": {"true"}, "fl": {"1"}, "status": {"AVAILABLE"}, "tags": {"a"}}
		query.Set("ts", long)
		assert.Equal(t,
			"invalid query param 'ts': "+strconv.Quote(excerptOf(long))+" is not a valid timestamp",
			cause(t, http.MethodGet, "/rpc/items/echo/params?"+query.Encode(), ""))
	})
}
