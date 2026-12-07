package gen

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
)

const pythonTestSchema = `
webrpc = v1

name = python-test
version = v1.0.0
basepath = /rpc

struct Item
  - id: uint64

service Items
  - GetItem(id: uint64) => (item: Item)
`

// The client's default headers; the server sends the header whatever the option.
const pythonHeader = `"Content-Type": "application/json", WEBRPC_HEADER: WEBRPC_HEADER_VALUE}`

func TestPythonWebrpcHeader(t *testing.T) {
	tt := []struct {
		name string
		opts map[string]interface{}
		want bool
	}{
		{name: "default", opts: map[string]interface{}{"client": ""}, want: true},
		{name: "disabled", opts: map[string]interface{}{"client": "", "webrpcHeader": "false"}, want: false},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			out, err := Generate(parseCSharpTestSchema(t, pythonTestSchema), "python", &Config{TemplateOptions: tc.opts})
			if err != nil {
				t.Fatal(err)
			}
			if got := strings.Contains(out.Code, pythonHeader); got != tc.want {
				t.Errorf("expected generated code to contain %q: %v", pythonHeader, tc.want)
			}
		})
	}
}

// Names that Python reserves or that the generated code uses get a "_"
// suffix: they never shadow a builtin or a generated method.
func TestPythonSuffixedNames(t *testing.T) {
	schema := pythonTestSchema + "\nstruct Clash\n  - to_dict: string\n  - self: string\n  - int: int\n  - class: string\n"
	out, err := Generate(parseCSharpTestSchema(t, schema), "python", &Config{TemplateOptions: map[string]interface{}{}})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"    to_dict_: str\n", "    self_: str\n", "    int_: int\n", "    class_: str\n", `"to_dict": self.to_dict_,`, `"class": self.class_,`} {
		if !strings.Contains(out.Code, want) {
			t.Errorf("expected generated code to contain %q", want)
		}
	}
}

// Optional arguments default to None in the client only when every argument
// after them is optional too; the server's protocol takes them all. A method
// comment is the protocol method's docstring, before its "..." body.
func TestPythonMethodSignatures(t *testing.T) {
	schema := pythonTestSchema + "  - Maybe(a?: string, b: string, c?: string, d?: uint32)\n  # Find finds.\n  - Find(q: string) => (n: uint32)\n"
	out, err := Generate(parseCSharpTestSchema(t, schema), "python", &Config{TemplateOptions: map[string]interface{}{"client": "", "server": ""}})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"    def maybe(self, a: str | None, b: str, c: str | None = None, d: int | None = None) -> None:\n",
		"    def maybe(self, ctx: RequestContext, a: str | None, b: str, c: str | None, d: int | None) -> None:\n",
		"    def find(self, ctx: RequestContext, q: str) -> int:\n        \"\"\"Find finds.\"\"\"\n        ...\n",
	} {
		if !strings.Contains(out.Code, want) {
			t.Errorf("expected generated code to contain %q", want)
		}
	}
}

// An output stream's results are an Iterator in the sync protocol, an
// AsyncIterator in the async one, and a StreamReader from the clients; its
// request asks the transport for a live response. A schema without streams
// generates none of it.
func TestPythonStreamSignatures(t *testing.T) {
	schema := pythonTestSchema + "  - Watch(id: uint64) => stream (item: Item, n: uint32)\n  - Pulse() => stream ()\n"
	out, err := Generate(parseCSharpTestSchema(t, schema), "python", &Config{TemplateOptions: map[string]interface{}{"client": "", "server": ""}})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"    def watch(self, ctx: RequestContext, id: int) -> Iterator[tuple[Item | None, int]]:\n",
		"    def watch(self, ctx: RequestContext, id: int) -> AsyncIterator[tuple[Item | None, int]]:\n",
		"    def watch(self, id: int) -> StreamReader[tuple[Item | None, int]]:\n",
		"    def watch(self, id: int) -> AsyncStreamReader[tuple[Item | None, int]]:\n",
		"    def pulse(self, ctx: RequestContext) -> Iterator[None]:\n",
		"    def pulse(self) -> StreamReader[None]:\n",
		"_json_dumps(_body), stream_response=True)",
		"                stream=True,\n",
		"        stream_keep_alive: float | None = 10.0,\n",
	} {
		if !strings.Contains(out.Code, want) {
			t.Errorf("expected %q in:\n%s", want, out.Code)
		}
	}

	out, err = Generate(parseCSharpTestSchema(t, pythonTestSchema), "python", &Config{TemplateOptions: map[string]interface{}{"client": "", "server": ""}})
	if err != nil {
		t.Fatal(err)
	}
	for _, unwanted := range []string{"StreamReader", "stream_keep_alive", "stream=True", "stream_response=True", "_UrllibChunks"} {
		if strings.Contains(out.Code, unwanted) {
			t.Errorf("unexpected %q without streams", unwanted)
		}
	}
}

// File methods: an upload takes WebrpcFile arguments and sends a multipart
// body; a download returns a WebrpcFile, on the client even when its output
// is optional. The client has max_body_size only with streams or file methods.
func TestPythonFileSignatures(t *testing.T) {
	schema := pythonTestSchema + "  - Upload(name: string, data: file, extra?: file, more: []file) => (size: uint64)\n  - Download(id: uint64) => (data?: file)\n"
	out, err := Generate(parseCSharpTestSchema(t, schema), "python", &Config{TemplateOptions: map[string]interface{}{"client": "", "server": ""}})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"class WebrpcFile:\n",
		"    def upload(self, ctx: RequestContext, name: str, data: WebrpcFile, extra: WebrpcFile | None, more: list[WebrpcFile]) -> int:\n",
		"    def upload(self, name: str, data: WebrpcFile, extra: WebrpcFile | None, more: list[WebrpcFile]) -> int:\n",
		"    def download(self, ctx: RequestContext, id: int) -> WebrpcFile | None:\n",
		"    def download(self, id: int) -> WebrpcFile:\n",
		"    async def download(self, id: int) -> WebrpcFile:\n",
		", max_body_size: int = 32 << 20) -> None:\n",
		"        _a[1] = _upload.file(\"data\", 0)\n",
		"        _a[2] = _upload.optional_file(\"extra\", 1)\n",
		"        _a[3] = _upload.files(\"more\", 2, _a[3])\n",
		"                parts=(\"data\", \"extra\", \"more\"),\n",
		"                download=True,\n",
	} {
		if !strings.Contains(out.Code, want) {
			t.Errorf("expected %q in:\n%s", want, out.Code)
		}
	}

	out, err = Generate(parseCSharpTestSchema(t, pythonTestSchema), "python", &Config{TemplateOptions: map[string]interface{}{"client": "", "server": ""}})
	if err != nil {
		t.Fatal(err)
	}
	for _, unwanted := range []string{"WebrpcFile", "max_body_size caps what the client", "_Upload", "_upload_request", "_live"} {
		if strings.Contains(out.Code, unwanted) {
			t.Errorf("unexpected %q without files", unwanted)
		}
	}
}

// A types-only module of a schema whose only declared type is WebrpcFile
// imports dataclass for it.
func TestPythonFileTypesOnly(t *testing.T) {
	schema := "webrpc = v1\n\nname = files\nversion = v1.0.0\nbasepath = /rpc\n\nservice Files\n  - Get(id: uint64) => (data: file)\n"
	out, err := Generate(parseCSharpTestSchema(t, schema), "python", &Config{TemplateOptions: map[string]interface{}{}})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"from dataclasses import dataclass\n", "@dataclass(frozen=True, slots=True)\nclass WebrpcFile:\n"} {
		if !strings.Contains(out.Code, want) {
			t.Errorf("expected %q in:\n%s", want, out.Code)
		}
	}
}

// A method named MaxBodySize is not shadowed by the client's limit.
func TestPythonMaxBodySizeMethod(t *testing.T) {
	schema := pythonTestSchema + "  - MaxBodySize() => (n: uint64)\n  - Download(id: uint64) => (data: file)\n"
	out, err := Generate(parseCSharpTestSchema(t, schema), "python", &Config{TemplateOptions: map[string]interface{}{"client": ""}})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.Code, "self.max_body_size") {
		t.Errorf("the client's limit shadows max_body_size():\n%s", out.Code)
	}
	if !strings.Contains(out.Code, "    def max_body_size(self) -> int:\n") {
		t.Errorf("expected the max_body_size method in:\n%s", out.Code)
	}
}

// Names are reserved only where the generated code defines or imports them.
func TestPythonReservedByMode(t *testing.T) {
	for _, tc := range []struct {
		schema string
		opts   map[string]interface{}
	}{
		{pythonTestSchema + "\ntype Awaitable: string\ntype AsyncTransport: string\n", map[string]interface{}{}},
		{pythonTestSchema + "\nstruct HTTPRequest\n  - id: uint64\n", map[string]interface{}{}},
		{pythonTestSchema + "\nstruct RequestContext\n  - id: uint64\n", map[string]interface{}{"client": ""}},
		{pythonTestSchema + "\nstruct UrllibTransport\n  - id: uint64\n", map[string]interface{}{"server": ""}},
		// The stream readers exist only in a client of a schema with streams.
		{pythonTestSchema + "\nstruct StreamReader\n  - id: uint64\n", map[string]interface{}{"client": ""}},
		{pythonTestSchema + "  - Watch() => stream (n: uint32)\n\nstruct AsyncStreamReader\n  - id: uint64\n", map[string]interface{}{"server": ""}},
		// WebrpcFile exists only in a schema with the file type.
		{pythonTestSchema + "\nstruct WebrpcFile\n  - id: uint64\n", map[string]interface{}{"client": "", "server": ""}},
	} {
		if _, err := Generate(parseCSharpTestSchema(t, tc.schema), "python", &Config{TemplateOptions: tc.opts}); err != nil {
			t.Errorf("%v: %v", tc.opts, err)
		}
	}
}

// pythonRoutedSchema is pythonTestSchema with a REST route on GetItem.
var pythonRoutedSchema = strings.Replace(pythonTestSchema, "  - GetItem(id: uint64) => (item: Item)\n", "  - GetItem(id: uint64) => (item: Item)\n      + GET /items/{id}\n", 1)

// A routed method is called and served on its REST route, not its RPC path,
// which the server no longer answers; the unrouted methods keep theirs.
func TestPythonRoutedSchema(t *testing.T) {
	out, err := Generate(parseCSharpTestSchema(t, pythonRoutedSchema), "python", &Config{TemplateOptions: map[string]interface{}{"client": "", "server": ""}})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`return _rest_request(_base, _headers, "GET", ("rpc", "items", "{id}"), (_Param("id", "uint64", in_path=True),), _body)`,
		"_Route(\n            \"GET\",\n            (\"rpc\", \"items\", \"{id}\"),",
		"params=(_Param(\"id\", \"uint64\", in_path=True),),",
		`(("rpc", "items", "{id}"), "GET, HEAD"),`,
	} {
		if !strings.Contains(out.Code, want) {
			t.Errorf("expected %q in:\n%s", want, out.Code)
		}
	}
	if strings.Contains(out.Code, `"/rpc/Items/GetItem"`) || strings.Contains(out.Code, `("rpc", "Items", "GetItem")`) {
		t.Errorf("a routed method has no RPC path:\n%s", out.Code)
	}
}

// An argument or output with json = - is on the wire only as a REST param:
// the client leaves it out of the body, and the server passes the bound param
// or Go's zero value, never a "-" key of the body.
func TestPythonHiddenArgs(t *testing.T) {
	schema := strings.Replace(pythonTestSchema, "  - GetItem(id: uint64) => (item: Item)\n",
		"  - GetItem(id: uint64) => (item: Item)\n  - Hide(name: string, secret: string, at: timestamp) => (out: string)\n", 1)
	s := parseCSharpTestSchema(t, schema)
	for _, svc := range s.Services {
		for _, m := range svc.Methods {
			if m.Name == "Hide" {
				m.Inputs[1].Meta = append(m.Inputs[1].Meta, map[string]interface{}{"json": "-"})
				m.Inputs[2].Meta = append(m.Inputs[2].Meta, map[string]interface{}{"json": "-"})
			}
		}
	}
	out, err := Generate(s, "python", &Config{TemplateOptions: map[string]interface{}{"client": "", "server": ""}})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"_body: dict[str, Any] = {\n            \"name\": name,\n        }\n",
		`_str(_params["secret"]) if "secret" in _params else "",`,
		`_time(_params["at"]) if "at" in _params else datetime(1, 1, 1, tzinfo=UTC),`,
	} {
		if !strings.Contains(out.Code, want) {
			t.Errorf("expected %q in:\n%s", want, out.Code)
		}
	}
	for _, unwanted := range []string{`"-": `, `_get(_data, "-")`, `_data.get("-")`} {
		if strings.Contains(out.Code, unwanted) {
			t.Errorf("unexpected %q in:\n%s", unwanted, out.Code)
		}
	}
}

// A single empty-struct output reads an empty body as the empty struct only on
// a route that declares 204 or 205; on an RPC path or a 200 route it is an error.
func TestPythonEmptyStructFallback(t *testing.T) {
	schema := pythonTestSchema + "\nstruct Empty\n\nservice Empties\n  - Rpc() => (e: Empty)\n  - Get() => (e: Empty)\n      + GET /empty\n  - Delete() => (e: Empty)\n      + success 200|204\n      + DELETE /empty\n"
	out, err := Generate(parseCSharpTestSchema(t, schema), "python", &Config{TemplateOptions: map[string]interface{}{"client": ""}})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"_EmptiesCodec.rpc_result)", "_EmptiesCodec.get_result)", "_EmptiesCodec.delete_result, Empty)"} {
		if !strings.Contains(out.Code, want) {
			t.Errorf("expected %q in:\n%s", want, out.Code)
		}
	}
}

// The templates exit the process on unsupported input, so the error cases run
// in a subprocess of the test binary.
func TestPythonErrors(t *testing.T) {
	if opts := os.Getenv("WEBRPC_TEST_PYTHON_OPTS"); opts != "" {
		var templateOptions map[string]interface{}
		if err := json.Unmarshal([]byte(opts), &templateOptions); err != nil {
			t.Fatal(err)
		}
		if _, err := Generate(parseCSharpTestSchema(t, os.Getenv("WEBRPC_TEST_PYTHON_SCHEMA")), "python", &Config{TemplateOptions: templateOptions}); err != nil {
			fmt.Fprintln(os.Stderr, err)
		}
		os.Exit(0)
	}

	tt := []struct {
		name   string
		schema string
		opts   map[string]interface{}
		err    string
	}{
		{
			name:   "stream input",
			schema: strings.Replace(pythonTestSchema, "  - GetItem(id: uint64) => (item: Item)", "  - stream Send(id: uint64)", 1),
			err:    "python generator error: streaming inputs are not supported (Items.Send)",
		},
		{
			name:   "stream output named webrpcError",
			schema: pythonTestSchema + "  - Watch() => stream (webrpcError: string)\n",
			err:    `python generator error: the stream Items.Watch has an output with the JSON key "webrpcError", which marks a stream error`,
		},
		{
			name:   "succinct stream output with a webrpcError field",
			schema: pythonTestSchema + "  - Watch(Item) => stream (Event)\n\nstruct Event\n  - err: string\n    + json = webrpcError\n",
			err:    `python generator error: the stream Items.Watch has an output with the JSON key "webrpcError", which marks a stream error`,
		},
		{
			name:   "StreamReader with -client and a stream",
			schema: pythonTestSchema + "  - Watch() => stream (n: uint32)\n\nstruct StreamReader\n  - id: uint64\n",
			opts:   map[string]interface{}{"client": ""},
			err:    `python generator error: the struct StreamReader: the generated module uses the name "StreamReader"`,
		},
		{
			name:   "WebrpcFile with a file method",
			schema: pythonTestSchema + "  - Upload(data: file) => (size: uint64)\n\nstruct WebrpcFile\n  - id: uint64\n",
			opts:   map[string]interface{}{"client": ""},
			err:    `python generator error: the struct WebrpcFile: the generated module uses the name "WebrpcFile"`,
		},
		{
			name:   "WebrpcFile with a file field",
			schema: pythonTestSchema + "\nstruct Blob\n  - data: file\n\nstruct WebrpcFile\n  - id: uint64\n",
			err:    `python generator error: the struct WebrpcFile: the generated module uses the name "WebrpcFile"`,
		},
		{
			name:   "Awaitable with -server",
			schema: pythonTestSchema + "\ntype Awaitable: string\n",
			opts:   map[string]interface{}{"server": ""},
			err:    `python generator error: the alias Awaitable: the generated module uses the name "Awaitable"`,
		},
		{
			name:   "AsyncTransport with -client",
			schema: pythonTestSchema + "\ntype AsyncTransport: string\n",
			opts:   map[string]interface{}{"client": ""},
			err:    `python generator error: the alias AsyncTransport: the generated module uses the name "AsyncTransport"`,
		},
		{
			name:   "async client name",
			schema: pythonTestSchema + "\nstruct AsyncItemsClient\n  - id: uint64\n",
			opts:   map[string]interface{}{"client": ""},
			err:    `python generator error: the struct AsyncItemsClient and the async client of the service Items both define the Python name "AsyncItemsClient"`,
		},
		{
			name:   "async protocol name",
			schema: pythonTestSchema + "\nstruct AsyncItems\n  - id: uint64\n",
			opts:   map[string]interface{}{"server": ""},
			err:    `python generator error: the struct AsyncItems and the async protocol of the service Items both define the Python name "AsyncItems"`,
		},
		{
			name: "unknown option",
			opts: map[string]interface{}{"pkg": "api"},
			err:  `-pkg="api" is not supported target option`,
		},
		{
			name:   "keyword type name",
			schema: strings.ReplaceAll(pythonTestSchema, "Item", "None"),
			err:    `python generator error: the struct None: "None" is a Python keyword`,
		},
		{
			name:   "keyword service name",
			schema: strings.Replace(pythonTestSchema, "service Items", "service None", 1),
			err:    `python generator error: the service None: "None" is a Python keyword`,
		},
		{
			name:   "keyword error name",
			schema: pythonTestSchema + `error 1 None "x"` + "\n",
			err:    `python generator error: the error None: "None" is a Python keyword`,
		},
		{
			name: "method snake case collision",
			schema: strings.Replace(
				pythonTestSchema,
				"  - GetItem(id: uint64) => (item: Item)",
				"  - GetItem(id: uint64) => (item: Item)\n  - get_item(id: uint64) => (item: Item)",
				1,
			),
			err: `python generator error: methods Items.GetItem and Items.get_item both generate the Python method "get_item"`,
		},
		{
			name:   "enum member uses reserved name",
			schema: pythonTestSchema + "\nenum Bad: string\n  - name = \"x\"\n",
			err:    `python generator error: the enum member Bad.name generates the reserved Python member "name"`,
		},
		{
			name:   "enum member collision",
			schema: pythonTestSchema + "\nenum Bad: string\n  - int = \"a\"\n  - int_ = \"b\"\n",
			err:    `python generator error: the enum members Bad.int and Bad.int_ both generate the Python member "int_"`,
		},
		{
			name:   "field snake case collision",
			schema: pythonTestSchema + "\nstruct Clash\n  - userId: string\n  - user_id: string\n",
			err:    `python generator error: the fields Clash.userId and Clash.user_id both generate the Python attribute "user_id"`,
		},
		{
			name:   "argument snake case collision",
			schema: pythonTestSchema + "  - Put(userId: string, user_id: string)\n",
			err:    `python generator error: the arguments userId and user_id of Items.Put both generate the Python parameter "user_id"`,
		},
		{
			name:   "struct and error with one name",
			schema: pythonTestSchema + `error 1 Item "x"` + "\n",
			err:    `python generator error: the struct Item and the error Item both define the Python name "Item"`,
		},
		{
			name:   "struct and service with one name",
			schema: pythonTestSchema + "\nstruct Items\n  - id: uint64\n",
			err:    `python generator error: the struct Items and the service Items both define the Python name "Items"`,
		},
		{
			name:   "struct named like the client",
			schema: pythonTestSchema + "\nstruct ItemsClient\n  - id: uint64\n",
			opts:   map[string]interface{}{"client": ""},
			err:    `python generator error: the struct ItemsClient and the client of the service Items both define the Python name "ItemsClient"`,
		},
		{
			name:   "struct named like a generated class",
			schema: pythonTestSchema + "\nstruct RequestContext\n  - id: uint64\n",
			opts:   map[string]interface{}{"server": ""},
			err:    `python generator error: the struct RequestContext: the generated module uses the name "RequestContext"`,
		},
		{
			name:   "struct named like the server",
			schema: pythonTestSchema + "\nstruct ItemsServer\n  - id: uint64\n",
			opts:   map[string]interface{}{"server": ""},
			err:    `python generator error: the struct ItemsServer and the server of the service Items both define the Python name "ItemsServer"`,
		},
		{
			name:   "struct named like a webrpc error",
			schema: pythonTestSchema + "\nstruct WebrpcBadRequest\n  - id: uint64\n",
			err:    `python generator error: the webrpc error WebrpcBadRequest and the struct WebrpcBadRequest both define the Python name "WebrpcBadRequest"`,
		},
		{
			name:   "struct named like an import",
			schema: pythonTestSchema + "\nstruct Any\n  - id: uint64\n",
			err:    `python generator error: the struct Any: the generated module uses the name "Any"`,
		},
		{
			name:   "enum named like an import",
			schema: pythonTestSchema + "\nenum Protocol: string\n  - A\n",
			err:    `python generator error: the enum Protocol: the generated module uses the name "Protocol"`,
		},
		{
			name:   "alias named like an import",
			schema: pythonTestSchema + "\ntype UTC: string\n",
			err:    `python generator error: the alias UTC: the generated module uses the name "UTC"`,
		},
		{
			name:   "struct named like the error base class",
			schema: pythonTestSchema + "\nstruct WebrpcError\n  - id: uint64\n",
			err:    `python generator error: the struct WebrpcError: the generated module uses the name "WebrpcError"`,
		},
		{
			name:   "error named like a builtin",
			schema: pythonTestSchema + `error 1 ValueError "x"` + "\n",
			err:    `python generator error: the error ValueError: the generated module uses the name "ValueError"`,
		},
		{
			name:   "service named like an import",
			schema: strings.Replace(pythonTestSchema, "service Items", "service Callable", 1),
			err:    `python generator error: the service Callable: the generated module uses the name "Callable"`,
		},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			ridlSchema := tc.schema
			if ridlSchema == "" {
				ridlSchema = pythonTestSchema
			}
			opts, err := json.Marshal(tc.opts)
			if err != nil {
				t.Fatal(err)
			}

			cmd := exec.Command(os.Args[0], "-test.run=^TestPythonErrors$")
			cmd.Env = append(os.Environ(), "WEBRPC_TEST_PYTHON_OPTS="+string(opts), "WEBRPC_TEST_PYTHON_SCHEMA="+ridlSchema)
			out, err := cmd.CombinedOutput()

			exitErr, ok := err.(*exec.ExitError)
			if !ok || exitErr.ExitCode() != 1 {
				t.Fatalf("expected exit code 1, got %v:\n%s", err, out)
			}
			if !strings.Contains(string(out), tc.err) {
				t.Errorf("expected error %q, got:\n%s", tc.err, out)
			}
		})
	}
}
