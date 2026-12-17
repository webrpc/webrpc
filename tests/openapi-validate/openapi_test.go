package openapivalidate

import (
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/stretchr/testify/require"
)

func TestOpenAPIWireSpecIsValid(t *testing.T) {
	doc, err := openapi3.NewLoader().LoadFromFile("../openapi/wire.gen.yaml")
	require.NoError(t, err)
	require.NoError(t, doc.Validate(t.Context()))
	for _, name := range []string{"Status", "Color"} {
		for _, v := range doc.Components.Schemas[name].Value.Enum {
			require.IsType(t, "", v, name)
		}
	}
	require.Contains(t, doc.Components.Schemas["Extra"].Value.Required, "null")
}
