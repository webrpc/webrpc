package ridl

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestSyntaxError(t *testing.T) {
	syntaxErrors := []string{
		`





		####

		####


		namex = myapi`,
		`name`,
		`name = myapi$`,
		`name = myapi1
			name = myapi2`,
		`
				webrpc = v1
				name = foo
				version = v1

				import -
			`,
		`
				webrpc = v1
				name = foo
				version = v1

				import
				$
			`,
	}

	for i := range syntaxErrors {
		_, err := parseString(syntaxErrors[i])
		assert.Error(t, err)
	}
}

func TestServiceAnnotationNoHang(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want string
	}{
		{
			name: "at-space route verb under method (#704)",
			src: `webrpc = v1
name = x
version = v1.0.0
basepath = /rpc

service S
  - Get(id: uint64) => (name: string)
    @ GET /items/{id}
`,
			want: "expecting annotation name immediately after '@'",
		},
		{
			name: "bare at-sign at EOF",
			src: `webrpc = v1
name = x
version = v1.0.0
basepath = /rpc

service S
  - Ping()
    @`,
			want: "expecting annotation name after '@'",
		},
		{
			name: "valid annotation followed by bare at-sign",
			src: `webrpc = v1
name = x
version = v1.0.0
basepath = /rpc

service S
  @public @
  - Ping()
`,
			want: "expecting annotation name after '@'",
		},
		{
			name: "at-sign followed by punctuation",
			src: `webrpc = v1
name = x
version = v1.0.0
basepath = /rpc

service S
  - Ping()
    @/items
`,
			want: "expecting annotation name after '@'",
		},
		{
			name: "plus-at with space before verb",
			src: `webrpc = v1
name = x
version = v1.0.0
basepath = /rpc

service S
  - Get(id: uint64) => (name: string)
    + @ GET /items/{id}
`,
			want: "expecting annotation name after '@'",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			done := make(chan error, 1)
			go func() {
				_, err := parseString(tc.src)
				done <- err
			}()

			select {
			case err := <-done:
				assert.Error(t, err)
				assert.ErrorContains(t, err, tc.want)
			case <-time.After(2 * time.Second):
				t.Fatalf("parser hung on %q", tc.name)
			}
		})
	}
}
