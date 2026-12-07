package gen

import (
	"strings"
	"testing"
	"testing/fstest"

	"github.com/webrpc/webrpc/schema/ridl"
)

func TestKotlinErrorKindCollisions(t *testing.T) {
	for _, tc := range []struct {
		name, errors, want string
	}{
		{
			"acronym",
			`error 1001 InvalidHTTPRequest "invalid request" HTTP 400
error 1002 InvalidHttp_Request "invalid request" HTTP 400`,
			"error InvalidHTTPRequest and error InvalidHttp_Request both generate ErrorKind.INVALID_HTTP_REQUEST",
		},
		{
			"fallback",
			`error 1001 Unknown "unknown" HTTP 400`,
			"the generated fallback and error Unknown both generate ErrorKind.UNKNOWN",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fsys := fstest.MapFS{"schema.ridl": {Data: []byte("webrpc = v1\n" + tc.errors + "\n")}}
			s, err := ridl.NewParser(fsys, "/", "schema.ridl").Parse()
			if err != nil {
				t.Fatal(err)
			}
			_, err = Generate(s, "kotlin", &Config{TemplateOptions: map[string]any{"client": ""}})
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("expected diagnostic containing %q, got %v", tc.want, err)
			}
		})
	}
}
