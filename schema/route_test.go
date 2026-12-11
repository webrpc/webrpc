package schema

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func parseRouteTestSchema(t *testing.T, basePath string, types string, services string) (*WebRPCSchema, error) {
	t.Helper()
	input := fmt.Sprintf(`{
		"webrpc": "v1",
		"name": "example",
		"version": "v0.0.1",
		"basepath": "%s",
		"types": [%s],
		"services": [%s]
	}`, basePath, types, services)
	return ParseSchemaJSON([]byte(input))
}

const userTypes = `
	{
		"kind": "struct",
		"name": "GetUserRequest",
		"fields": [
			{"name": "userId", "type": "uint64"},
			{"name": "details", "type": "bool", "optional": true}
		]
	},
	{
		"kind": "struct",
		"name": "User",
		"fields": [
			{"name": "id", "type": "uint64"},
			{"name": "name", "type": "string"}
		]
	},
	{
		"kind": "struct",
		"name": "ListUsersRequest",
		"fields": [
			{"name": "q", "type": "string", "optional": true},
			{"name": "tags", "type": "[]string"}
		]
	},
	{
		"kind": "struct",
		"name": "CreateUserRequest",
		"fields": [
			{"name": "user", "type": "User"}
		]
	}
`

func TestRouteValidSchema(t *testing.T) {
	s, err := parseRouteTestSchema(t, "/api", userTypes, `
		{
			"name": "Users",
			"methods": [
				{
					"name": "Get",
					"succinct": true,
					"routes": [{"verb": "GET", "path": "/users/{userId}"}],
					"inputs": [{"name": "getUserRequest", "type": "GetUserRequest"}],
					"outputs": [{"name": "user", "type": "User"}]
				},
				{
					"name": "List",
					"succinct": true,
					"routes": [{"verb": "GET", "path": "/users"}],
					"inputs": [{"name": "listUsersRequest", "type": "ListUsersRequest"}],
					"outputs": [{"name": "users", "type": "[]User"}]
				},
				{
					"name": "Create",
					"succinct": true,
					"routes": [{"verb": "POST", "path": "/users"}],
					"inputs": [{"name": "createUserRequest", "type": "CreateUserRequest"}],
					"outputs": [{"name": "user", "type": "User"}]
				},
				{
					"name": "Delete",
					"routes": [{"verb": "DELETE", "path": "/users/{userId}"}],
					"inputs": [{"name": "userId", "type": "uint64"}],
					"outputs": []
				},
				{
					"name": "GetMember",
					"routes": [{"verb": "GET", "path": "/orgs/{orgId}/members/{memberId}"}],
					"inputs": [
						{"name": "orgId", "type": "string"},
						{"name": "memberId", "type": "uint64"}
					],
					"outputs": []
				},
				{
					"name": "Ping",
					"inputs": [],
					"outputs": []
				}
			]
		}
	`)
	require.NoError(t, err)

	users := s.Services[0]

	get := users.Methods[0]
	require.Len(t, get.Routes, 1)
	assert.Equal(t, "GET", get.Routes[0].Verb)
	assert.Equal(t, "/users/{userId}", get.Routes[0].Path)
	assert.Equal(t, "/api/users/{userId}", RoutePath(get.Routes[0]))
	assert.Equal(t, "GET /api/users/{userId}", RoutePattern(get.Routes[0]))

	assert.Equal(t, []*RouteParam{
		{Name: "userId", TypeExpr: "uint64"},
		{Name: "details", TypeExpr: "bool", Optional: true},
	}, RouteParams(get.Routes[0]))

	list := users.Methods[1]
	assert.Equal(t, "/api/users", RoutePath(list.Routes[0]))
	assert.Equal(t, []*RouteParam{
		{Name: "q", TypeExpr: "string", Optional: true},
		{Name: "tags", TypeExpr: "string", Repeated: true},
	}, RouteParams(list.Routes[0]))

	// POST sends every non-path field in the JSON body.
	create := users.Methods[2]
	assert.Equal(t, "/api/users", RoutePath(create.Routes[0]))
	assert.Empty(t, RouteParams(create.Routes[0]))

	assert.Equal(t, []*RouteParam{{Name: "userId", TypeExpr: "uint64"}}, RouteParams(users.Methods[3].Routes[0]))

	// Multiple path params bind in path order.
	assert.Equal(t, []*RouteParam{
		{Name: "orgId", TypeExpr: "string"},
		{Name: "memberId", TypeExpr: "uint64"},
	}, RouteParams(users.Methods[4].Routes[0]))

	ping := users.Methods[5]
	assert.False(t, MethodHasRoute(ping))
	assert.Nil(t, MethodCanonicalRoute(ping))
}

func TestRouteNormalFormBinding(t *testing.T) {
	// Path and query params bind to method arguments in normal (non-succinct) form.
	s, err := parseRouteTestSchema(t, "/api", "", `
		{
			"name": "Files",
			"methods": [
				{
					"name": "Get",
					"routes": [{"verb": "GET", "path": "/files/{id}"}],
					"inputs": [
						{"name": "id", "type": "uint64"},
						{"name": "raw", "type": "bool", "optional": true}
					],
					"outputs": [{"name": "name", "type": "string"}]
				}
			]
		}
	`)
	require.NoError(t, err)

	assert.Equal(t, []*RouteParam{
		{Name: "id", TypeExpr: "uint64"},
		{Name: "raw", TypeExpr: "bool", Optional: true},
	}, RouteParams(s.Services[0].Methods[0].Routes[0]))
}

func TestRouteBigIntParams(t *testing.T) {
	// Direct bigint binds to path and query params, as scalars and lists.
	s, err := parseRouteTestSchema(t, "/api", ``, `
		{
			"name": "Balances",
			"methods": [
				{
					"name": "Get",
					"routes": [{"verb": "GET", "path": "/balances/{id}"}],
					"inputs": [
						{"name": "id", "type": "bigint"},
						{"name": "min", "type": "bigint", "optional": true},
						{"name": "ids", "type": "[]bigint"}
					],
					"outputs": []
				}
			]
		}
	`)
	require.NoError(t, err)

	route := s.Services[0].Methods[0].Routes[0]
	assert.Equal(t, []*RouteParam{
		{Name: "id", TypeExpr: "bigint"},
		{Name: "min", TypeExpr: "bigint", Optional: true},
		{Name: "ids", TypeExpr: "bigint", Repeated: true},
	}, RouteParams(route))

	features := RestFeaturesOf(s.Services)
	assert.Equal(t, map[string]bool{"bigint": true}, features.Parsers)
	assert.Equal(t, map[string]bool{"bigint": true}, features.ClientKinds)

	// Aliases of bigint (including transitive aliases) are rejected as route params.
	for _, tc := range []struct {
		name   string
		path   string
		inputs string
		want   string
	}{
		{
			name:   "path param",
			path:   "/balances/{id}",
			inputs: `[{"name": "id", "type": "Wei"}]`,
			want:   "path param '{id}' of method 'Balances.Get' binds to 'Wei', an alias of bigint; use bigint directly",
		},
		{
			name:   "transitive alias path param",
			path:   "/balances/{id}",
			inputs: `[{"name": "id", "type": "Gas"}]`,
			want:   "path param '{id}' of method 'Balances.Get' binds to 'Gas', an alias of bigint; use bigint directly",
		},
		{
			name:   "query param",
			path:   "/balances",
			inputs: `[{"name": "min", "type": "Wei", "optional": true}]`,
			want:   "query param 'min' of method 'Balances.Get' binds to 'Wei', an alias of bigint; use bigint directly",
		},
		{
			name:   "list query param",
			path:   "/balances",
			inputs: `[{"name": "ids", "type": "[]Wei"}]`,
			want:   "query param 'ids' of method 'Balances.Get' binds to '[]Wei', an alias of bigint; use bigint directly",
		},
	} {
		t.Run("reject alias/"+tc.name, func(t *testing.T) {
			_, err := parseRouteTestSchema(t, "/api", `
				{"kind": "alias", "name": "Wei", "type": "bigint"},
				{"kind": "alias", "name": "Gas", "type": "Wei"}
			`, fmt.Sprintf(`{
				"name": "Balances",
				"methods": [{
					"name": "Get",
					"routes": [{"verb": "GET", "path": %q}],
					"inputs": %s,
					"outputs": []
				}]
			}`, tc.path, tc.inputs))
			require.Error(t, err)
			assert.ErrorContains(t, err, tc.want)
		})
	}
}

func TestRouteInvalidSchemas(t *testing.T) {
	tt := []struct {
		name     string
		basePath string
		types    string
		services string
		wantErr  string
	}{
		{
			name: "unknown verb",
			services: `{
				"name": "Users",
				"methods": [{
					"name": "Get",
					"routes": [{"verb": "FETCH", "path": "/users/{id}"}],
					"inputs": [{"name": "id", "type": "uint64"}],
					"outputs": []
				}]
			}`,
			wantErr: "invalid route verb 'FETCH'",
		},
		{
			name:     "basepath outside the route segment charset",
			basePath: "/a@b",
			services: `{
				"name": "Users",
				"methods": [{
					"name": "Get",
					"routes": [{"verb": "GET", "path": "/users/{id}"}],
					"inputs": [{"name": "id", "type": "uint64"}],
					"outputs": []
				}]
			}`,
			wantErr: "invalid basepath for REST routes",
		},
		{
			name: "path without leading slash",
			services: `{
				"name": "Users",
				"methods": [{
					"name": "Get",
					"routes": [{"verb": "GET", "path": "users/{id}"}],
					"inputs": [{"name": "id", "type": "uint64"}],
					"outputs": []
				}]
			}`,
			wantErr: "must start with '/'",
		},
		{
			name: "partial segment param",
			services: `{
				"name": "Users",
				"methods": [{
					"name": "Get",
					"routes": [{"verb": "GET", "path": "/user-{id}"}],
					"inputs": [{"name": "id", "type": "uint64"}],
					"outputs": []
				}]
			}`,
			wantErr: "params must span a whole segment",
		},
		{
			name: "duplicate path param",
			services: `{
				"name": "Users",
				"methods": [{
					"name": "Get",
					"routes": [{"verb": "GET", "path": "/users/{id}/friends/{id}"}],
					"inputs": [{"name": "id", "type": "uint64"}],
					"outputs": []
				}]
			}`,
			wantErr: "duplicate path param '{id}'",
		},
		{
			name: "path param without matching field",
			services: `{
				"name": "Users",
				"methods": [{
					"name": "Get",
					"routes": [{"verb": "GET", "path": "/users/{userId}"}],
					"inputs": [{"name": "id", "type": "uint64"}],
					"outputs": []
				}]
			}`,
			wantErr: "path param '{userId}' of method 'Users.Get' does not match any request field",
		},
		{
			name: "path param bound to optional field",
			services: `{
				"name": "Users",
				"methods": [{
					"name": "Get",
					"routes": [{"verb": "GET", "path": "/users/{id}"}],
					"inputs": [{"name": "id", "type": "uint64", "optional": true}],
					"outputs": []
				}]
			}`,
			wantErr: "must bind to a required field",
		},
		{
			name:  "path param bound to struct field",
			types: userTypes,
			services: `{
				"name": "Users",
				"methods": [{
					"name": "Create",
					"routes": [{"verb": "POST", "path": "/users/{user}"}],
					"inputs": [{"name": "user", "type": "User"}],
					"outputs": []
				}]
			}`,
			wantErr: "must bind to a scalar field",
		},
		{
			name:  "struct query param in GET",
			types: userTypes,
			services: `{
				"name": "Users",
				"methods": [{
					"name": "Find",
					"routes": [{"verb": "GET", "path": "/users"}],
					"inputs": [{"name": "user", "type": "User"}],
					"outputs": []
				}]
			}`,
			wantErr: "only scalars and scalar arrays are supported in GET requests",
		},
		{
			name:  "struct array body field in QUERY is allowed",
			types: userTypes,
			services: `{
				"name": "Users",
				"methods": [{
					"name": "Find",
					"routes": [{"verb": "QUERY", "path": "/users"}],
					"inputs": [{"name": "users", "type": "[]User"}],
					"outputs": []
				}]
			}`,
		},
		{
			name: "dot-dot segment in route",
			services: `{
				"name": "Items",
				"methods": [{
					"name": "Lookup",
					"routes": [{"verb": "GET", "path": "/items/../lookup"}],
					"inputs": [],
					"outputs": []
				}]
			}`,
			wantErr: "dot segments are not allowed",
		},
		{
			name: "single-dot segment in route",
			services: `{
				"name": "Items",
				"methods": [{
					"name": "Lookup",
					"routes": [{"verb": "GET", "path": "/items/./lookup"}],
					"inputs": [],
					"outputs": []
				}]
			}`,
			wantErr: "dot segments are not allowed",
		},
		{
			name: "triple-dot segment is a plain name",
			services: `{
				"name": "Items",
				"methods": [{
					"name": "Lookup",
					"routes": [{"verb": "GET", "path": "/items/.../lookup"}],
					"inputs": [],
					"outputs": []
				}]
			}`,
		},
		{
			name:     "exact root route does not overlap default dispatch paths",
			basePath: "/",
			services: `{
				"name": "S",
				"methods": [
					{
						"name": "G",
						"routes": [{"verb": "GET", "path": "/"}],
						"inputs": [],
						"outputs": []
					},
					{
						"name": "Other",
						"inputs": [],
						"outputs": []
					}
				]
			}`,
		},
		{
			name:     "root route with root basepath and no other default paths is allowed",
			basePath: "/",
			services: `{
				"name": "S",
				"methods": [{
					"name": "G",
					"routes": [{"verb": "GET", "path": "/"}],
					"inputs": [],
					"outputs": []
				}]
			}`,
		},
		{
			name:     "exact root route does not overlap param route of another service",
			basePath: "/",
			services: `{
				"name": "S",
				"methods": [{
					"name": "G",
					"routes": [{"verb": "GET", "path": "/"}],
					"inputs": [],
					"outputs": []
				}]
			},
			{
				"name": "T",
				"methods": [{
					"name": "H",
					"routes": [{"verb": "GET", "path": "/{id}"}],
					"inputs": [{"name": "id", "type": "string"}],
					"outputs": []
				}]
			}`,
		},
		{
			name:     "routed method's own default path is not checked",
			basePath: "/",
			services: `{
				"name": "Repos",
				"methods": [{
					"name": "GetRepo",
					"routes": [{"verb": "GET", "path": "/{org}/{repo}"}],
					"inputs": [{"name": "org", "type": "string"}, {"name": "repo", "type": "string"}],
					"outputs": [{"name": "name", "type": "string"}]
				}]
			}`,
		},
		{
			name:     "unrouted method's default path is still checked against routes",
			basePath: "/",
			services: `{
				"name": "Repos",
				"methods": [
					{
						"name": "GetRepo",
						"routes": [{"verb": "GET", "path": "/{org}/{repo}"}],
						"inputs": [{"name": "org", "type": "string"}, {"name": "repo", "type": "string"}],
						"outputs": []
					},
					{
						"name": "Ping",
						"inputs": [],
						"outputs": []
					}
				]
			}`,
			wantErr: "overlaps the default webrpc dispatch path '/Repos/Ping' of method 'Repos.Ping'",
		},
		{
			name:  "struct body field in POST is allowed",
			types: userTypes,
			services: `{
				"name": "Users",
				"methods": [{
					"name": "Create",
					"routes": [{"verb": "POST", "path": "/users"}],
					"inputs": [{"name": "user", "type": "User"}],
					"outputs": []
				}]
			}`,
		},
		{
			name: "route on stream method",
			services: `{
				"name": "Chat",
				"methods": [{
					"name": "Subscribe",
					"streamOutput": true,
					"routes": [{"verb": "GET", "path": "/chat"}],
					"inputs": [],
					"outputs": [{"name": "msg", "type": "string"}]
				}]
			}`,
			wantErr: "stream methods are POST-only",
		},
		{
			name: "route on file upload method",
			services: `{
				"name": "Files",
				"methods": [{
					"name": "Upload",
					"routes": [{"verb": "POST", "path": "/files"}],
					"inputs": [{"name": "data", "type": "file"}],
					"outputs": []
				}]
			}`,
			wantErr: "methods using the file type keep the default webrpc dispatch",
		},
		{
			name: "duplicate route across services",
			services: `{
				"name": "Users",
				"methods": [{
					"name": "Get",
					"routes": [{"verb": "GET", "path": "/users/{id}"}],
					"inputs": [{"name": "id", "type": "uint64"}],
					"outputs": []
				}]
			},
			{
				"name": "Admin",
				"methods": [{
					"name": "GetUser",
					"routes": [{"verb": "GET", "path": "/users/{userId}"}],
					"inputs": [{"name": "userId", "type": "uint64"}],
					"outputs": []
				}]
			}`,
			wantErr: "cannot overlap across services",
		},
		{
			name: "same path different verbs in one service is allowed",
			services: `{
				"name": "Users",
				"methods": [
					{
						"name": "List",
						"routes": [{"verb": "GET", "path": "/users"}],
						"inputs": [],
						"outputs": []
					},
					{
						"name": "Create",
						"routes": [{"verb": "POST", "path": "/users"}],
						"inputs": [{"name": "name", "type": "string"}],
						"outputs": []
					}
				]
			}`,
		},
		{
			name: "same path across services",
			services: `{
				"name": "Users",
				"methods": [{
					"name": "List",
					"routes": [{"verb": "GET", "path": "/users"}],
					"inputs": [],
					"outputs": []
				}]
			},
			{
				"name": "Admin",
				"methods": [{
					"name": "Create",
					"routes": [{"verb": "POST", "path": "/users"}],
					"inputs": [{"name": "name", "type": "string"}],
					"outputs": []
				}]
			}`,
			wantErr: "cannot overlap across services",
		},
		{
			name:     "route collides with default dispatch path",
			basePath: "/rpc",
			services: `{
				"name": "Users",
				"methods": [
					{
						"name": "Get",
						"inputs": [],
						"outputs": []
					},
					{
						"name": "GetHTTP",
						"routes": [{"verb": "POST", "path": "/Users/Get"}],
						"inputs": [],
						"outputs": []
					}
				]
			}`,
			wantErr: "overlaps the default webrpc dispatch path '/rpc/Users/Get'",
		},
		{
			name: "duplicate route in one service",
			services: `{
				"name": "Users",
				"methods": [
					{
						"name": "Get",
						"routes": [{"verb": "GET", "path": "/users/{id}"}],
						"inputs": [{"name": "id", "type": "uint64"}],
						"outputs": []
					},
					{
						"name": "GetAgain",
						"routes": [{"verb": "GET", "path": "/users/{userId}"}],
						"inputs": [{"name": "userId", "type": "uint64"}],
						"outputs": []
					}
				]
			}`,
			wantErr: "duplicate route 'GET /api/users/{userId}'",
		},
		{
			name: "ambiguous routes",
			services: `{
				"name": "Things",
				"methods": [
					{
						"name": "A",
						"routes": [{"verb": "GET", "path": "/a/{x}/c"}],
						"inputs": [{"name": "x", "type": "string"}],
						"outputs": []
					},
					{
						"name": "B",
						"routes": [{"verb": "GET", "path": "/a/b/{y}"}],
						"inputs": [{"name": "y", "type": "string"}],
						"outputs": []
					}
				]
			}`,
			wantErr: "are ambiguous",
		},
		{
			name: "static route more specific than param route is allowed",
			services: `{
				"name": "Things",
				"methods": [
					{
						"name": "A",
						"routes": [{"verb": "GET", "path": "/a/{x}"}],
						"inputs": [{"name": "x", "type": "string"}],
						"outputs": []
					},
					{
						"name": "B",
						"routes": [{"verb": "GET", "path": "/a/b"}],
						"inputs": [],
						"outputs": []
					}
				]
			}`,
		},
		{
			name: "overlapping paths across services with different verbs",
			services: `{
				"name": "Users",
				"methods": [{
					"name": "Get",
					"routes": [{"verb": "GET", "path": "/users/{id}"}],
					"inputs": [{"name": "id", "type": "uint64"}],
					"outputs": []
				}]
			},
			{
				"name": "Admin",
				"methods": [{
					"name": "Special",
					"routes": [{"verb": "POST", "path": "/users/special"}],
					"inputs": [],
					"outputs": []
				}]
			}`,
			wantErr: "cannot overlap across services",
		},
		{
			name:     "GET route shadowed by default dispatch path",
			basePath: "/rpc",
			services: `{
				"name": "Users",
				"methods": [
					{
						"name": "Get",
						"inputs": [],
						"outputs": []
					},
					{
						"name": "Fetch",
						"routes": [{"verb": "GET", "path": "/Users/Get"}],
						"inputs": [],
						"outputs": []
					}
				]
			}`,
			wantErr: "overlaps the default webrpc dispatch path '/rpc/Users/Get'",
		},
		{
			name:  "success 204 on a non-empty response",
			types: userTypes,
			services: `{
				"name": "Users",
				"methods": [{
					"name": "Get",
					"routes": [{"verb": "GET", "path": "/users/{id}", "success": [204]}],
					"inputs": [{"name": "id", "type": "uint64"}],
					"outputs": [{"name": "user", "type": "User"}]
				}]
			}`,
			wantErr: "204/205 require an empty response",
		},
		{
			name:  "success 205 on a non-empty response",
			types: userTypes,
			services: `{
				"name": "Users",
				"methods": [{
					"name": "Get",
					"routes": [{"verb": "GET", "path": "/users/{id}", "success": [205]}],
					"inputs": [{"name": "id", "type": "uint64"}],
					"outputs": [{"name": "user", "type": "User"}]
				}]
			}`,
			wantErr: "204/205 require an empty response",
		},
		{
			name: "success 204 is accepted for an empty response",
			services: `{
				"name": "Users",
				"methods": [{
					"name": "Delete",
					"routes": [{"verb": "DELETE", "path": "/users/{id}", "success": [200, 204]}],
					"inputs": [{"name": "id", "type": "uint64"}],
					"outputs": []
				}]
			}`,
		},
		{
			name: "duplicate success codes",
			services: `{
				"name": "Users",
				"methods": [{
					"name": "Get",
					"routes": [{"verb": "GET", "path": "/users/{id}", "success": [200, 200]}],
					"inputs": [{"name": "id", "type": "uint64"}],
					"outputs": []
				}]
			}`,
			wantErr: "duplicate '+ success' status code '200'",
		},
		{
			name: "non-2xx success code in the set",
			services: `{
				"name": "Users",
				"methods": [{
					"name": "Get",
					"routes": [{"verb": "GET", "path": "/users/{id}", "success": [200, 404]}],
					"inputs": [{"name": "id", "type": "uint64"}],
					"outputs": []
				}]
			}`,
			wantErr: "invalid '+ success' status code '404'",
		},
		{
			name:     "param route overlapping another service's default dispatch path",
			basePath: "/rpc",
			services: `{
				"name": "Users",
				"methods": [{
					"name": "Ping",
					"inputs": [],
					"outputs": []
				}]
			},
			{
				"name": "Things",
				"methods": [{
					"name": "Get",
					"routes": [{"verb": "GET", "path": "/{svc}/Ping"}],
					"inputs": [{"name": "svc", "type": "string"}],
					"outputs": []
				}]
			}`,
			wantErr: "overlaps the default webrpc dispatch path '/rpc/Users/Ping'",
		},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			basePath := tc.basePath
			if basePath == "" {
				basePath = "/api"
			}
			_, err := parseRouteTestSchema(t, basePath, tc.types, tc.services)
			if tc.wantErr == "" {
				require.NoError(t, err)
				return
			}
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.wantErr)
		})
	}
}

func TestRouteQueryVerbHasBody(t *testing.T) {
	s, err := parseRouteTestSchema(t, "/api", userTypes, `
		{
			"name": "Users",
			"methods": [
				{
					"name": "Find",
					"succinct": true,
					"routes": [{"verb": "QUERY", "path": "/users"}],
					"inputs": [{"name": "req", "type": "ListUsersRequest"}],
					"outputs": []
				},
				{
					"name": "Get",
					"routes": [{"verb": "GET", "path": "/{userId}"}],
					"inputs": [{"name": "userId", "type": "uint64"}],
					"outputs": []
				}
			]
		}
	`)
	require.NoError(t, err)

	find := s.Services[0].Methods[0]
	assert.True(t, RouteHasBody(find.Routes[0]))
	assert.Equal(t, "QUERY", find.Routes[0].Verb)
	assert.Empty(t, RouteParams(find.Routes[0]), "QUERY body fields are not query params")

	get := s.Services[0].Methods[1]
	assert.False(t, RouteHasBody(get.Routes[0]))
	assert.False(t, RouteHasBody(nil))
}

// http.ServeMux panics when a method-less pattern like "/S/G" and a "GET /" subtree
// pattern are registered together: the basis for the root-route overlap rule.
func TestRootRouteConflictsWithServeMux(t *testing.T) {
	register := func(patterns ...string) (panicked bool) {
		defer func() { panicked = recover() != nil }()
		mux := http.NewServeMux()
		for _, p := range patterns {
			mux.HandleFunc(p, func(http.ResponseWriter, *http.Request) {})
		}
		return false
	}
	assert.True(t, register("GET /", "/S/G"))
	assert.True(t, register("/S/G", "POST /"))
	assert.False(t, register("GET /S/Other", "/S/G"))
}

func TestJoinRoutePath(t *testing.T) {
	assert.Equal(t, "/", JoinRoutePath("", "", ""))
	assert.Equal(t, "/api", JoinRoutePath("/api/", "", "/"))
	assert.Equal(t, "/api/users/{id}", JoinRoutePath("/api/", "/users", "/{id}"))
	assert.Equal(t, "/users", JoinRoutePath("", "/users", "/"))
	assert.Equal(t, "/rpc/users/{id}", JoinRoutePath("/rpc", "users", "{id}"))
}

func TestRouteMultipleRoutesPerMethod(t *testing.T) {
	s, err := parseRouteTestSchema(t, "/v1", userTypes, `
		{
			"name": "Users",
			"methods": [{
				"name": "Get",
				"succinct": true,
				"routes": [
					{"verb": "GET", "path": "/users/{userId}"},
					{"verb": "POST", "path": "/Users/Get"}
				],
				"inputs": [{"name": "req", "type": "GetUserRequest"}],
				"outputs": [{"name": "user", "type": "User"}]
			}]
		}
	`)
	require.NoError(t, err)

	m := s.Services[0].Methods[0]
	require.Len(t, m.Routes, 2)
	assert.Same(t, m.Routes[0], MethodCanonicalRoute(m), "first route is canonical")
	assert.Equal(t, "/v1/Users/Get", RoutePath(m.Routes[1]))

	// Each route is validated by its own verb: POST carries a body, GET binds query params.
	assert.Len(t, RouteParams(m.Routes[0]), 2)
	assert.Empty(t, RouteParams(m.Routes[1]))
}

func TestRouteGetAndQueryOnOneMethod(t *testing.T) {
	_, err := parseRouteTestSchema(t, "/api", userTypes, `
		{
			"name": "Users",
			"methods": [{
				"name": "List",
				"succinct": true,
				"routes": [
					{"verb": "GET", "path": "/users"},
					{"verb": "QUERY", "path": "/users"}
				],
				"inputs": [{"name": "req", "type": "ListUsersRequest"}],
				"outputs": []
			}]
		}
	`)
	require.NoError(t, err)
}

func TestRouteLegacyRPCPathAsExplicitRoute(t *testing.T) {
	// A method's own default RPC path is a normal route, and is not a conflict for itself.
	s, err := parseRouteTestSchema(t, "/v1", "", `
		{
			"name": "Intents",
			"methods": [
				{
					"name": "Commit",
					"routes": [
						{"verb": "POST", "path": "/intents/{intentId}"},
						{"verb": "POST", "path": "/Intents/Commit"}
					],
					"inputs": [{"name": "intentId", "type": "string"}],
					"outputs": []
				},
				{
					"name": "Other",
					"inputs": [],
					"outputs": []
				}
			]
		}
	`)
	require.NoError(t, err)
	assert.Equal(t, "/v1/Intents/Commit", RoutePath(s.Services[0].Methods[0].Routes[1]))
}

func TestRoutedMethodDefaultPathNoLongerConflicts(t *testing.T) {
	// Intents.Commit is routed, so its default RPC path does not exist to collide with this route.
	_, err := parseRouteTestSchema(t, "/v1", "", `
		{
			"name": "Intents",
			"methods": [
				{
					"name": "Commit",
					"routes": [{"verb": "POST", "path": "/intents"}],
					"inputs": [],
					"outputs": []
				},
				{
					"name": "Other",
					"routes": [{"verb": "GET", "path": "/Intents/Commit"}],
					"inputs": [],
					"outputs": []
				}
			]
		}
	`)
	require.NoError(t, err)
}

func TestRouteDuplicateWithinMethod(t *testing.T) {
	_, err := parseRouteTestSchema(t, "/api", "", `
		{
			"name": "Users",
			"methods": [{
				"name": "Get",
				"routes": [
					{"verb": "GET", "path": "/users/{id}"},
					{"verb": "GET", "path": "/users/{id}"}
				],
				"inputs": [{"name": "id", "type": "uint64"}],
				"outputs": []
			}]
		}
	`)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "duplicate route 'GET /api/users/{id}' declared twice by method 'Users.Get'")
}

func TestRouteEachRouteValidatedByItsOwnVerb(t *testing.T) {
	// A struct field is fine in the POST body but cannot be a GET query param.
	_, err := parseRouteTestSchema(t, "/api", userTypes, `
		{
			"name": "Users",
			"methods": [{
				"name": "Create",
				"routes": [
					{"verb": "POST", "path": "/users"},
					{"verb": "GET", "path": "/users/create"}
				],
				"inputs": [{"name": "user", "type": "User"}],
				"outputs": []
			}]
		}
	`)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "only scalars and scalar arrays are supported in GET requests")
}

func TestRouteSuccinctInputValidation(t *testing.T) {
	extraTypes := userTypes + `,
		{"kind": "alias", "name": "GetUserRequestAlias", "type": "GetUserRequest"},
		{"kind": "alias", "name": "ChainedRequestAlias", "type": "GetUserRequestAlias"},
		{"kind": "alias", "name": "UserID", "type": "uint64"},
		{"kind": "enum", "name": "Kind", "type": "string", "fields": [{"name": "A", "value": "a"}]}
	`

	t.Run("rejects non-struct succinct inputs", func(t *testing.T) {
		for _, tc := range []struct {
			name     string
			verb     string
			path     string
			inputTyp string
			wantErr  string
		}{
			{name: "scalar GET", verb: "GET", path: "/items/{id}", inputTyp: "uint64", wantErr: "succinct method input must be a struct, got 'uint64'"},
			{name: "scalar POST", verb: "POST", path: "/items", inputTyp: "string", wantErr: "succinct method input must be a struct, got 'string'"},
			{name: "list", verb: "POST", path: "/items", inputTyp: "[]string", wantErr: "succinct method input must be a struct, got '[]string'"},
			{name: "map", verb: "POST", path: "/items", inputTyp: "map<string,any>", wantErr: "succinct method input must be a struct, got 'map<string,any>'"},
			{name: "enum", verb: "POST", path: "/items", inputTyp: "Kind", wantErr: "succinct method input must be a struct, got 'Kind'"},
			{name: "alias of scalar", verb: "GET", path: "/items/{id}", inputTyp: "UserID", wantErr: "succinct method input 'UserID' is a type alias; use the struct type directly"},
			{name: "alias of struct", verb: "GET", path: "/users/{userId}", inputTyp: "GetUserRequestAlias", wantErr: "succinct method input 'GetUserRequestAlias' is a type alias; use the struct type directly"},
			{name: "chained alias of struct", verb: "GET", path: "/v2/users/{userId}", inputTyp: "ChainedRequestAlias", wantErr: "succinct method input 'ChainedRequestAlias' is a type alias; use the struct type directly"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				_, err := parseRouteTestSchema(t, "/api", extraTypes, `
					{
						"name": "Items",
						"methods": [{
							"name": "Do",
							"succinct": true,
							"routes": [{"verb": "`+tc.verb+`", "path": "`+tc.path+`"}],
							"inputs": [{"name": "id", "type": "`+tc.inputTyp+`"}],
							"outputs": []
						}]
					}
				`)
				require.Error(t, err)
				assert.Contains(t, err.Error(), tc.wantErr)
			})
		}
	})

	t.Run("accepts direct struct and empty input", func(t *testing.T) {
		s, err := parseRouteTestSchema(t, "/api", extraTypes, `
			{
				"name": "Users",
				"methods": [
					{
						"name": "Get",
						"succinct": true,
						"routes": [{"verb": "GET", "path": "/users/{userId}"}],
						"inputs": [{"name": "req", "type": "GetUserRequest"}],
						"outputs": [{"name": "user", "type": "User"}]
					},
					{
						"name": "Ping",
						"succinct": true,
						"routes": [{"verb": "GET", "path": "/ping"}],
						"inputs": [],
						"outputs": []
					}
				]
			}
		`)
		require.NoError(t, err)
		assert.Len(t, RouteParams(s.Services[0].Methods[0].Routes[0]), 2)
		assert.Empty(t, RouteParams(s.Services[0].Methods[1].Routes[0]))
	})
}

const hiddenTypes = `
	{"kind": "struct", "name": "Box", "fields": [{"name": "id", "type": "uint64"}]},
	{"kind": "struct", "name": "FindRequest", "fields": [
		{"name": "id", "type": "uint64"},
		{"name": "term", "type": "string", "optional": true},
		{"name": "secret", "type": "string", "optional": true, "meta": [{"json": "-"}]},
		{"name": "internal", "type": "string", "optional": true, "meta": [{"go.tag.json": "-"}]},
		{"name": "owner", "type": "uint64", "optional": true, "meta": [{"json": "owner_id"}, {"go.tag.json": "-"}]},
		{"name": "box", "type": "Box", "optional": true, "meta": [{"json": "-"}]}
	]},
	{"kind": "struct", "name": "Upload", "fields": [
		{"name": "name", "type": "string"},
		{"name": "doc", "type": "file"},
		{"name": "shadow", "type": "file", "optional": true, "meta": [{"json": "-"}]},
		{"name": "scratch", "type": "[]file", "meta": [{"go.tag.json": "-"}]}
	]}
`

func hiddenFindService(verb, path string) string {
	return fmt.Sprintf(`{"name": "Hidden", "methods": [{
		"name": "Find", "succinct": true,
		"routes": [{"verb": %q, "path": %q}],
		"inputs": [{"name": "req", "type": "FindRequest"}],
		"outputs": []
	}]}`, verb, path)
}

// A struct field hidden with json = - or go.tag.json = - is server-side data:
// no route binds it, so a request can't set it (#738).
func TestRouteHiddenStructFields(t *testing.T) {
	paramNames := func(r *MethodRoute) []string {
		names := []string{}
		for _, p := range RouteParams(r) {
			names = append(names, p.Name)
		}
		return names
	}

	// The hidden box is no scalar, which a query param must be: it is none.
	s, err := parseRouteTestSchema(t, "/rpc", hiddenTypes, hiddenFindService("GET", "/find/{id}"))
	require.NoError(t, err)
	route := s.Services[0].Methods[0].Routes[0]
	assert.Equal(t, []string{"id", "term"}, paramNames(route))
	assert.False(t, RouteHasBodyFields(route))

	s, err = parseRouteTestSchema(t, "/rpc", hiddenTypes, hiddenFindService("PUT", "/find/{id}"))
	require.NoError(t, err)
	route = s.Services[0].Methods[0].Routes[0]
	assert.Equal(t, []string{"id"}, paramNames(route))
	assert.True(t, RouteHasBodyFields(route))

	for _, f := range s.GetTypeByName("FindRequest").Fields {
		assert.Equal(t, f.Name != "id" && f.Name != "term", f.Hidden(), f.Name)
	}

	for path, meta := range map[string]string{
		"/find/{secret}":   "json = -",
		"/find/{internal}": "go.tag.json = -",
		"/find/{owner}":    "go.tag.json = -",
		"/find/{owner_id}": "go.tag.json = -",
	} {
		_, err := parseRouteTestSchema(t, "/rpc", hiddenTypes, hiddenFindService("GET", path))
		require.Error(t, err, path)
		param := path[len("/find/"):]
		assert.ErrorContains(t, err, fmt.Sprintf("schema error: path param '%s' of method 'Hidden.Find' names a field that '+ %s' leaves out of JSON: a hidden field is never bound from a route, so remove the meta or the param", param, meta))
	}
}

// go.tag.json = - hides a field in Go alone. The other targets keep it, so a
// required one makes their servers reject every request of a route without a
// body, which can't carry it. json = - removes the field from every target.
func TestRouteRequiredHiddenField(t *testing.T) {
	types := func(meta string) string {
		return fmt.Sprintf(`{"kind": "struct", "name": "FindRequest", "fields": [
			{"name": "id", "type": "uint64"},
			{"name": "internal", "type": "string", "meta": [{%s: "-"}]}
		]}`, meta)
	}
	for _, verb := range []string{"GET", "DELETE"} {
		_, err := parseRouteTestSchema(t, "/rpc", types(`"go.tag.json"`), hiddenFindService(verb, "/find/{id}"))
		require.Error(t, err, verb)
		assert.ErrorContains(t, err, fmt.Sprintf("schema error: field 'internal' of method 'Hidden.Find' is required and hidden with '+ go.tag.json = -', but route '%s /find/{id}' has no body and never binds a hidden field, so no request can supply it: make the field optional, or hide it in every target with '+ json = -'", verb))
	}

	// A body carries it.
	_, err := parseRouteTestSchema(t, "/rpc", types(`"go.tag.json"`), hiddenFindService("PUT", "/find/{id}"))
	require.NoError(t, err)
	// No target expects a field left out with json = -.
	_, err = parseRouteTestSchema(t, "/rpc", types(`"json"`), hiddenFindService("GET", "/find/{id}"))
	require.NoError(t, err)
}

// A method argument with json = - is not hidden: the author declared it as an
// input that travels in the route alone, never in the body.
func TestRouteOnlyArguments(t *testing.T) {
	s, err := parseRouteTestSchema(t, "/rpc", "", `{"name": "Hidden", "methods": [
		{
			"name": "Find",
			"routes": [{"verb": "GET", "path": "/hidden"}],
			"inputs": [{"name": "name", "type": "string"}, {"name": "secret", "type": "string", "optional": true, "meta": [{"json": "-"}]}],
			"outputs": []
		},
		{
			"name": "Update",
			"routes": [{"verb": "POST", "path": "/hidden/{secret}"}],
			"inputs": [{"name": "name", "type": "string"}, {"name": "secret", "type": "string", "meta": [{"json": "-"}]}],
			"outputs": []
		}
	]}`)
	require.NoError(t, err)
	for _, m := range s.Services[0].Methods {
		names := []string{}
		for _, p := range RouteParams(m.Routes[0]) {
			names = append(names, p.Name)
		}
		assert.Contains(t, names, "secret", m.Name)
	}
}

// A hidden file field of an upload struct is no multipart part, so no target
// sends or binds it. A file argument is always a part.
func TestMethodFilePartsSkipHiddenFields(t *testing.T) {
	s, err := parseRouteTestSchema(t, "/rpc", hiddenTypes, `{"name": "Files", "methods": [{
		"name": "Send",
		"inputs": [{"name": "up", "type": "Upload"}, {"name": "more", "type": "file", "meta": [{"json": "-"}]}],
		"outputs": []
	}]}`)
	require.NoError(t, err)
	names := []string{}
	for _, part := range MethodFileParts(s.Services[0].Methods[0]) {
		names = append(names, part.PartName)
	}
	assert.Equal(t, []string{"doc", "more"}, names)
}
