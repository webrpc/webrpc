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
			name:        "detail Go name collides with the Error method of the details type",
			schema:      errorFieldsSchema("", `{"code": 1001, "name": "InvalidPayload", "message": "m", "httpStatus": 400, "details": [{"name": "error", "type": "string"}]}`, ""),
			wantErrText: "collides with the Error method",
		},
		{
			name:        "details type clashes with a schema type",
			schema:      errorFieldsSchema("", `{"code": 1001, "name": "InvalidPayload", "message": "m", "httpStatus": 400, "details": [{"name": "issues", "type": "[]ErrorIssue"}]}`, `"types": [{"kind": "struct", "name": "InvalidPayloadDetails", "fields": [{"name": "a", "type": "string"}]}, {"kind": "struct", "name": "ErrorIssue", "fields": [{"name": "message", "type": "string"}]}]`),
			wantErrText: "clashes with the details of error 'InvalidPayload'",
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
