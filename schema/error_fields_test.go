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
			name:        "reserved detail",
			schema:      errorFieldsSchema("", `{"code": 1001, "name": "InvalidPayload", "message": "m", "httpStatus": 400, "details": [{"name": "msg", "type": "string"}]}`, ""),
			wantErrText: "field name 'msg' in error 'InvalidPayload' is reserved",
		},
		{
			name:        "detail reuses global field",
			schema:      errorFieldsSchema(`{"name": "requestId", "type": "string"}`, `{"code": 1001, "name": "InvalidPayload", "message": "m", "httpStatus": 400, "details": [{"name": "requestId", "type": "string"}]}`, ""),
			wantErrText: "reuses the name of a global error field",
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
			name:        "reserved detail message, which collides with Error.message",
			schema:      errorFieldsSchema("", `{"code": 1001, "name": "InvalidPayload", "message": "m", "httpStatus": 400, "details": [{"name": "Message", "type": "string"}]}`, ""),
			wantErrText: "field name 'Message' in error 'InvalidPayload' is reserved",
		},
		{
			name:        "detail Go name collides with a generated method",
			schema:      errorFieldsSchema("", `{"code": 1001, "name": "InvalidPayload", "message": "m", "httpStatus": 400, "details": [{"name": "withCause", "type": "string"}]}`, ""),
			wantErrText: "collides with the generated Go member WithCause",
		},
		{
			name:        "global Go name collides with a generated method",
			schema:      errorFieldsSchema(`{"name": "unwrap", "type": "string"}`, "", ""),
			wantErrText: "collides with the generated Go member Unwrap",
		},
		{
			name:        "detail json key is reserved",
			schema:      errorFieldsSchema("", `{"code": 1001, "name": "InvalidPayload", "message": "m", "httpStatus": 400, "details": [{"name": "detail", "type": "string", "meta": [{"json": "status"}]}]}`, ""),
			wantErrText: "json name 'status' of field 'detail' in error 'InvalidPayload' is reserved",
		},
		{
			name:        "global json key is reserved",
			schema:      errorFieldsSchema(`{"name": "trace", "type": "string", "meta": [{"json": "Cause"}]}`, "", ""),
			wantErrText: "json name 'Cause' of field 'trace' in error block is reserved",
		},
		{
			name:        "detail json key reuses a global json key",
			schema:      errorFieldsSchema(`{"name": "requestId", "type": "string"}`, `{"code": 1001, "name": "InvalidPayload", "message": "m", "httpStatus": 400, "details": [{"name": "trace", "type": "string", "meta": [{"json": "requestId"}]}]}`, ""),
			wantErrText: "field 'trace' in error 'InvalidPayload' reuses the name of a global error field",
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
