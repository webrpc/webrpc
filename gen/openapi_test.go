package gen

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v3"
)

func TestOpenAPIErrorFieldsAndDetails(t *testing.T) {
	s := parseCSharpTestSchema(t, `webrpc = v1
name = t
version = v1
basepath = /rpc

struct ErrorIssue
  - message: string

error
  - requestId: string
  - traceId?: string
    + json = trace

error 1001 InvalidPayload "Invalid payload" HTTP 400
  - issues: []ErrorIssue
  - hint?: string
    + json = tip

error 1002 Plain "Plain" HTTP 400

service Svc
  - Ping()
`)
	out, err := Generate(s, "openapi", &Config{TemplateOptions: map[string]interface{}{}})
	require.NoError(t, err)

	var doc struct {
		Components struct {
			Schemas map[string]struct {
				Required   []string                  `yaml:"required"`
				Properties map[string]map[string]any `yaml:"properties"`
			} `yaml:"schemas"`
		} `yaml:"components"`
	}
	require.NoError(t, yaml.Unmarshal([]byte(out.Code), &doc), out.Code)
	schemas := doc.Components.Schemas

	// Global fields sit flat on every error schema, under their wire name.
	for _, name := range []string{"ErrorInvalidPayload", "ErrorPlain", "ErrorWebrpcBadRoute"} {
		e, ok := schemas[name]
		require.True(t, ok, name)
		// A global field is never required: servers of other targets do not send it yet.
		assert.NotContains(t, e.Required, "requestId", name)
		assert.NotContains(t, e.Required, "trace", name)
		assert.Contains(t, e.Properties, "requestId", name)
		assert.Contains(t, e.Properties, "trace", name)
		assert.NotContains(t, e.Properties, "traceId", name)
	}

	// Details are a nested optional object.
	e := schemas["ErrorInvalidPayload"]
	assert.Equal(t, "#/components/schemas/InvalidPayloadDetails", e.Properties["details"]["$ref"])
	assert.NotContains(t, e.Required, "details")
	assert.NotContains(t, e.Properties, "issues")
	assert.NotContains(t, schemas["ErrorPlain"].Properties, "details")

	details, ok := schemas["InvalidPayloadDetails"]
	require.True(t, ok)
	assert.Equal(t, []string{"issues"}, details.Required)
	assert.Contains(t, details.Properties, "issues")
	assert.Contains(t, details.Properties, "tip")
	assert.NotContains(t, details.Properties, "hint")

	assert.NotContains(t, schemas, "ErrorInvalidPayloadWithDetails")
	assert.NotContains(t, schemas, "PlainDetails")
}

func TestOpenAPIStructFieldJSONNames(t *testing.T) {
	s := parseCSharpTestSchema(t, `webrpc = v1
name = t
version = v1
basepath = /rpc

struct Box
  - id: uint64
  - secret: string
    + json = -
  - label: string
    + json = renamed
  - note?: string
    + json = -

service Svc
  - Get() => (box: Box)
`)
	out, err := Generate(s, "openapi", &Config{TemplateOptions: map[string]interface{}{}})
	require.NoError(t, err)

	var doc struct {
		Components struct {
			Schemas map[string]struct {
				Required   []string                  `yaml:"required"`
				Properties map[string]map[string]any `yaml:"properties"`
			} `yaml:"schemas"`
		} `yaml:"components"`
	}
	require.NoError(t, yaml.Unmarshal([]byte(out.Code), &doc), out.Code)

	box, ok := doc.Components.Schemas["Box"]
	require.True(t, ok)
	assert.ElementsMatch(t, []string{"id", "renamed"}, box.Required)
	assert.Contains(t, box.Properties, "id")
	assert.Contains(t, box.Properties, "renamed")
	assert.NotContains(t, box.Properties, "label")
	assert.NotContains(t, box.Properties, "secret")
	assert.NotContains(t, box.Properties, "note")
	assert.NotContains(t, box.Properties, "-")
}
