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

func TestMapKeyValidationJSON(t *testing.T) {
	t.Run("struct as map key", func(t *testing.T) {
		input := `{
			"webrpc": "v1",
			"name": "test",
			"version": "v1.0.0",
			"types": [
				{"kind": "struct", "name": "Key", "fields": [{"name": "id", "type": "string"}]},
				{"kind": "struct", "name": "Holder", "fields": [{"name": "items", "type": "map<Key,string>"}]}
			]
		}`
		_, err := ParseSchemaJSON([]byte(input))
		require.Error(t, err)
		assert.ErrorContains(t, err, "map key must be")
	})

	t.Run("alias of enum as map key", func(t *testing.T) {
		input := `{
			"webrpc": "v1",
			"name": "test",
			"version": "v1.0.0",
			"types": [
				{"kind": "enum", "name": "Kind", "type": "string", "fields": [{"name": "A", "value": "a"}]},
				{"kind": "alias", "name": "KindAlias", "type": "Kind"},
				{"kind": "struct", "name": "Holder", "fields": [{"name": "items", "type": "map<KindAlias,string>"}]}
			]
		}`
		_, err := ParseSchemaJSON([]byte(input))
		require.NoError(t, err)
	})

	t.Run("alias of struct as map key", func(t *testing.T) {
		input := `{
			"webrpc": "v1",
			"name": "test",
			"version": "v1.0.0",
			"types": [
				{"kind": "struct", "name": "Key", "fields": [{"name": "id", "type": "string"}]},
				{"kind": "alias", "name": "KeyAlias", "type": "Key"},
				{"kind": "struct", "name": "Holder", "fields": [{"name": "items", "type": "map<KeyAlias,string>"}]}
			]
		}`
		_, err := ParseSchemaJSON([]byte(input))
		require.Error(t, err)
		assert.ErrorContains(t, err, "map key must be")
	})

	t.Run("invalid core type as map key", func(t *testing.T) {
		input := `{
			"webrpc": "v1",
			"name": "test",
			"version": "v1.0.0",
			"types": [
				{"kind": "struct", "name": "Holder", "fields": [{"name": "items", "type": "map<bool,string>"}]}
			]
		}`
		_, err := ParseSchemaJSON([]byte(input))
		require.Error(t, err)
		assert.ErrorContains(t, err, "map key must be")
	})

	t.Run("enum as map key", func(t *testing.T) {
		input := `{
			"webrpc": "v1",
			"name": "test",
			"version": "v1.0.0",
			"types": [
				{"kind": "enum", "name": "Kind", "type": "string", "fields": [{"name": "A", "value": "a"}]},
				{"kind": "struct", "name": "Holder", "fields": [{"name": "items", "type": "map<Kind,string>"}]}
			]
		}`
		_, err := ParseSchemaJSON([]byte(input))
		require.NoError(t, err)
	})
}

func TestStructDuplicateEffectiveJSONName(t *testing.T) {
	rejectCases := []struct {
		name   string
		fields string
		want   string
	}{
		{
			name: "go.tag.json collides with another field name",
			fields: `[
				{"name": "id", "type": "uint64"},
				{"name": "other", "type": "uint64", "meta": [{"go.tag.json": "id,omitempty"}]}
			]`,
			want: "detected duplicate json name 'id'",
		},
		{
			name: "two fields share go.tag.json",
			fields: `[
				{"name": "a", "type": "string", "meta": [{"go.tag.json": "wire,omitempty"}]},
				{"name": "b", "type": "string", "meta": [{"go.tag.json": "wire"}]}
			]`,
			want: "detected duplicate json name 'wire'",
		},
		{
			name: "json and go.tag.json collide",
			fields: `[
				{"name": "a", "type": "string", "meta": [{"json": "same"}]},
				{"name": "b", "type": "string", "meta": [{"go.tag.json": "same,omitempty"}]}
			]`,
			want: "detected duplicate json name 'same'",
		},
		{
			name: "json collides with another field even when go.tag.json differs",
			fields: `[
				{"name": "a", "type": "string", "meta": [{"json": "foo"}, {"go.tag.json": "bar"}]},
				{"name": "foo", "type": "string"}
			]`,
			want: "detected duplicate json name 'foo'",
		},
		{
			name: "go.tag.json collides with another field even when json differs",
			fields: `[
				{"name": "a", "type": "string", "meta": [{"json": "foo"}, {"go.tag.json": "bar"}]},
				{"name": "bar", "type": "string"}
			]`,
			want: "detected duplicate json name 'bar'",
		},
		{
			name: "case-insensitive go.tag.json collision",
			fields: `[
				{"name": "userId", "type": "string"},
				{"name": "other", "type": "string", "meta": [{"go.tag.json": "userid,omitempty"}]}
			]`,
			want: "detected duplicate json name 'userid'",
		},
		{
			name: "options-only go.tag.json uses go.field.name and collides",
			fields: `[
				{"name": "a", "type": "string", "meta": [{"go.field.name": "Shared"}, {"go.tag.json": ",omitempty"}]},
				{"name": "shared", "type": "string"}
			]`,
			want: "detected duplicate json name 'shared'",
		},
		{
			name: "literal dash via go.tag.json -,omitempty collides",
			fields: `[
				{"name": "a", "type": "string", "meta": [{"go.tag.json": "-,omitempty"}]},
				{"name": "b", "type": "string", "meta": [{"go.tag.json": "-,"}]}
			]`,
			want: "detected duplicate json name '-'",
		},
	}

	for _, tc := range rejectCases {
		t.Run("reject/"+tc.name, func(t *testing.T) {
			input := fmt.Sprintf(`{
				"webrpc": "v1",
				"name": "test",
				"version": "v1.0.0",
				"types": [{"kind": "struct", "name": "Item", "fields": %s}]
			}`, tc.fields)
			_, err := ParseSchemaJSON([]byte(input))
			require.Error(t, err)
			assert.ErrorContains(t, err, tc.want)
		})
	}

	allowCases := []struct {
		name   string
		fields string
	}{
		{
			name: "distinct json and go.tag.json",
			fields: `[
				{"name": "a", "type": "string", "meta": [{"go.tag.json": "alpha,omitempty"}]},
				{"name": "b", "type": "string", "meta": [{"json": "beta"}]}
			]`,
		},
		{
			name: "two omitted fields with json = -",
			fields: `[
				{"name": "secret1", "type": "string", "meta": [{"json": "-"}]},
				{"name": "secret2", "type": "string", "meta": [{"json": "-"}]}
			]`,
		},
		{
			name: "two omitted fields with go.tag.json = -",
			fields: `[
				{"name": "secret1", "type": "string", "meta": [{"go.tag.json": "-"}]},
				{"name": "secret2", "type": "string", "meta": [{"go.tag.json": "-"}]}
			]`,
		},
		{
			name: "go.tag.json with options only (,omitempty) uses Go field name (honoring go.field.name)",
			fields: `[
				{"name": "a", "type": "string", "meta": [{"json": "wire"}, {"go.field.name": "Alpha"}, {"go.tag.json": ",omitempty"}]},
				{"name": "b", "type": "string", "meta": [{"go.tag.json": "wire"}]}
			]`,
		},
		{
			name: "EqualFold semantics: I and İ are distinct in Go",
			fields: `[
				{"name": "a", "type": "string", "meta": [{"go.tag.json": "I"}]},
				{"name": "b", "type": "string", "meta": [{"go.tag.json": "İ"}]}
			]`,
		},
	}

	for _, tc := range allowCases {
		t.Run("allow/"+tc.name, func(t *testing.T) {
			input := fmt.Sprintf(`{
				"webrpc": "v1",
				"name": "test",
				"version": "v1.0.0",
				"types": [{"kind": "struct", "name": "Item", "fields": %s}]
			}`, tc.fields)
			_, err := ParseSchemaJSON([]byte(input))
			require.NoError(t, err)
		})
	}
}
