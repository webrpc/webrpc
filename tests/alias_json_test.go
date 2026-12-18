package tests

//go:generate webrpc-gen -schema=./schema/alias_json.ridl -target=golang -pkg=aliasjson -out=./aliasjson/aliasjson.gen.go

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/webrpc/webrpc/tests/aliasjson"
)

// A defined type does not inherit methods, so an alias of bigint, timestamp
// or an enum must carry the wire encoding of its target itself.
func TestAliasJSONWireFormat(t *testing.T) {
	v, wire := aliasjson.SampleValues()
	b, err := json.Marshal(v)
	require.NoError(t, err)
	assert.JSONEq(t, wire, string(b))
}

func TestAliasJSONRoundTrip(t *testing.T) {
	want, _ := aliasjson.SampleValues()
	b, err := json.Marshal(want)
	require.NoError(t, err)

	var got aliasjson.Values
	require.NoError(t, json.Unmarshal(b, &got))
	assert.Equal(t, want, got)
}
