package gen

import (
	"regexp"
	"testing"
	"testing/fstest"

	"github.com/stretchr/testify/require"
	"github.com/webrpc/webrpc/schema/ridl"
)

// Map values and list elements keep the identity of aliases, enums and byte
// slices however deeply they are nested.
func TestGoNestedCollectionFieldTypes(t *testing.T) {
	const source = `webrpc = v1
name = test
version = v1.0.0

enum Color: string
  - Red

struct Item
  - id: string

type B8: byte
type Label: string

struct Holder
  - bytes: map<string,[]B8>
  - labels: map<string,[]Label>
  - colors: map<string,[]Color>
  - items: map<string,[]Item>
  - nested: map<string,[][]B8>
  - listOfMaps: []map<string,[]B8>
  - listOfLists: [][]B8
  - mapOfMaps: map<string,map<string,[]B8>>
  - plainAlias: map<string,B8>
`
	s, err := ridl.NewParser(fstest.MapFS{"schema.ridl": {Data: []byte(source)}}, "/", "schema.ridl").Parse()
	require.NoError(t, err)
	out, err := Generate(s, "golang", &Config{TemplateOptions: map[string]any{"types": ""}, Format: true})
	require.NoError(t, err)
	require.NoError(t, out.FormatErr)
	for field, goType := range map[string]string{
		"Bytes":       `map[string][]B8`,
		"Labels":      `map[string][]Label`,
		"Colors":      `map[string][]Color`,
		"Items":       `map[string][]*Item`,
		"Nested":      `map[string][][]B8`,
		"ListOfMaps":  `[]map[string][]B8`,
		"ListOfLists": `[][]B8`,
		"MapOfMaps":   `map[string]map[string][]B8`,
		"PlainAlias":  `map[string]B8`,
	} {
		require.Regexp(t, `(?m)^\s+`+field+`\s+`+regexp.QuoteMeta(goType)+`\s+`+"`json:", out.Code)
	}
}
