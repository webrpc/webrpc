package stream

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A stream body that ends in the middle of a line was cut off: the client
// reports a lost stream, not a finished one, and drops the partial line.
func TestClientStreamEndsMidLine(t *testing.T) {
	for _, tc := range []struct {
		name string
		tail string
		want error
	}{
		{"cut off inside a message", `{"key":"k","se`, ErrWebrpcStreamLost},
		{"a whole message without its newline", `{"key":"k","seq":2}`, ErrWebrpcStreamLost},
		{"ends after a full line", "", ErrWebrpcStreamFinished},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/x-ndjson")
				w.Write([]byte("{\"key\":\"k\",\"seq\":1}\n" + tc.tail))
			}))
			defer srv.Close()

			stream, err := NewStreamClient(srv.URL, srv.Client()).Watch(context.Background(), WatchRequest{Key: "k", Count: 1})
			require.NoError(t, err)
			first, err := stream.Read()
			require.NoError(t, err)
			assert.Equal(t, uint32(1), first.Seq)

			last, err := stream.Read()
			assert.ErrorIs(t, err, tc.want)
			assert.Nil(t, last)
			if tc.tail != "" {
				assert.ErrorContains(t, err, "stream ended mid-line")
			}
		})
	}
}
