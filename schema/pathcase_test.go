package schema

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPathCaseHelpers(t *testing.T) {
	tests := []struct {
		name     string
		pathCase string
		svcName  string
		mName    string
		wantSvc  string
		wantM    string
		wantPath string
	}{
		// literal ("")
		{"literal normal", "", "Example", "GetUser", "Example", "GetUser", "/v1/Example/GetUser"},
		{"literal acronyms", "", "URL", "getURL", "URL", "getURL", "/v1/URL/getURL"},

		// camelCase
		{"camel normal", PathCaseCamel, "Example", "GetUser", "example", "getUser", "/v1/example/getUser"},
		{"camel acronyms", PathCaseCamel, "URL", "GetURL", "uRL", "getURL", "/v1/uRL/getURL"},
		{"camel already lower", PathCaseCamel, "Example", "getURL", "example", "getURL", "/v1/example/getURL"},
		{"camel underscore", PathCaseCamel, "Example", "_ping", "example", "_ping", "/v1/example/_ping"},
		{"camel digit", PathCaseCamel, "Example", "2fa", "example", "2fa", "/v1/example/2fa"},
		{"camel non-ASCII", PathCaseCamel, "Example", "Écho", "example", "Écho", "/v1/example/Écho"},

		// PascalCase
		{"pascal normal", PathCasePascal, "Example", "getUser", "Example", "GetUser", "/v1/Example/GetUser"},
		{"pascal acronyms", PathCasePascal, "URL", "getURL", "URL", "GetURL", "/v1/URL/GetURL"},
		{"pascal already upper", PathCasePascal, "Example", "GetUser", "Example", "GetUser", "/v1/Example/GetUser"},
		{"pascal underscore", PathCasePascal, "Example", "_ping", "Example", "_ping", "/v1/Example/_ping"},
		{"pascal digit", PathCasePascal, "Example", "2fa", "Example", "2fa", "/v1/Example/2fa"},
		{"pascal non-ASCII", PathCasePascal, "Example", "écho", "Example", "écho", "/v1/Example/écho"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			s := &WebRPCSchema{BasePath: "/v1/", PathCase: tc.pathCase}
			svc := &Service{Name: tc.svcName, Schema: s}
			m := &Method{Name: tc.mName, Service: svc}
			assert.Equal(t, tc.wantSvc, ServiceRPCName(svc))
			assert.Equal(t, tc.wantM, MethodRPCName(m))
			assert.Equal(t, tc.wantPath, MethodRPCPath(m))
		})
	}

	t.Run("nil back-references fall back to literal", func(t *testing.T) {
		svc := &Service{Name: "Example"}
		m := &Method{Name: "GetUser", Service: svc}
		assert.Equal(t, "Example", ServiceRPCName(svc))
		assert.Equal(t, "GetUser", MethodRPCName(m))
		assert.Equal(t, "Example/GetUser", MethodRPCPath(m))

		orphan := &Method{Name: "GetUser"}
		assert.Equal(t, "GetUser", MethodRPCName(orphan))
		assert.Equal(t, "", MethodRPCPath(orphan))
		assert.Equal(t, "", ServiceRPCName(nil))
		assert.Equal(t, "", MethodRPCName(nil))
	})
}

func TestPathCaseNormalizationAndJSON(t *testing.T) {
	makeJSON := func(pcFragment string) []byte {
		return []byte(fmt.Sprintf(`{
			"webrpc": "v1",
			"name": "test",
			"version": "v1.0.0",
			"basepath": "/v1",
			%s
			"services": [{"name": "Example", "methods": [{"name": "GetUser", "inputs": [], "outputs": []}]}]
		}`, pcFragment))
	}

	validCases := []struct {
		name     string
		fragment string
		want     string
	}{
		{"omitted", ``, ""},
		{"empty string", `"pathcase": "",`, ""},
		{"json null", `"pathcase": null,`, ""},
		{"literal", `"pathcase": "literal",`, ""},
		{"Literal mixed", `"pathcase": "Literal",`, ""},
		{"camelCase", `"pathcase": "camelCase",`, PathCaseCamel},
		{"camelcase lower", `"pathcase": "camelcase",`, PathCaseCamel},
		{"CAMELCASE upper", `"pathcase": "CAMELCASE",`, PathCaseCamel},
		{"PascalCase", `"pathcase": "PascalCase",`, PathCasePascal},
		{"pascalcase lower", `"pathcase": "pascalcase",`, PathCasePascal},
	}

	for _, tc := range validCases {
		t.Run(tc.name, func(t *testing.T) {
			s, err := ParseSchemaJSON(makeJSON(tc.fragment))
			require.NoError(t, err)
			assert.Equal(t, tc.want, s.PathCase)
		})
	}

	// ToJSON and SchemaHash are identical for omitted and explicit literal.
	omitted, err := ParseSchemaJSON(makeJSON(``))
	require.NoError(t, err)
	explicitLit, err := ParseSchemaJSON(makeJSON(`"pathcase": "literal",`))
	require.NoError(t, err)

	omittedJSON, err := omitted.ToJSON()
	require.NoError(t, err)
	explicitJSON, err := explicitLit.ToJSON()
	require.NoError(t, err)
	assert.Equal(t, omittedJSON, explicitJSON)
	assert.NotContains(t, omittedJSON, `"pathcase"`)

	omittedHash, err := omitted.SchemaHash()
	require.NoError(t, err)
	explicitHash, err := explicitLit.SchemaHash()
	require.NoError(t, err)
	assert.Equal(t, omittedHash, explicitHash)

	// Non-literal is emitted in canonical spelling in ToJSON.
	camel, err := ParseSchemaJSON(makeJSON(`"pathcase": "CAMELCASE",`))
	require.NoError(t, err)
	camelJSON, err := camel.ToJSON()
	require.NoError(t, err)
	assert.Contains(t, camelJSON, `"pathcase": "camelCase"`)

	// Invalid values, including non-ASCII letters that strings.ToLower could fold.
	for _, bad := range []string{"snake", "kebab-case", "l\u0130teral", "camelCase\u00e9", "\u212aamelCase"} {
		t.Run("invalid/"+bad, func(t *testing.T) {
			_, err := ParseSchemaJSON(makeJSON(fmt.Sprintf(`"pathcase": %q,`, bad)))
			assert.EqualError(t, err, fmt.Sprintf("schema error: invalid pathcase '%s': valid values are literal, camelCase, PascalCase", bad))
		})
	}
}

func TestPathCaseCollisionsAndRoutes(t *testing.T) {
	// Duplicate method names (GetUser / getUser) still fail under each mode.
	for _, pc := range []string{"", "literal", "camelCase", "PascalCase"} {
		t.Run("dup_method/"+pc, func(t *testing.T) {
			input := fmt.Sprintf(`{
				"webrpc": "v1",
				"name": "test",
				"version": "v1.0.0",
				"basepath": "/v1",
				"pathcase": %q,
				"services": [{"name": "Example", "methods": [
					{"name": "GetUser", "inputs": [], "outputs": []},
					{"name": "getUser", "inputs": [], "outputs": []}
				]}]
			}`, pc)
			_, err := ParseSchemaJSON([]byte(input))
			assert.ErrorContains(t, err, "duplicate method name")
		})
	}

	// Slash-in-name JSON collision: Foo + Bar/baz vs Foo/bar + Baz under camelCase.
	t.Run("slash collision under camelCase", func(t *testing.T) {
		input := `{
			"webrpc": "v1",
			"name": "test",
			"version": "v1.0.0",
			"basepath": "/v1",
			"pathcase": "camelCase",
			"services": [
				{"name": "Foo", "methods": [{"name": "Bar/baz", "inputs": [], "outputs": []}]},
				{"name": "Foo/bar", "methods": [{"name": "Baz", "inputs": [], "outputs": []}]}
			]
		}`
		_, err := ParseSchemaJSON([]byte(input))
		assert.EqualError(t, err, "schema error: methods 'Foo.Bar/baz' and 'Foo/bar.Baz' have the same RPC path '/v1/foo/bar/baz' under pathcase 'camelCase'")
	})

	// Explicit static route overlapping transformed default path.
	t.Run("static route overlaps transformed default", func(t *testing.T) {
		input := `{
			"webrpc": "v1",
			"name": "test",
			"version": "v1.0.0",
			"basepath": "/v1",
			"pathcase": "camelCase",
			"services": [{"name": "Example", "methods": [
				{"name": "GetUser", "inputs": [], "outputs": []},
				{"name": "Other", "inputs": [], "outputs": [], "routes": [{"verb": "GET", "path": "/example/getUser"}]}
			]}]
		}`
		_, err := ParseSchemaJSON([]byte(input))
		assert.ErrorContains(t, err, "overlaps the default webrpc dispatch path '/v1/example/getUser'")
	})

	// Explicit param route overlapping transformed default path.
	t.Run("param route overlaps transformed default", func(t *testing.T) {
		input := `{
			"webrpc": "v1",
			"name": "test",
			"version": "v1.0.0",
			"basepath": "/v1",
			"pathcase": "camelCase",
			"services": [{"name": "Example", "methods": [
				{"name": "GetUser", "inputs": [], "outputs": []},
				{"name": "Other", "inputs": [{"name": "name", "type": "string"}], "outputs": [], "routes": [{"verb": "GET", "path": "/example/{name}"}]}
			]}]
		}`
		_, err := ParseSchemaJSON([]byte(input))
		assert.ErrorContains(t, err, "overlaps the default webrpc dispatch path '/v1/example/getUser'")
	})

	// A method with routes keeps no default path; RestRouter transforms unrouted defaults and keeps routes as written.
	t.Run("mixed REST and RPC router", func(t *testing.T) {
		input := `{
			"webrpc": "v1",
			"name": "test",
			"version": "v1.0.0",
			"basepath": "/v1",
			"pathcase": "camelCase",
			"services": [{"name": "PathCase", "methods": [
				{"name": "GetUser", "inputs": [], "outputs": []},
				{"name": "ListUsers", "inputs": [], "outputs": [], "routes": [{"verb": "GET", "path": "/Users"}]}
			]}]
		}`
		s, err := ParseSchemaJSON([]byte(input))
		require.NoError(t, err)

		router := RestRouter(s.Services[0])
		var paths []string
		for _, vc := range router.Verbs {
			for _, sr := range vc.Statics {
				paths = append(paths, vc.Verb+" "+sr.Path)
			}
		}
		assert.Contains(t, paths, "POST /v1/pathCase/getUser")
		assert.Contains(t, paths, "GET /v1/Users")
		for _, p := range paths {
			assert.False(t, strings.Contains(p, "listUsers") || strings.Contains(p, "ListUsers"), "routed method must not register default path: %s", p)
		}
	})

	// RouteHandlerField keeps comparing with the literal path so Go identifiers do not collide or change.
	t.Run("RouteHandlerField independent of pathcase", func(t *testing.T) {
		makeFind := func(pc string) *WebRPCSchema {
			input := fmt.Sprintf(`{
				"webrpc": "v1",
				"name": "test",
				"version": "v1.0.0",
				"basepath": "/v1",
				"pathcase": %q,
				"services": [{"name": "Example", "methods": [{
					"name": "Find",
					"inputs": [],
					"outputs": [],
					"routes": [
						{"verb": "GET", "path": "/find"},
						{"verb": "GET", "path": "/example/find"},
						{"verb": "POST", "path": "/example/find"}
					]
				}]}]
			}`, pc)
			s, err := ParseSchemaJSON([]byte(input))
			require.NoError(t, err)
			return s
		}
		lit := makeFind("literal").Services[0].Methods[0].Routes
		cam := makeFind("camelCase").Services[0].Methods[0].Routes
		var litFields, camFields []string
		for i := range lit {
			litFields = append(litFields, RouteHandlerField(lit[i]))
			camFields = append(camFields, RouteHandlerField(cam[i]))
		}
		assert.Equal(t, litFields, camFields)
		assert.Equal(t, []string{"restFind", "restFindGet", "restFindPost"}, camFields)
	})

	// A routed method has no default RPC path, so RestRouter must not group an
	// explicit route that matches its transformed RPC path with unrouted RPC
	// methods in the Allow table.
	t.Run("Allow stays per concrete path when route matches routed method RPC path", func(t *testing.T) {
		input := `{
			"webrpc": "v1",
			"name": "test",
			"version": "v1.0.0",
			"basepath": "/v1",
			"pathcase": "camelCase",
			"services": [{"name": "Users", "methods": [
				{"name": "GetUser", "inputs": [], "outputs": [], "routes": [{"verb": "GET", "path": "/users/getUser"}]},
				{"name": "Ping", "inputs": [], "outputs": []}
			]}]
		}`
		s, err := ParseSchemaJSON([]byte(input))
		require.NoError(t, err)

		router := RestRouter(s.Services[0])
		allowByPath := map[string]string{}
		for _, ac := range router.Allow {
			for _, p := range ac.Paths {
				allowByPath[p] = ac.Allow
			}
		}
		assert.Equal(t, "GET, HEAD", allowByPath["/v1/users/getUser"])
		assert.Equal(t, "POST", allowByPath["/v1/users/ping"])
	})
}
