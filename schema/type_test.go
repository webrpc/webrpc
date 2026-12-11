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
			name: "json collides with another field name",
			fields: `[
				{"name": "a", "type": "string", "meta": [{"json": "foo"}]},
				{"name": "foo", "type": "string"}
			]`,
			want: "detected duplicate json name 'foo'",
		},
		{
			name: "two fields share json, one with go.tag.json options",
			fields: `[
				{"name": "a", "type": "string", "meta": [{"json": "wire"}, {"go.tag.json": "wire,omitempty"}]},
				{"name": "b", "type": "string", "meta": [{"json": "wire"}]}
			]`,
			want: "detected duplicate json name 'wire'",
		},
		{
			name: "case-insensitive json collision",
			fields: `[
				{"name": "userId", "type": "string"},
				{"name": "other", "type": "string", "meta": [{"json": "userid"}, {"go.tag.json": "userid,omitempty"}]}
			]`,
			want: "detected duplicate json name 'userid'",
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
			name: "distinct json names, one with go.tag.json options",
			fields: `[
				{"name": "a", "type": "string", "meta": [{"json": "alpha"}, {"go.tag.json": "alpha,omitempty"}]},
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

// go.tag.json carries Go struct tag options. Its key, the part before the first
// comma, must be the field's wire name: with another key, or none, Go would use
// a JSON key no other target knows.
func TestGoTagJSONKey(t *testing.T) {
	parse := func(fields, services string) error {
		input := fmt.Sprintf(`{
			"webrpc": "v1",
			"name": "test",
			"version": "v1.0.0",
			"basepath": "/rpc",
			"types": [{"kind": "struct", "name": "User", "fields": %s}],
			"services": %s
		}`, fields, services)
		_, err := ParseSchemaJSON([]byte(input))
		return err
	}
	field := func(name, meta string) string {
		return fmt.Sprintf(`[{"name": %q, "type": "string", "meta": %s}]`, name, meta)
	}

	rejectCases := []struct {
		name string
		meta string
		want string
	}{
		{
			name: "key differs from the field name",
			meta: `[{"go.tag.json": "created_at"}]`,
			want: "schema error: go.tag.json key 'created_at' differs from the wire name 'createdAt' in field 'createdAt' in type 'User': go.tag.json can't rename a field; use '+ json = created_at' to rename it for every target",
		},
		{
			name: "key with options differs from the field name",
			meta: `[{"go.tag.json": "created_at,omitempty"}]`,
			want: "go.tag.json key 'created_at' differs from the wire name 'createdAt' in field 'createdAt' in type 'User'",
		},
		{
			name: "key differs from the json name",
			meta: `[{"json": "created"}, {"go.tag.json": "created_at,omitempty"}]`,
			want: "go.tag.json key 'created_at' differs from the wire name 'created' in field 'createdAt' in type 'User': go.tag.json can't rename a field; use '+ json = created_at' to rename it for every target",
		},
		{
			name: "key differs from a json name declared after it",
			meta: `[{"go.tag.json": "createdAt,omitempty"}, {"json": "created_at"}]`,
			want: "go.tag.json key 'createdAt' differs from the wire name 'created_at'",
		},
		{
			name: "key differs only by case",
			meta: `[{"go.tag.json": "CreatedAt"}]`,
			want: "go.tag.json key 'CreatedAt' differs from the wire name 'createdAt'",
		},
		{
			name: "key that is no json name",
			meta: `[{"go.tag.json": "created-at,omitempty"}]`,
			want: "go.tag.json key 'created-at' differs from the wire name 'createdAt' in field 'createdAt' in type 'User': go.tag.json can't rename a field; make its key 'createdAt'",
		},
		{
			name: "key on a field left out with json = -",
			meta: `[{"json": "-"}, {"go.tag.json": "created_at"}]`,
			want: "go.tag.json key 'created_at' names a field that '+ json = -' leaves out of JSON in field 'createdAt' in type 'User': go.tag.json can't rename a field; use '+ json = created_at' to rename it for every target",
		},
		{
			name: "key that is no json name on a field left out with json = -",
			meta: `[{"json": "-"}, {"go.tag.json": "created-at"}]`,
			want: "go.tag.json key 'created-at' names a field that '+ json = -' leaves out of JSON in field 'createdAt' in type 'User': use '+ go.tag.json = -' to leave it out of Go's JSON too",
		},
		{
			name: "dash with options is a literal key",
			meta: `[{"go.tag.json": "-,omitempty"}]`,
			want: "go.tag.json '-,omitempty' is the literal JSON key '-' in Go in field 'createdAt' in type 'User': use '+ go.tag.json = -', without a comma, to leave the field out of Go's JSON",
		},
		{
			name: "empty key",
			meta: `[{"go.tag.json": ",omitempty"}]`,
			want: "schema error: go.tag.json ',omitempty' has no key in field 'createdAt' in type 'User': write the key, '+ go.tag.json = createdAt,omitempty'. Without a key Go names it 'CreatedAt'; to keep that name in every target, use '+ json = CreatedAt' with '+ go.tag.json = CreatedAt,omitempty'. To leave the field out of Go's JSON, use '+ go.tag.json = -'",
		},
		{
			name: "empty key with a json name and several options",
			meta: `[{"json": "created_at"}, {"go.tag.json": ",omitempty,string"}]`,
			want: "go.tag.json ',omitempty,string' has no key in field 'createdAt' in type 'User': write the key, '+ go.tag.json = created_at,omitempty,string'. Without a key Go names it 'CreatedAt'; to keep that name in every target, use '+ json = CreatedAt' with '+ go.tag.json = CreatedAt,omitempty,string'.",
		},
		{
			name: "empty key with go.field.name",
			meta: `[{"go.field.name": "Created"}, {"go.tag.json": ",omitzero"}]`,
			want: "Without a key Go names it 'Created'; to keep that name in every target, use '+ json = Created' with '+ go.tag.json = Created,omitzero'.",
		},
		{
			name: "empty value",
			meta: `[{"go.tag.json": ""}]`,
			want: "go.tag.json '' has no key in field 'createdAt' in type 'User': write the key, '+ go.tag.json = createdAt'.",
		},
		{
			name: "empty key on a field left out with json = -",
			meta: `[{"json": "-"}, {"go.tag.json": ",omitempty"}]`,
			want: "go.tag.json ',omitempty' has no key in field 'createdAt' in type 'User': '+ json = -' leaves the field out of JSON; use '+ go.tag.json = -' to leave it out of Go's JSON too",
		},
		{
			name: "dash with a trailing comma is a literal key",
			meta: `[{"go.tag.json": "-,"}]`,
			want: "go.tag.json '-,' is the literal JSON key '-' in Go",
		},
	}
	for _, tc := range rejectCases {
		t.Run("reject/"+tc.name, func(t *testing.T) {
			err := parse(field("createdAt", tc.meta), "[]")
			require.Error(t, err)
			assert.ErrorContains(t, err, tc.want)
		})
	}

	allowCases := []struct {
		name string
		meta string
	}{
		{name: "key is the field name", meta: `[{"go.tag.json": "createdAt,omitempty"}]`},
		{name: "key is the json name", meta: `[{"json": "created_at"}, {"go.tag.json": "created_at,omitempty"}]`},
		{name: "key is a json name declared after it", meta: `[{"go.tag.json": "created_at,omitempty"}, {"json": "created_at"}]`},
		{name: "key without options", meta: `[{"json": "created_at"}, {"go.tag.json": "created_at"}]`},
		{name: "options are free", meta: `[{"go.tag.json": "createdAt,omitzero,format:unix"}]`},
		{name: "dash hides the field in Go", meta: `[{"go.tag.json": "-"}]`},
		{name: "dash on a field left out with json = -", meta: `[{"json": "-"}, {"go.tag.json": "-"}]`},
		{name: "other go tags may differ", meta: `[{"go.tag.db": "created_at"}, {"go.tag.other": "x,y"}]`},
	}
	for _, tc := range allowCases {
		t.Run("allow/"+tc.name, func(t *testing.T) {
			require.NoError(t, parse(field("createdAt", tc.meta), "[]"))
		})
	}

	// A method argument's Go request or response struct carries the same tag.
	service := func(inMeta, outMeta string) string {
		return fmt.Sprintf(`[{"name": "Users", "methods": [{"name": "Find",
			"inputs": [{"name": "userId", "type": "string", "meta": %s}],
			"outputs": [{"name": "ok", "type": "bool", "meta": %s}]}]}]`, inMeta, outMeta)
	}
	t.Run("reject/input argument", func(t *testing.T) {
		err := parse("[]", service(`[{"go.tag.json": "user_id,omitempty"}]`, "[]"))
		require.Error(t, err)
		assert.ErrorContains(t, err, "schema error: go.tag.json key 'user_id' differs from the wire name 'userId' in input argument 'userId' of method 'Find' in service 'Users': go.tag.json can't rename a field; use '+ json = user_id' to rename it for every target")
	})
	t.Run("reject/output", func(t *testing.T) {
		err := parse("[]", service("[]", `[{"json": "okay"}, {"go.tag.json": "ok"}]`))
		require.Error(t, err)
		assert.ErrorContains(t, err, "go.tag.json key 'ok' differs from the wire name 'okay' in output 'ok' of method 'Find' in service 'Users'")
	})
	t.Run("reject/argument go.tag.json that is no string", func(t *testing.T) {
		err := parse("[]", service(`[{"go.tag.json": 1}]`, "[]"))
		require.Error(t, err)
		assert.ErrorContains(t, err, "invalid go.tag.json type 'float64' in input argument 'userId' of method 'Find' in service 'Users': must be string")
	})
	t.Run("reject/argument with an empty key", func(t *testing.T) {
		err := parse("[]", service(`[{"go.tag.json": ",omitempty"}]`, "[]"))
		require.Error(t, err)
		assert.ErrorContains(t, err, "schema error: go.tag.json ',omitempty' has no key in input argument 'userId' of method 'Find' in service 'Users': write the key, '+ go.tag.json = userId,omitempty'")
	})
	t.Run("allow/arguments", func(t *testing.T) {
		require.NoError(t, parse("[]", service(`[{"go.tag.json": "userId,omitempty"}]`, `[{"json": "okay"}, {"go.tag.json": "okay,omitempty"}]`)))
	})
}

// JSONName, which external templates call since v0.58, is the wire name: the
// json meta or else the field name, also for a field that go.tag.json hides.
func TestTypeFieldJSONName(t *testing.T) {
	for _, tc := range []struct {
		meta []TypeFieldMeta
		want string
	}{
		{nil, "createdAt"},
		{[]TypeFieldMeta{{"json": "created_at"}, {"go.tag.json": "created_at,omitempty"}}, "created_at"},
		{[]TypeFieldMeta{{"go.tag.json": "-"}}, "createdAt"},
		{[]TypeFieldMeta{{"json": "-"}}, "-"},
	} {
		field := &TypeField{Name: "createdAt", TypeExtra: TypeExtra{Meta: tc.meta}}
		assert.Equal(t, tc.want, field.JSONName())
		assert.Equal(t, tc.want, field.SchemaJSONName())
	}
}
