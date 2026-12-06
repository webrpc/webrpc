package schema_test

import (
	"testing"
	"testing/fstest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/webrpc/webrpc/schema"
	"github.com/webrpc/webrpc/schema/ridl"
)

// TestAliasTypesFromJSON checks that a JSON schema parses aliases of map and
// list types, and aliases of those aliases, the same way RIDL does (#590).
func TestAliasTypesFromJSON(t *testing.T) {
	fsys := fstest.MapFS{"test.ridl": {Data: []byte(`webrpc = v1

name = aliases
version = v1.0.0
basepath = /rpc

type Inner: map<string,string>
type Outer: Inner
type Names: []string
type MoreNames: Names
type Nested: map<string,[]Outer>

service Aliases
  - Get() => (o: Outer, n: MoreNames, x: Nested)
`)}}
	fromRIDL, err := ridl.NewParser(fsys, "/", "test.ridl").Parse()
	require.NoError(t, err)

	data, err := fromRIDL.ToJSON()
	require.NoError(t, err)
	fromJSON, err := schema.ParseSchemaJSON([]byte(data))
	require.NoError(t, err)

	inner := fromJSON.GetTypeByName("Inner")
	require.NotNil(t, inner.Type.Map, "alias Inner: map type not parsed")
	assert.Equal(t, schema.T_String, inner.Type.Map.Value.Type)
	outer := fromJSON.GetTypeByName("Outer")
	require.NotNil(t, outer.Type.Alias, "alias Outer: aliased type not parsed")
	assert.Same(t, inner, outer.Type.Alias.Type)
	require.NotNil(t, fromJSON.GetTypeByName("Names").Type.List, "alias Names: list type not parsed")

	// RIDL sets empty Comments where JSON has none; that is not a type difference.
	for _, typ := range append(fromRIDL.Types, fromJSON.Types...) {
		typ.Comments = nil
	}
	assert.Equal(t, fromRIDL.Types, fromJSON.Types)
}

// TestSelectiveImportAliasChain checks that selectively importing an alias whose
// underlying alias is not imported keeps the resolved type from its defining
// schema rather than failing validation in the importing schema's scope (#590).
func TestSelectiveImportAliasChain(t *testing.T) {
	fsys := fstest.MapFS{
		"definitions.ridl": {Data: []byte(`webrpc = v1

name = definitions
version = v1.0.0
basepath = /rpc

type Inner: string
type Outer: Inner
`)},
		"service.ridl": {Data: []byte(`webrpc = v1

name = service
version = v1.0.0
basepath = /rpc

import ./definitions.ridl
  - Outer

service EchoService
  - Echo(arg: Outer) => (result: Outer)
`)},
	}

	s, err := ridl.NewParser(fsys, "/", "service.ridl").Parse()
	require.NoError(t, err)

	outer := s.GetTypeByName("Outer")
	require.NotNil(t, outer)
	require.NotNil(t, outer.Type)
	assert.Equal(t, schema.T_Alias, outer.Type.Type)
	require.NotNil(t, outer.Type.Alias)
	assert.Equal(t, "Inner", outer.Type.Alias.Name)
	require.NotNil(t, outer.Type.Alias.Type)
	require.NotNil(t, outer.Type.Alias.Type.Type)
	assert.Equal(t, schema.T_String, outer.Type.Alias.Type.Type.Type)
}

func TestAliasUnknownTypeFromJSON(t *testing.T) {
	_, err := schema.ParseSchemaJSON([]byte(`{
		"webrpc": "v1",
		"name": "aliases",
		"version": "v1.0.0",
		"types": [
			{"kind": "alias", "name": "MissingAlias", "type": "NoSuchType"}
		],
		"services": []
	}`))
	assert.ErrorContains(t, err, "invalid type")
	assert.ErrorContains(t, err, "NoSuchType")
}
