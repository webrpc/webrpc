package gen

import (
	"testing"
	"testing/fstest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/webrpc/webrpc/schema/ridl"
)

func TestGoAliasEncodingTarget(t *testing.T) {
	const src = `webrpc = v1
name = t
version = v1

enum Status: uint32
  - ON

type Big: bigint
type BigAgain: Big
type Ts: timestamp
type State: Status
type Plain: string
type Overridden: bigint
  + go.type = int64
type ViaOverride: Overridden
type Aliased: bigint
  + go.alias = BigInt
`
	s, err := ridl.NewParser(fstest.MapFS{"t.ridl": {Data: []byte(src)}}, "/", "t.ridl").Parse()
	require.NoError(t, err)

	target := func(name string) *aliasEncodingTarget {
		return goAliasEncodingTarget(s.GetTypeByName(name))
	}
	assert.Equal(t, &aliasEncodingTarget{Kind: "bigint"}, target("Big"))
	assert.Equal(t, &aliasEncodingTarget{Kind: "bigint"}, target("BigAgain"))
	assert.Equal(t, &aliasEncodingTarget{Kind: "timestamp"}, target("Ts"))
	assert.Equal(t, &aliasEncodingTarget{Kind: "enum", Name: "Status"}, target("State"))
	assert.Nil(t, target("Plain"))
	assert.Nil(t, target("Overridden"))
	assert.Nil(t, target("ViaOverride"))
	assert.Nil(t, target("Aliased"))
	assert.Nil(t, goAliasEncodingTarget(s.GetTypeByName("Status")))
}
