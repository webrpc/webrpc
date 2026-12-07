package schema

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRequiredFields(t *testing.T) {
	tests := []struct {
		name   string
		fields []*TypeField
		want   []*TypeField
	}{
		{
			name: "one field is required",
			fields: []*TypeField{
				{
					Name: "Name",
					Type: &VarType{
						Type: T_String,
					},
					TypeExtra: TypeExtra{Optional: false},
				},
				{
					Name: "Phone number",
					Type: &VarType{
						Type: T_String,
					},
					TypeExtra: TypeExtra{Optional: true},
				},
			},
			want: []*TypeField{
				{
					Name: "Name",
					Type: &VarType{
						Type: T_String,
					},
					TypeExtra: TypeExtra{Optional: false},
				},
			},
		},
		{
			name: "all fields are optional",
			fields: []*TypeField{
				{
					Name: "Name",
					Type: &VarType{
						Type: T_String,
					},
					TypeExtra: TypeExtra{Optional: true},
				},
			},
			want: []*TypeField{},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ty := &Type{Fields: tt.fields}
			assert.Equal(t, tt.want, ty.RequiredFields())
		})
	}
}

func TestServiceAndTypeNameInitialLetterJSON(t *testing.T) {
	for _, svcName := range []string{"users", "_Internal", "Écho", "écho", "Дерево"} {
		t.Run("service/"+svcName, func(t *testing.T) {
			input := fmt.Sprintf(`{
				"webrpc": "v1",
				"name": "test",
				"version": "v1.0.0",
				"basepath": "/v1",
				"services": [{"name": %q, "methods": [{"name": "Ping", "inputs": [], "outputs": []}]}]
			}`, svcName)
			_, err := ParseSchemaJSON([]byte(input))
			assert.EqualError(t, err, fmt.Sprintf("schema error: service name must start with upper case: '%s'", svcName))
		})
	}

	for _, typName := range []string{"user", "_Hidden", "Éclair", "élan", "Дерево"} {
		t.Run("type/"+typName, func(t *testing.T) {
			input := fmt.Sprintf(`{
				"webrpc": "v1",
				"name": "test",
				"version": "v1.0.0",
				"types": [{"kind": "struct", "name": %q, "fields": []}]
			}`, typName)
			_, err := ParseSchemaJSON([]byte(input))
			assert.EqualError(t, err, fmt.Sprintf("schema error: type name must start with upper case for '%s'", typName))
		})
	}

	t.Run("valid service with lowercase method", func(t *testing.T) {
		input := `{
			"webrpc": "v1",
			"name": "test",
			"version": "v1.0.0",
			"basepath": "/v1",
			"services": [{"name": "Users", "methods": [{"name": "ping", "inputs": [], "outputs": []}]}]
		}`
		_, err := ParseSchemaJSON([]byte(input))
		require.NoError(t, err)
	})
}

func TestCyclicTypeAliasJSON(t *testing.T) {
	input := `{
		"webrpc": "v1",
		"name": "test",
		"version": "v1.0.0",
		"basepath": "/v1",
		"types": [
			{"kind": "alias", "name": "A", "type": "B"},
			{"kind": "alias", "name": "B", "type": "A"}
		],
		"services": [{
			"name": "Bad",
			"methods": [{
				"name": "Get",
				"inputs": [{"name": "id", "type": "A"}],
				"outputs": [],
				"routes": [{"verb": "GET", "path": "/items/{id}"}]
			}]
		}]
	}`
	_, err := ParseSchemaJSON([]byte(input))
	assert.ErrorContains(t, err, "cyclic type alias")
	assert.ErrorContains(t, err, "A -> B -> A")
}
