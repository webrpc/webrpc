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
