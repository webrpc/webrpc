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

func TestKotlinPropertyCollisions(t *testing.T) {
	for _, tc := range []struct {
		name, schema, want string
	}{
		{
			"struct fields",
			"struct Item\n  - HTTPStatus: uint32\n  - http_status: uint32\n",
			"field Item.HTTPStatus and field Item.http_status both generate the property httpStatus",
		},
		{
			"plural acronym",
			"struct Item\n  - userIDs: []uint64\n  - user_ids: []uint64\n",
			"field Item.userIDs and field Item.user_ids both generate the property userIds",
		},
		{
			"arguments",
			"service Items\n  - Get(APIKey: string, api_key: string)\n",
			"argument APIKey of Items.Get and argument api_key of Items.Get both generate the property apiKey",
		},
		{
			"outputs",
			"service Items\n  - Get() => (userID: uint64, user_id: uint64)\n",
			"output userID of Items.Get and output user_id of Items.Get both generate the property userId",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fsys := fstest.MapFS{"schema.ridl": {Data: []byte("webrpc = v1\nname = test\nversion = v1.0.0\nbasepath = /rpc\n\n" + tc.schema)}}
			s, err := ridl.NewParser(fsys, "/", "schema.ridl").Parse()
			if err != nil {
				t.Fatal(err)
			}
			_, err = Generate(s, "kotlin", &Config{TemplateOptions: map[string]any{"client": ""}})
			if err == nil || !strings.Contains(err.Error(), "kotlin generator error: "+tc.want) {
				t.Fatalf("expected diagnostic containing %q, got %v", tc.want, err)
			}
		})
	}
}
