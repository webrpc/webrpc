package gen

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A struct field hidden with json = - or go.tag.json = - is server-side data.
// No target sends or binds it as a path param, a query param or a file part,
// so that a request can't set it (#738).
func TestHiddenFieldsNeverBind(t *testing.T) {
	const routes = `webrpc = v1
name = hidden
version = v1.0.0
basepath = /rpc

struct Box
  - id: uint64

struct FindRequest
  - id: uint64
  - term?: string
  - secret?: string
    + json = -
  - internal?: string
    + go.tag.json = -
  - box?: Box
    + json = -

struct FindResponse
  - echo: string

service Hidden
  - Find(FindRequest) => (FindResponse)
      + GET /find/{id}
`
	const files = `webrpc = v1
name = hidden
version = v1.0.0
basepath = /rpc

struct Upload
  - name: string
  - doc: file
  - shadow?: file
    + json = -
  - scratch?: file
    + go.tag.json = -

struct SendResponse
  - ok: bool

service Files
  - Send(Upload) => (SendResponse)
`
	for _, tc := range []struct {
		name, schema, target, mode string
		want                       string
		unwanted                   []string
	}{
		{"go server route", routes, "golang", "server", `restQueryOpt(p, "term", "string", &req.Term, restString)`, []string{`p, "-"`, `p, "internal"`, `p, "secret"`, `p, "box"`}},
		{"go client route", routes, "golang", "client", `ub.addQuery("term", `, []string{`addQuery("-"`, `addQuery("internal"`}},
		{"typescript server route", routes, "typescript", "server", "{ name: 'term', type: 'string', optional: true, list: false }] }", []string{"name: '-'", "name: 'internal'", "key: null"}},
		{"javascript server route", routes, "javascript", "server", "{ name: 'term', type: 'string', optional: true, list: false }] }", []string{"name: '-'", "name: 'internal'", "key: null"}},
		{"python client route", routes, "python", "client", `(_Param("id", "uint64", in_path=True), _Param("term", "string", optional=True))`, []string{`_Param("-"`, `_Param("internal"`}},
		{"python server route", routes, "python", "server", `params=(_Param("id", "uint64", in_path=True), _Param("term", "string", optional=True)),`, []string{`_Param("-"`, `_Param("internal"`}},
		{"rust client route", routes, "rust", "client", `&mut webrpc_has_query, "term", `, []string{`&mut webrpc_has_query, "internal"`, `&mut webrpc_has_query, "-"`}},
		{"rust server route", routes, "rust", "server", `webrpc_rest_query_opt(&webrpc_query, "term", `, []string{`&webrpc_query, "internal"`, `&webrpc_query, "-"`}},
		{"csharp client route", routes, "csharp", "client", `__url.AddQuery("term", request.Term);`, []string{`AddQuery("-"`, `AddQuery("internal"`}},

		{"go server part", files, "golang", "server", `newMultipartUpload(r, "doc")`, []string{`upload.file("-")`, `upload.file("scratch")`}},
		{"go client part", files, "golang", "client", `filePart{name: "doc", `, []string{`filePart{name: "-"`, `filePart{name: "scratch"`}},
		{"typescript client part", files, "typescript", "client", "appendFilePart(form, 'doc', ", []string{"appendFilePart(form, '-'", "appendFilePart(form, 'scratch'"}},
		{"typescript server part", files, "typescript", "server", "webrpcFormFile(form, 'doc', ", []string{"webrpcFormFile(form, '-'", "webrpcFormFile(form, 'scratch'"}},
		{"javascript client part", files, "javascript", "client", "appendFilePart(form, 'doc', ", []string{"appendFilePart(form, '-'", "appendFilePart(form, 'scratch'"}},
		{"javascript server part", files, "javascript", "server", "webrpcFormFile(form, 'doc', ", []string{"webrpcFormFile(form, '-'", "webrpcFormFile(form, 'scratch'"}},
		{"python client part", files, "python", "client", `("doc", (upload.doc,)),`, []string{`("scratch", `, `upload.shadow`}},
		{"python server part", files, "python", "server", `parts=("doc",),`, []string{`_upload.optional_file("scratch"`}},
		{"rust client part", files, "rust", "client", `webrpc_parts.extend([("doc", req.doc)]);`, []string{`("-", webrpc_f)`, `("scratch", webrpc_f)`}},
		{"rust server part", files, "rust", "server", `&["doc"]`, []string{`webrpc_upload.file("scratch"`, `webrpc_upload.file("-"`}},
		{"csharp client part", files, "csharp", "client", `__content.AddFile("doc", `, []string{`AddFile("-"`, `AddFile("scratch"`}},
		{"dart client part", files, "dart", "client", "WebrpcFilePart('doc', ", []string{"WebrpcFilePart('-'", "WebrpcFilePart('scratch'"}},
		{"kotlin client part", files, "kotlin", "client", `WebrpcFilePart("doc", `, []string{`WebrpcFilePart("-"`, `WebrpcFilePart("scratch"`}},
		{"swift client part", files, "swift", "client", `WebrpcFilePart(name: "doc", `, []string{`WebrpcFilePart(name: "-"`, `WebrpcFilePart(name: "scratch"`}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out, err := Generate(parseCSharpTestSchema(t, tc.schema), tc.target, &Config{TemplateOptions: map[string]any{tc.mode: ""}})
			require.NoError(t, err)
			// The assertions don't print the generated file.
			assert.True(t, strings.Contains(out.Code, tc.want), "want %q", tc.want)
			for _, unwanted := range tc.unwanted {
				assert.False(t, strings.Contains(out.Code, unwanted), "unwanted %q", unwanted)
			}
		})
	}
}
