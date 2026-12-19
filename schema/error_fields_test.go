package schema

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const errorFieldsJSONTypes = `"types": [
  {"kind": "struct", "name": "ErrorIssue", "fields": [{"name": "message", "type": "string"}]}
]`

func errorFieldsSchema(errorFields, errors, types string) string {
	if types == "" {
		types = errorFieldsJSONTypes
	}
	return `{"webrpc": "v1", "name": "test", ` + types + `,
  "errorFields": [` + errorFields + `],
  "errors": [` + errors + `]}`
}

func TestParseSchemaJSONErrorFields(t *testing.T) {
	tt := []struct {
		name        string
		schema      string
		wantErrText string // empty with a valid schema
	}{
		{
			name:   "valid global field and detail",
			schema: errorFieldsSchema(`{"name": "requestId", "type": "string"}`, `{"code": 1001, "name": "InvalidPayload", "message": "Invalid payload", "httpStatus": 400, "details": [{"name": "issues", "type": "[]ErrorIssue"}]}`, ""),
		},
		{
			name:   "two errors may share a detail name with different types",
			schema: errorFieldsSchema("", `{"code": 1001, "name": "A", "message": "a", "httpStatus": 400, "details": [{"name": "x", "type": "string"}]}, {"code": 1002, "name": "B", "message": "b", "httpStatus": 400, "details": [{"name": "x", "type": "int64"}]}`, ""),
		},
		{
			name:        "reserved global field",
			schema:      errorFieldsSchema(`{"name": "status", "type": "string"}`, "", ""),
			wantErrText: "field name 'status' in error block is reserved",
		},
		{
			name:   "a detail may reuse a base key name, it lives in its own object",
			schema: errorFieldsSchema("", `{"code": 1001, "name": "InvalidPayload", "message": "m", "httpStatus": 400, "details": [{"name": "msg", "type": "string"}, {"name": "status", "type": "string"}, {"name": "Message", "type": "string"}, {"name": "withCause", "type": "string"}]}`, ""),
		},
		{
			name:   "a detail may reuse a global field name",
			schema: errorFieldsSchema(`{"name": "requestId", "type": "string"}`, `{"code": 1001, "name": "InvalidPayload", "message": "m", "httpStatus": 400, "details": [{"name": "requestId", "type": "string"}]}`, ""),
		},
		{
			name:   "a detail may be named error, the details type has no Error method",
			schema: errorFieldsSchema("", `{"code": 1001, "name": "InvalidPayload", "message": "m", "httpStatus": 400, "details": [{"name": "error", "type": "string"}]}`, ""),
		},
		{
			name:        "details type clashes with a schema type",
			schema:      errorFieldsSchema("", `{"code": 1001, "name": "InvalidPayload", "message": "m", "httpStatus": 400, "details": [{"name": "issues", "type": "[]ErrorIssue"}]}`, `"types": [{"kind": "struct", "name": "InvalidPayloadDetails", "fields": [{"name": "a", "type": "string"}]}, {"kind": "struct", "name": "ErrorIssue", "fields": [{"name": "message", "type": "string"}]}]`),
			wantErrText: "clashes with the details of error 'InvalidPayload'",
		},
		{
			name:        "error Go type clashes with a schema type",
			schema:      errorFieldsSchema("", `{"code": 1001, "name": "InvalidPayload", "message": "m", "httpStatus": 400, "details": [{"name": "issues", "type": "string"}]}`, `"types": [{"kind": "struct", "name": "InvalidPayloadError", "fields": [{"name": "a", "type": "string"}]}]`),
			wantErrText: "clashes with the Go type of error 'InvalidPayload'",
		},
		{
			name:        "type named like the generic detailed error",
			schema:      errorFieldsSchema("", `{"code": 1001, "name": "InvalidPayload", "message": "m", "httpStatus": 400, "details": [{"name": "issues", "type": "string"}]}`, `"types": [{"kind": "struct", "name": "WebrpcDetailedError", "fields": [{"name": "a", "type": "string"}]}]`),
			wantErrText: "clashes with the generated generic error type",
		},
		{
			name:        "reserved global name, which collides with WebrpcError.Name",
			schema:      errorFieldsSchema(`{"name": "name", "type": "string"}`, "", ""),
			wantErrText: "field name 'name' in error block is reserved",
		},
		{
			name:        "global field named details would shadow the details object",
			schema:      errorFieldsSchema(`{"name": "details", "type": "string"}`, "", ""),
			wantErrText: "field name 'details' in error block is reserved",
		},
		{
			name:        "global json key details is reserved",
			schema:      errorFieldsSchema(`{"name": "info", "type": "string", "meta": [{"json": "Details"}]}`, "", ""),
			wantErrText: "json name 'Details' of field 'info' in error block is reserved",
		},
		{
			name:        "global Go name collides with a generated method",
			schema:      errorFieldsSchema(`{"name": "unwrap", "type": "string"}`, "", ""),
			wantErrText: "collides with the generated Go member Unwrap",
		},
		{
			name:        "global json key is reserved",
			schema:      errorFieldsSchema(`{"name": "trace", "type": "string", "meta": [{"json": "Cause"}]}`, "", ""),
			wantErrText: "json name 'Cause' of field 'trace' in error block is reserved",
		},
		{
			name:        "global json key message shadows Error.message in TypeScript",
			schema:      errorFieldsSchema(`{"name": "note", "type": "string", "meta": [{"json": "message"}]}`, "", ""),
			wantErrText: "json name 'message' of field 'note' in error block is reserved",
		},
		{
			name:        "two details share a json key",
			schema:      errorFieldsSchema("", `{"code": 1001, "name": "InvalidPayload", "message": "m", "httpStatus": 400, "details": [{"name": "a", "type": "string", "meta": [{"json": "wire"}]}, {"name": "b", "type": "string", "meta": [{"json": "WIRE"}]}]}`, ""),
			wantErrText: "duplicate field name 'WIRE' in error 'InvalidPayload'",
		},
		{
			name:   "detail json key renames a field to a free key",
			schema: errorFieldsSchema("", `{"code": 1001, "name": "InvalidPayload", "message": "m", "httpStatus": 400, "details": [{"name": "label", "type": "string", "meta": [{"json": "reason"}]}]}`, ""),
		},
		{
			name:        "json = - is no error field name",
			schema:      errorFieldsSchema(`{"name": "traceId", "type": "string", "meta": [{"json": "-"}]}`, "", ""),
			wantErrText: "invalid json name '-'",
		},
		{
			name:        "two global fields share a Go name",
			schema:      errorFieldsSchema(`{"name": "traceId", "type": "string"}, {"name": "other", "type": "string", "meta": [{"go.field.name": "TraceID"}]}`, "", ""),
			wantErrText: "share the Go name TraceID",
		},
		{
			name:        "two details share a Go name",
			schema:      errorFieldsSchema("", `{"code": 1001, "name": "A", "message": "a", "httpStatus": 400, "details": [{"name": "a", "type": "string"}, {"name": "b", "type": "string", "meta": [{"go.field.name": "A"}]}]}`, ""),
			wantErrText: "share the Go name A",
		},
		{
			name:        "global go.tag.json renames the key",
			schema:      errorFieldsSchema(`{"name": "traceId", "type": "string", "meta": [{"go.tag.json": "other"}]}`, "", ""),
			wantErrText: "go.tag.json key 'other' differs from the wire name 'traceId'",
		},
		{
			name:        "detail go.tag.json renames the key",
			schema:      errorFieldsSchema("", `{"code": 1001, "name": "A", "message": "a", "httpStatus": 400, "details": [{"name": "a", "type": "string", "meta": [{"go.tag.json": "b"}]}]}`, ""),
			wantErrText: "go.tag.json key 'b' differs from the wire name 'a'",
		},
		{
			name:   "go.tag.json with the wire key and options is fine",
			schema: errorFieldsSchema(`{"name": "traceId", "type": "string", "meta": [{"go.tag.json": "traceId,omitempty"}]}`, "", ""),
		},
		{
			name:        "global go.tag.json = - would drop the field from Go's JSON",
			schema:      errorFieldsSchema(`{"name": "traceId", "type": "string", "meta": [{"go.tag.json": "-"}]}`, "", ""),
			wantErrText: "error fields and details must be sent",
		},
		{
			name:        "detail go.tag.json = - would drop the field from Go's JSON",
			schema:      errorFieldsSchema("", `{"code": 1001, "name": "A", "message": "a", "httpStatus": 400, "details": [{"name": "a", "type": "string", "meta": [{"go.tag.json": "-"}]}]}`, ""),
			wantErrText: "error fields and details must be sent",
		},
		{
			name:        "global go.field.name must be exported",
			schema:      errorFieldsSchema(`{"name": "traceId", "type": "string", "meta": [{"go.field.name": "traceID"}]}`, "", ""),
			wantErrText: "go.field.name 'traceID' of field 'traceId' in",
		},
		{
			name:        "detail go.field.name must be a Go identifier",
			schema:      errorFieldsSchema("", `{"code": 1001, "name": "A", "message": "a", "httpStatus": 400, "details": [{"name": "a", "type": "string", "meta": [{"go.field.name": "Trace-ID"}]}]}`, ""),
			wantErrText: "go.field.name 'Trace-ID' of field 'a' in",
		},
		{
			name:        "detail go.field.name must not start with a digit",
			schema:      errorFieldsSchema("", `{"code": 1001, "name": "A", "message": "a", "httpStatus": 400, "details": [{"name": "a", "type": "string", "meta": [{"go.field.name": "1Trace"}]}]}`, ""),
			wantErrText: "go.field.name '1Trace' of field 'a' in",
		},
		{
			name:        "global field of type file",
			schema:      errorFieldsSchema(`{"name": "blob", "type": "file"}`, "", ""),
			wantErrText: "uses the file type",
		},
		{
			name:        "detail of type []file",
			schema:      errorFieldsSchema("", `{"code": 1001, "name": "A", "message": "a", "httpStatus": 400, "details": [{"name": "blobs", "type": "[]file"}]}`, ""),
			wantErrText: "uses the file type",
		},
		{
			name:        "detail of a struct that holds a file",
			schema:      errorFieldsSchema("", `{"code": 1001, "name": "A", "message": "a", "httpStatus": 400, "details": [{"name": "wrap", "type": "Wrap"}]}`, `"types": [{"kind": "struct", "name": "Wrap", "fields": [{"name": "inner", "type": "map<string,file>"}]}]`),
			wantErrText: "uses the file type",
		},
		{
			name:        "detail names a type that does not exist",
			schema:      errorFieldsSchema("", `{"code": 1001, "name": "InvalidPayload", "message": "m", "httpStatus": 400, "details": [{"name": "issues", "type": "[]Missing"}]}`, ""),
			wantErrText: "Missing",
		},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ParseSchemaJSON([]byte(tc.schema))
			if tc.wantErrText == "" {
				require.NoError(t, err)
				return
			}
			assert.ErrorContains(t, err, tc.wantErrText)
		})
	}
}

func TestErrorFieldGoName(t *testing.T) {
	tt := []struct {
		name  string
		field *TypeField
		want  string
	}{
		{name: "requestId", field: &TypeField{Name: "requestId"}, want: "RequestID"},
		{name: "userId", field: &TypeField{Name: "userId"}, want: "UserID"},
		{name: "plain name", field: &TypeField{Name: "hint"}, want: "Hint"},
		{name: "go.field.name wins", field: &TypeField{Name: "requestId", TypeExtra: TypeExtra{Meta: []TypeFieldMeta{{"go.field.name": "ReqID"}}}}, want: "ReqID"},
	}
	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, errorFieldGoName(tc.field))
		})
	}
	assert.Equal(t, "RequestId", fieldGoName(&TypeField{Name: "requestId"}), "struct fields keep Id")
}
