package tests

import (
	"go/importer"
	"go/token"
	"go/types"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Type-checks the generated package, since reflect cannot see the blank field's effect on ==.
func TestGeneratedWebrpcErrorIsNotComparable(t *testing.T) {
	pkg := importGeneratedClient(t)

	obj := pkg.Scope().Lookup("WebrpcError")
	require.NotNil(t, obj, "WebrpcError must be generated")
	assert.False(t, types.Comparable(obj.Type()), "WebrpcError must not be comparable: use errors.Is / errors.As")
}

// The deprecated WebRPCError must stay an alias, so old callers keep compiling.
func TestGeneratedWebRPCErrorIsAlias(t *testing.T) {
	pkg := importGeneratedClient(t)

	obj, ok := pkg.Scope().Lookup("WebRPCError").(*types.TypeName)
	require.True(t, ok, "WebRPCError must be generated as a type name")
	assert.True(t, obj.IsAlias(), "WebRPCError must be an alias of WebrpcError")
}

func importGeneratedClient(t *testing.T) *types.Package {
	t.Helper()
	pkg, err := importer.ForCompiler(token.NewFileSet(), "source", nil).Import("github.com/webrpc/webrpc/tests/client")
	require.NoError(t, err)
	return pkg
}
