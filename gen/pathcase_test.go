package gen

import (
	"fmt"
	"strings"
	"testing"
)

const pathCaseRIDLTemplate = `webrpc = v1
name = pathcase
version = v0.1.0
basepath = /v1
%s
service PathCase
  - GetUser(id: uint64) => (name: string)
  - Ping()
`

func TestPathCaseAllTargets(t *testing.T) {
	s := parseCSharpTestSchema(t, fmt.Sprintf(pathCaseRIDLTemplate, "pathcase = camelCase\n"))

	type check struct {
		name     string
		target   string
		opts     map[string]any
		contains []string
		absent   []string
	}

	checks := []check{
		{
			name:   "golang client",
			target: "golang",
			opts:   map[string]any{"pkg": "pathcase", "client": ""},
			contains: []string{
				`const PathCasePathPrefix = "/v1/pathCase/"`,
				`prefix + "getUser"`,
				`prefix + "ping"`,
			},
			absent: []string{
				`"/v1/PathCase/"`,
				`prefix + "GetUser"`,
				`prefix + "Ping"`,
			},
		},
		{
			name:   "golang server",
			target: "golang",
			opts:   map[string]any{"pkg": "pathcase", "server": ""},
			contains: []string{
				`case "/v1/pathCase/getUser":`,
				`case "/v1/pathCase/ping":`,
				`"/v1/pathCase/getUser": {`,
				`name: "GetUser",`,
				`service: "PathCase",`,
			},
			absent: []string{
				`"/v1/PathCase/GetUser"`,
				`"/v1/PathCase/Ping"`,
			},
		},
		{
			name:   "typescript client",
			target: "typescript",
			opts:   map[string]any{"client": ""},
			contains: []string{
				`protected path = '/v1/pathCase/'`,
				`this.url('getUser')`,
				`this.url('ping')`,
			},
			absent: []string{
				`'/v1/PathCase/'`,
				`this.url('GetUser')`,
				`this.url('Ping')`,
			},
		},
		{
			name:   "typescript server",
			target: "typescript",
			opts:   map[string]any{"server": ""},
			contains: []string{
				`pathname.startsWith('/v1/pathCase/')`,
				`pathname.slice('/v1/pathCase/'.length)`,
				`case 'getUser':`,
				`case 'ping':`,
			},
			absent: []string{
				`'/v1/PathCase/'`,
				`case 'GetUser':`,
				`case 'Ping':`,
			},
		},
		{
			name:   "javascript client",
			target: "javascript",
			opts:   map[string]any{"client": ""},
			contains: []string{
				`this.path = '/v1/pathCase/'`,
				`this.url('getUser')`,
				`this.url('ping')`,
			},
			absent: []string{
				`'/v1/PathCase/'`,
				`this.url('GetUser')`,
				`this.url('Ping')`,
			},
		},
		{
			name:   "javascript server",
			target: "javascript",
			opts:   map[string]any{"server": ""},
			contains: []string{
				`pathname.startsWith('/v1/pathCase/')`,
				`pathname.slice('/v1/pathCase/'.length)`,
				`case 'getUser':`,
				`case 'ping':`,
			},
			absent: []string{
				`'/v1/PathCase/'`,
				`case 'GetUser':`,
				`case 'Ping':`,
			},
		},
		{
			name:   "rust client",
			target: "rust",
			opts:   map[string]any{"client": ""},
			contains: []string{
				`"/v1/pathCase/getUser"`,
				`"/v1/pathCase/ping"`,
			},
			absent: []string{
				`"/v1/PathCase/GetUser"`,
				`"/v1/PathCase/Ping"`,
			},
		},
		{
			name:   "rust server",
			target: "rust",
			opts:   map[string]any{"server": ""},
			contains: []string{
				`"/v1/pathCase/getUser" =>`,
				`"/v1/pathCase/ping" =>`,
			},
			absent: []string{
				`"/v1/PathCase/GetUser"`,
				`"/v1/PathCase/Ping"`,
			},
		},
		{
			name:   "python client",
			target: "python",
			opts:   map[string]any{"client": ""},
			contains: []string{
				`_base + _quote("/v1/pathCase/getUser", safe=_PATH_SAFE)`,
				`_base + _quote("/v1/pathCase/ping", safe=_PATH_SAFE)`,
			},
			absent: []string{
				`PathCase/GetUser"`,
				`PathCase/Ping"`,
			},
		},
		{
			name:   "python server",
			target: "python",
			opts:   map[string]any{"server": ""},
			contains: []string{
				`("v1", "pathCase", "getUser")`,
				`("v1", "pathCase", "ping")`,
			},
			absent: []string{
				`"PathCase", "GetUser"`,
				`"PathCase", "Ping"`,
			},
		},
		{
			name:   "dart client",
			target: "dart",
			opts:   map[string]any{"client": ""},
			contains: []string{
				`_baseUrl = '$hostname/v1/pathCase/'`,
				`_makeUri('getUser')`,
				`_makeUri('ping')`,
			},
			absent: []string{
				`/v1/PathCase/`,
				`_makeUri('GetUser')`,
				`_makeUri('Ping')`,
			},
		},
		{
			name:   "kotlin client",
			target: "kotlin",
			opts:   map[string]any{"client": ""},
			contains: []string{
				`const val basePath: String = "/v1/pathCase"`,
				`const val path: String = "/getUser"`,
				`const val urlPath: String = "/v1/pathCase/getUser"`,
				`const val path: String = "/ping"`,
				`const val urlPath: String = "/v1/pathCase/ping"`,
			},
			absent: []string{
				`"/v1/PathCase"`,
				`"/v1/PathCase/GetUser"`,
				`"/v1/PathCase/Ping"`,
			},
		},
		{
			name:   "swift client",
			target: "swift",
			opts:   map[string]any{"client": ""},
			contains: []string{
				`static let basePath = "/v1/pathCase"`,
				`static let path = "/getUser"`,
				`static let urlPath = "/v1/pathCase/getUser"`,
				`static let path = "/ping"`,
				`static let urlPath = "/v1/pathCase/ping"`,
			},
			absent: []string{
				`"/v1/PathCase"`,
				`"/v1/PathCase/GetUser"`,
				`"/v1/PathCase/Ping"`,
			},
		},
		{
			name:   "csharp client",
			target: "csharp",
			opts:   map[string]any{"client": ""},
			contains: []string{
				`"/v1/pathCase/getUser"`,
				`"/v1/pathCase/ping"`,
			},
			absent: []string{
				`"/v1/PathCase/GetUser"`,
				`"/v1/PathCase/Ping"`,
			},
		},
		{
			name:   "openapi",
			target: "openapi",
			opts:   map[string]any{},
			contains: []string{
				`/v1/pathCase/getUser:`,
				`/v1/pathCase/ping:`,
				`operationId: PathCase-GetUser`,
				`tags: ["PathCase"]`,
			},
			absent: []string{
				`/v1/PathCase/GetUser:`,
				`/v1/PathCase/Ping:`,
			},
		},
	}

	for _, tc := range checks {
		t.Run(tc.name, func(t *testing.T) {
			out, err := Generate(s, tc.target, &Config{TemplateOptions: tc.opts})
			if err != nil {
				t.Fatalf("Generate(%s): %v", tc.target, err)
			}
			for _, want := range tc.contains {
				if !strings.Contains(out.Code, want) {
					t.Errorf("%s: expected output to contain %q", tc.name, want)
				}
			}
			for _, bad := range tc.absent {
				if strings.Contains(out.Code, bad) {
					t.Errorf("%s: expected output NOT to contain %q", tc.name, bad)
				}
			}
		})
	}
}

func TestPathCaseLiteralByteIdentical(t *testing.T) {
	omitted := parseCSharpTestSchema(t, fmt.Sprintf(pathCaseRIDLTemplate, ""))
	explicit := parseCSharpTestSchema(t, fmt.Sprintf(pathCaseRIDLTemplate, "pathcase = literal\n"))

	targets := []struct {
		name   string
		target string
		opts   map[string]any
	}{
		{"golang-client", "golang", map[string]any{"pkg": "pathcase", "client": ""}},
		{"golang-server", "golang", map[string]any{"pkg": "pathcase", "server": ""}},
		{"typescript-client", "typescript", map[string]any{"client": ""}},
		{"typescript-server", "typescript", map[string]any{"server": ""}},
		{"javascript-client", "javascript", map[string]any{"client": ""}},
		{"javascript-server", "javascript", map[string]any{"server": ""}},
		{"rust-client", "rust", map[string]any{"client": ""}},
		{"rust-server", "rust", map[string]any{"server": ""}},
		{"python-client", "python", map[string]any{"client": ""}},
		{"python-server", "python", map[string]any{"server": ""}},
		{"dart-client", "dart", map[string]any{"client": ""}},
		{"kotlin-client", "kotlin", map[string]any{"client": ""}},
		{"swift-client", "swift", map[string]any{"client": ""}},
		{"csharp-client", "csharp", map[string]any{"client": ""}},
		{"openapi", "openapi", map[string]any{}},
	}

	for _, tc := range targets {
		t.Run(tc.name, func(t *testing.T) {
			out1, err := Generate(omitted, tc.target, &Config{TemplateOptions: tc.opts})
			if err != nil {
				t.Fatalf("Generate omitted (%s): %v", tc.name, err)
			}
			out2, err := Generate(explicit, tc.target, &Config{TemplateOptions: tc.opts})
			if err != nil {
				t.Fatalf("Generate literal (%s): %v", tc.name, err)
			}
			if out1.Code != out2.Code {
				t.Errorf("%s: omitted and explicit pathcase=literal outputs differ", tc.name)
			}
		})
	}
}

func TestTypeScriptServerDoesNotShadowSet(t *testing.T) {
	s := parseCSharpTestSchema(t, `webrpc = v1
name = set-shadow
version = v0.1.0
basepath = /v1

enum Set: string
  - A
  - B

service Example
  - Ping(s: Set) => (ok: bool)
`)
	out, err := Generate(s, "typescript", &Config{TemplateOptions: map[string]any{"server": ""}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.Code, "new globalThis.Set<string>(") {
		t.Errorf("expected TS server to use globalThis.Set<string>")
	}
	if strings.Contains(out.Code, "new Set<string>(") {
		t.Errorf("TS server must not use bare Set<string>, which is shadowed by enum Set")
	}
}
