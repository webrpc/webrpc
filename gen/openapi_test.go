package gen

import (
	"strings"
	"testing"
)

const openapiWireRIDL = `webrpc = v1
name = wire
version = v0.1.0
basepath = /rpc

struct Req
  - petId: uint64
    + json = pet_id
  - secret: string
    + json = -
  - note?: string
  - n: bigint
  - at: timestamp
  - ratio: float32

service Wire
  - Create(req: Req)
  - Update(id: uint64, name?: string)
`

func TestOpenAPIWireSchemas(t *testing.T) {
	out, err := Generate(parseCSharpTestSchema(t, openapiWireRIDL), "openapi", &Config{TemplateOptions: map[string]any{}})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"required:\n        - pet_id\n        - n\n        - at\n        - ratio\n      properties:\n        pet_id:\n          type: integer\n          format: int64\n          minimum: 0\n        note:",
		"n:\n          type: string\n          pattern: '^-?[0-9]+$'",
		"at:\n          type: string\n          format: date-time",
		"ratio:\n          type: number\n          format: float",
		"Wire_Update_Request:\n      type: object\n      required:\n        - id\n      properties:",
	}
	for _, w := range want {
		if !strings.Contains(out.Code, w) {
			t.Errorf("expected output to contain %q", w)
		}
	}
	for _, bad := range []string{"petId:", "secret:", "type: number\n          example: 0"} {
		if strings.Contains(out.Code, bad) {
			t.Errorf("expected output NOT to contain %q", bad)
		}
	}
}
