package ridl

import (
	"testing"
	"testing/fstest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/webrpc/webrpc/schema"
)

func parseStringWithWarnings(src string) (*schema.WebRPCSchema, []string, error) {
	fsys := fstest.MapFS{
		"main.ridl": {Data: []byte(src)},
	}
	p := NewParser(fsys, "/", "main.ridl")
	s, err := p.Parse()
	return s, p.Warnings(), err
}

const annotationsRIDLHeader = `webrpc = v1
name = example
version = v0.0.1
basepath = /rpc

struct PingRequest
  - x: uint64

struct PingResponse
  - status: bool
`

func TestRIDLMethodAnnotationsNewSyntax(t *testing.T) {
	s, warnings, err := parseStringWithWarnings(annotationsRIDLHeader + `
service Example
  - Ping(PingRequest) => (PingResponse)
    + @internal
    + @auth = admin
    + @auth2 = "cookies,authorization"
    + @rateLimit = 100
    + GET /ping
`)
	require.NoError(t, err)
	assert.Empty(t, warnings)

	ping := s.Services[0].Methods[0]
	require.Contains(t, ping.Annotations, "internal")
	require.Contains(t, ping.Annotations, "auth")
	require.Contains(t, ping.Annotations, "auth2")
	require.Contains(t, ping.Annotations, "rateLimit")
	assert.Equal(t, "admin", ping.Annotations["auth"].Value)
	assert.Equal(t, "cookies,authorization", ping.Annotations["auth2"].Value)
	assert.Equal(t, "100", ping.Annotations["rateLimit"].Value)
	assert.Empty(t, ping.Annotations["internal"].Value)

	require.Len(t, ping.Routes, 1)
	assert.Equal(t, "GET", ping.Routes[0].Verb)
	assert.Empty(t, ping.Routes[0].Success)
}

func TestRIDLMethodAnnotationsBareValue(t *testing.T) {
	s, warnings, err := parseStringWithWarnings(annotationsRIDLHeader + `
service Example
  - Ping(PingRequest) => (PingResponse)
    + @ratelimit = 12rpm
    + @headers = X-Access-Key,S2S,Cookies
    + @public
`)
	require.NoError(t, err)
	assert.Empty(t, warnings)

	ping := s.Services[0].Methods[0]
	assert.Equal(t, "12rpm", ping.Annotations["ratelimit"].Value)
	assert.Equal(t, "X-Access-Key,S2S,Cookies", ping.Annotations["headers"].Value)
	assert.Empty(t, ping.Annotations["public"].Value)
}

// The documented below-method form, comments included.
func TestRIDLMethodAnnotationsTargetSyntax(t *testing.T) {
	s, warnings, err := parseStringWithWarnings(annotationsRIDLHeader + `
service ExampleService
  - Ping()
    + @deprecated # comment
    + @ratelimit = 12rpm # comment
    + @string2 = "Very Long Here" # comment
`)
	require.NoError(t, err)
	assert.Empty(t, warnings)

	ping := s.Services[0].Methods[0]
	assert.Empty(t, ping.Annotations["deprecated"].Value)
	assert.Equal(t, "12rpm", ping.Annotations["ratelimit"].Value)
	assert.Equal(t, "Very Long Here", ping.Annotations["string2"].Value)
}

func TestRIDLMethodAnnotationsQuotedValueEscapeHatch(t *testing.T) {
	s, warnings, err := parseStringWithWarnings(annotationsRIDLHeader + `
service Example
  - Ping(PingRequest) => (PingResponse)
    + @deprecated = "Use GetUserV2 instead."
    + @padded = " leading and trailing "
    + @hashTag = "value with # comment look"
`)
	require.NoError(t, err)
	assert.Empty(t, warnings)

	ping := s.Services[0].Methods[0]
	assert.Equal(t, "Use GetUserV2 instead.", ping.Annotations["deprecated"].Value)
	assert.Equal(t, " leading and trailing ", ping.Annotations["padded"].Value)
	assert.Equal(t, "value with # comment look", ping.Annotations["hashTag"].Value)
}

func TestRIDLMethodAnnotationsCommentPlacement(t *testing.T) {
	s, _, err := parseStringWithWarnings(annotationsRIDLHeader + `
service Example
  # ping does ping things
  - Ping(PingRequest) => (PingResponse)
    + @internal
  - Status(PingRequest) => (PingResponse)
`)
	require.NoError(t, err)

	assert.Equal(t, []string{"ping does ping things"}, s.Services[0].Methods[0].Comments)
	assert.Empty(t, s.Services[0].Methods[1].Comments)
}

func TestRIDLMethodAnnotationWithoutMethodError(t *testing.T) {
	_, _, err := parseStringWithWarnings(annotationsRIDLHeader + `
service Example
  + @internal
  - Ping(PingRequest) => (PingResponse)
`)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "annotation must be declared under a service method")
}

func TestRIDLMethodAnnotationDuplicateNewSyntaxError(t *testing.T) {
	_, _, err := parseStringWithWarnings(annotationsRIDLHeader + `
service Example
  - Ping(PingRequest) => (PingResponse)
    + @internal
    + @internal
`)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "duplicate annotation type: internal")
}

func TestRIDLMethodAnnotationsOnePerLineError(t *testing.T) {
	_, _, err := parseStringWithWarnings(annotationsRIDLHeader + `
service Example
  - Ping(PingRequest) => (PingResponse)
    + @public @cache = 60
`)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "unexpected '@': one annotation per line")
}

func TestRIDLMethodAnnotationColonSeparatorError(t *testing.T) {
	for _, line := range []string{
		"+ @internal:",
		"+ @auth:admin",
	} {
		t.Run(line, func(t *testing.T) {
			_, _, err := parseStringWithWarnings(annotationsRIDLHeader + `
service Example
  - Ping(PingRequest) => (PingResponse)
    ` + line + `
`)
			require.Error(t, err)
			assert.Contains(t, err.Error(), "expecting '=' before the annotation value")
		})
	}
}

func TestRIDLMethodAnnotationsBareValueKeepsBackslashes(t *testing.T) {
	s, warnings, err := parseStringWithWarnings(annotationsRIDLHeader + `
service Example
  - Ping(PingRequest) => (PingResponse)
    + @path = C:\temp
    + @glob = foo\bar
    + @trailing = C:\
`)
	require.NoError(t, err)
	assert.Empty(t, warnings)

	ping := s.Services[0].Methods[0]
	assert.Equal(t, `C:\temp`, ping.Annotations["path"].Value)
	assert.Equal(t, `foo\bar`, ping.Annotations["glob"].Value)
	assert.Equal(t, `C:\`, ping.Annotations["trailing"].Value)
}

func TestRIDLMethodAnnotationEqualsThenNewlineError(t *testing.T) {
	_, _, err := parseStringWithWarnings(annotationsRIDLHeader + `
service Example
  - Ping(PingRequest) => (PingResponse)
    + @auth =
    + @internal
`)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "expecting value after '=' in annotation '@auth'")
	assert.NotContains(t, err.Error(), "expecting token")
}

func TestRIDLMethodAnnotationEqualsThenCommentError(t *testing.T) {
	_, _, err := parseStringWithWarnings(annotationsRIDLHeader + `
service Example
  - Ping(PingRequest) => (PingResponse)
    + @path = # C:\temp
`)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "expecting value after '=' in annotation '@path'")
	assert.NotContains(t, err.Error(), "quote values containing spaces")
}

func TestRIDLMethodAnnotationsBareMultiWordValueError(t *testing.T) {
	_, _, err := parseStringWithWarnings(annotationsRIDLHeader + `
service Example
  - Ping(PingRequest) => (PingResponse)
    + @label = Very Long Here
`)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "quote values containing spaces")
}

func TestRIDLMethodAnnotationTrailingComment(t *testing.T) {
	s, _, err := parseStringWithWarnings(annotationsRIDLHeader + `
service Example
  - Ping(PingRequest) => (PingResponse)
    + @auth = admin # only admins
    + @see = "https://a.com/#frag"
    + @label = "hello é and more"
`)
	require.NoError(t, err)

	ping := s.Services[0].Methods[0]
	assert.Equal(t, "admin", ping.Annotations["auth"].Value)
	assert.Equal(t, "https://a.com/#frag", ping.Annotations["see"].Value)
	assert.Equal(t, "hello é and more", ping.Annotations["label"].Value)
}

func TestRIDLSuccessBeforeBetweenAfterRoutes(t *testing.T) {
	for _, tc := range []struct {
		name string
		ridl string
	}{
		{
			name: "before",
			ridl: `
  - Ping(PingRequest) => (PingResponse)
    + success 200|201
    + GET /ping
    + POST /pings
`,
		},
		{
			name: "between",
			ridl: `
  - Ping(PingRequest) => (PingResponse)
    + GET /ping
    + success 200|201
    + POST /pings
`,
		},
		{
			name: "after",
			ridl: `
  - Ping(PingRequest) => (PingResponse)
    + GET /ping
    + POST /pings
    + success 200|201
`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, warnings, err := parseStringWithWarnings(annotationsRIDLHeader + `
service Example
` + tc.ridl)
			require.NoError(t, err)
			assert.Empty(t, warnings)

			ping := s.Services[0].Methods[0]
			require.Len(t, ping.Routes, 2)
			assert.Equal(t, []int{200, 201}, ping.Routes[0].Success)
			assert.Equal(t, []int{200, 201}, ping.Routes[1].Success)
		})
	}
}

func TestRIDLSuccessWithoutRoutesError(t *testing.T) {
	_, _, err := parseStringWithWarnings(annotationsRIDLHeader + `
service Example
  - Ping(PingRequest) => (PingResponse)
    + success 200
`)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "'+ success' requires at least one route on method 'Ping'")
}

func TestRIDLSuccessDuplicateMethodLevelError(t *testing.T) {
	_, _, err := parseStringWithWarnings(annotationsRIDLHeader + `
service Example
  - Ping(PingRequest) => (PingResponse)
    + GET /ping
    + success 200
    + success 201
`)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "method 'Ping' already declares '+ success'")
}

func TestRIDLMethodAnnotationOnProxyMethod(t *testing.T) {
	s, warnings, err := parseStringWithWarnings(annotationsRIDLHeader + `
service Example
  - proxy ContactsService.GetContact
    + @internal
`)
	require.NoError(t, err)
	assert.Empty(t, warnings)

	method := s.Services[0].Methods[0]
	require.Contains(t, method.Annotations, "internal")
}

func TestRIDLMethodAnnotationMissingNameError(t *testing.T) {
	_, _, err := parseStringWithWarnings(annotationsRIDLHeader + `
service Example
  - proxy ContactsService.GetContact
    + @
`)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "expecting annotation name after '@'")
}

func TestRIDLMethodAnnotationLastMethodBeforeNextService(t *testing.T) {
	s, warnings, err := parseStringWithWarnings(annotationsRIDLHeader + `
service Example
  - Ping(PingRequest) => (PingResponse)
    + @internal

service Second
  - Pong(PingRequest) => (PingResponse)
`)
	require.NoError(t, err)
	assert.Empty(t, warnings)

	require.Len(t, s.Services, 2)
	require.Contains(t, s.Services[0].Methods[0].Annotations, "internal")
	assert.Empty(t, s.Services[1].Methods[0].Annotations)
}

func TestRIDLMethodAnnotationMissingSeparatorError(t *testing.T) {
	_, _, err := parseStringWithWarnings(annotationsRIDLHeader + `
service Example
  - Ping(PingRequest) => (PingResponse)
    + @auth admin
`)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "expecting '=' before the annotation value, e.g. '+ @auth = admin'")
}

func TestRIDLMethodAnnotationEmptyValueAtEOFError(t *testing.T) {
	t.Run("new syntax", func(t *testing.T) {
		_, _, err := parseStringWithWarnings(annotationsRIDLHeader + `
service Example
  - Ping(PingRequest) => (PingResponse)
    + @auth =`)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "expecting value after '=' in annotation '@auth'")
	})
}

// Above-method annotations were removed; each old form is a hard error that points to ridlfmt.
func TestRIDLAboveMethodAnnotationsError(t *testing.T) {
	for _, line := range []string{
		"@internal",
		"@auth:admin",
		`@deprecated:"Use PingV2 instead."`,
		"@success:201",
	} {
		t.Run(line, func(t *testing.T) {
			_, _, err := parseStringWithWarnings(annotationsRIDLHeader + "\nservice Example\n  " + line + "\n  - Ping(PingRequest) => (PingResponse)\n")
			require.Error(t, err)
			assert.Contains(t, err.Error(), "annotations above a method are no longer supported")
			assert.Contains(t, err.Error(), "ridlfmt -w main.ridl")
			assert.Contains(t, err.Error(), "https://github.com/webrpc/ridlfmt/releases")
		})
	}
}

func TestRIDLAboveMethodAnnotationImportedFileError(t *testing.T) {
	fsys := fstest.MapFS{
		"main.ridl": {Data: []byte(`webrpc = v1
name = example
version = v0.0.1
basepath = /rpc

import
- types.ridl

service Example
  - Ping() => (ok: bool)
`)},
		"types.ridl": {Data: []byte(`webrpc = v1
name = types
version = v0.0.1

service TypesService
  @internal
  - Ping() => (ok: bool)
`)},
	}

	_, err := NewParser(fsys, "/", "main.ridl").Parse()
	require.Error(t, err)
	assert.Contains(t, err.Error(), "annotations above a method are no longer supported")
}
