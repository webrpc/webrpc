package schema

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func parseFileTestSchema(t *testing.T, types string, methods string) (*WebRPCSchema, error) {
	t.Helper()
	input := fmt.Sprintf(`{
		"webrpc": "v1",
		"name": "example",
		"version": "v0.0.1",
		"basepath": "/rpc",
		"types": [%s],
		"services": [
			{
				"name": "Example",
				"methods": [%s]
			}
		]
	}`, types, methods)
	return ParseSchemaJSON([]byte(input))
}

func TestFileTypeValidPlacements(t *testing.T) {
	// Single file input argument.
	_, err := parseFileTestSchema(t, ``, `
		{
			"name": "UploadAvatar",
			"inputs": [{"name": "avatar", "type": "file"}],
			"outputs": [{"name": "ok", "type": "bool"}]
		}
	`)
	require.NoError(t, err)

	// []file input argument.
	_, err = parseFileTestSchema(t, ``, `
		{
			"name": "UploadAttachments",
			"inputs": [{"name": "attachments", "type": "[]file"}],
			"outputs": []
		}
	`)
	require.NoError(t, err)

	// Struct with top-level file fields used as a method input.
	_, err = parseFileTestSchema(t, `
		{
			"kind": "struct",
			"name": "UploadReportRequest",
			"fields": [
				{"name": "title", "type": "string"},
				{"name": "document", "type": "file"},
				{"name": "attachments", "type": "[]file"}
			]
		}
	`, `
		{
			"name": "UploadReport",
			"inputs": [{"name": "req", "type": "UploadReportRequest"}],
			"outputs": [{"name": "id", "type": "uint64"}]
		}
	`)
	require.NoError(t, err)

	// Single file output (download method).
	_, err = parseFileTestSchema(t, ``, `
		{
			"name": "DownloadReport",
			"inputs": [{"name": "id", "type": "uint64"}],
			"outputs": [{"name": "report", "type": "file"}]
		}
	`)
	require.NoError(t, err)

	// Two struct inputs with file fields disambiguated via json meta.
	_, err = parseFileTestSchema(t, `
		{
			"kind": "struct",
			"name": "A",
			"fields": [{"name": "data", "type": "file", "meta": [{"json": "first"}]}]
		},
		{
			"kind": "struct",
			"name": "B",
			"fields": [{"name": "data", "type": "file", "meta": [{"json": "second"}]}]
		}
	`, `
		{
			"name": "UploadBoth",
			"inputs": [{"name": "a", "type": "A"}, {"name": "b", "type": "B"}],
			"outputs": []
		}
	`)
	require.NoError(t, err)
}

func TestFileTypeDuplicatePartNames(t *testing.T) {
	// Two struct inputs whose file fields share the same multipart part name.
	_, err := parseFileTestSchema(t, `
		{
			"kind": "struct",
			"name": "A",
			"fields": [{"name": "data", "type": "file"}]
		},
		{
			"kind": "struct",
			"name": "B",
			"fields": [{"name": "data", "type": "file"}]
		}
	`, `
		{
			"name": "Upload",
			"inputs": [{"name": "a", "type": "A"}, {"name": "b", "type": "B"}],
			"outputs": []
		}
	`)
	assert.ErrorContains(t, err, "Upload")
	assert.ErrorContains(t, err, "duplicate multipart file part name 'data'")
	assert.ErrorContains(t, err, "'a'")
	assert.ErrorContains(t, err, "'b'")

	// Direct file argument colliding with a struct input's file field.
	_, err = parseFileTestSchema(t, `
		{
			"kind": "struct",
			"name": "A",
			"fields": [{"name": "data", "type": "file"}]
		}
	`, `
		{
			"name": "UploadMixed",
			"inputs": [{"name": "data", "type": "file"}, {"name": "a", "type": "A"}],
			"outputs": []
		}
	`)
	assert.ErrorContains(t, err, "UploadMixed")
	assert.ErrorContains(t, err, "duplicate multipart file part name 'data'")

	// Two struct inputs whose file fields collide via json meta (file and []file).
	_, err = parseFileTestSchema(t, `
		{
			"kind": "struct",
			"name": "A",
			"fields": [{"name": "first", "type": "file", "meta": [{"json": "data"}]}]
		},
		{
			"kind": "struct",
			"name": "B",
			"fields": [{"name": "second", "type": "[]file", "meta": [{"json": "data"}]}]
		}
	`, `
		{
			"name": "UploadAliasedParts",
			"inputs": [{"name": "a", "type": "A"}, {"name": "b", "type": "B"}],
			"outputs": []
		}
	`)
	assert.ErrorContains(t, err, "UploadAliasedParts")
	assert.ErrorContains(t, err, "duplicate multipart file part name 'data'")
}

func TestFileTypeForbiddenPlacements(t *testing.T) {
	// []file as method output.
	_, err := parseFileTestSchema(t, ``, `
		{
			"name": "DownloadAll",
			"inputs": [],
			"outputs": [{"name": "files", "type": "[]file"}]
		}
	`)
	assert.ErrorContains(t, err, "DownloadAll")
	assert.ErrorContains(t, err, "only a single 'file' output is allowed")

	// file output mixed with other outputs.
	_, err = parseFileTestSchema(t, ``, `
		{
			"name": "DownloadWithMeta",
			"inputs": [],
			"outputs": [
				{"name": "report", "type": "file"},
				{"name": "etag", "type": "string"}
			]
		}
	`)
	assert.ErrorContains(t, err, "DownloadWithMeta")
	assert.ErrorContains(t, err, "only output")

	// file-carrying struct used as a method output.
	_, err = parseFileTestSchema(t, `
		{
			"kind": "struct",
			"name": "Payload",
			"fields": [{"name": "data", "type": "file"}]
		}
	`, `
		{
			"name": "GetPayload",
			"inputs": [],
			"outputs": [{"name": "payload", "type": "Payload"}]
		}
	`)
	assert.ErrorContains(t, err, "GetPayload")

	// file-carrying struct nested as a field of another struct.
	_, err = parseFileTestSchema(t, `
		{
			"kind": "struct",
			"name": "Payload",
			"fields": [{"name": "data", "type": "file"}]
		},
		{
			"kind": "struct",
			"name": "Wrapper",
			"fields": [{"name": "payload", "type": "Payload"}]
		}
	`, `
		{
			"name": "Upload",
			"inputs": [{"name": "req", "type": "Wrapper"}],
			"outputs": []
		}
	`)
	assert.ErrorContains(t, err, "field 'payload' of struct 'Wrapper'")

	// file inside a map.
	_, err = parseFileTestSchema(t, ``, `
		{
			"name": "UploadMap",
			"inputs": [{"name": "files", "type": "map<string,file>"}],
			"outputs": []
		}
	`)
	assert.ErrorContains(t, err, "UploadMap")
	assert.ErrorContains(t, err, "invalid file placement")

	// file nested deeper than a single list level.
	_, err = parseFileTestSchema(t, ``, `
		{
			"name": "UploadNested",
			"inputs": [{"name": "files", "type": "[][]file"}],
			"outputs": []
		}
	`)
	assert.ErrorContains(t, err, "UploadNested")
	assert.ErrorContains(t, err, "invalid file placement")

	// list of file-carrying structs as input.
	_, err = parseFileTestSchema(t, `
		{
			"kind": "struct",
			"name": "Payload",
			"fields": [{"name": "data", "type": "file"}]
		}
	`, `
		{
			"name": "UploadMany",
			"inputs": [{"name": "payloads", "type": "[]Payload"}],
			"outputs": []
		}
	`)
	assert.ErrorContains(t, err, "UploadMany")
	assert.ErrorContains(t, err, "invalid file placement")

	// alias over file.
	_, err = parseFileTestSchema(t, `
		{
			"kind": "alias",
			"name": "Upload",
			"type": "file"
		}
	`, `
		{
			"name": "Ping",
			"inputs": [],
			"outputs": []
		}
	`)
	assert.ErrorContains(t, err, "alias 'Upload'")

	// streaming methods cannot use files.
	_, err = parseFileTestSchema(t, ``, `
		{
			"name": "StreamUpload",
			"streamOutput": true,
			"inputs": [{"name": "data", "type": "file"}],
			"outputs": [{"name": "ok", "type": "bool"}]
		}
	`)
	assert.ErrorContains(t, err, "StreamUpload")
	assert.ErrorContains(t, err, "streaming")

	// succinct direct file input.
	_, err = parseFileTestSchema(t, ``, `
		{
			"name": "Echo",
			"succinct": true,
			"inputs": [{"name": "file", "type": "file"}],
			"outputs": [{"name": "file", "type": "file"}]
		}
	`)
	assert.ErrorContains(t, err, "Echo")
	assert.ErrorContains(t, err, "succinct file input")
	assert.ErrorContains(t, err, "Echo(data: file) => (data: file)")
	assert.ErrorContains(t, err, "Echo(EchoRequest) => (file)")

	// succinct direct []file input.
	_, err = parseFileTestSchema(t, ``, `
		{
			"name": "UploadAll",
			"succinct": true,
			"inputs": [{"name": "files", "type": "[]file"}],
			"outputs": [{"name": "file", "type": "file"}]
		}
	`)
	assert.ErrorContains(t, err, "UploadAll")
	assert.ErrorContains(t, err, "succinct []file input")
	assert.ErrorContains(t, err, "UploadAll(data: []file) => (data: file)")
}
