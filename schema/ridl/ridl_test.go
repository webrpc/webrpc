package ridl

import (
	"flag"
	"fmt"
	"io"
	"os"
	"testing"
	"testing/fstest"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/webrpc/webrpc/schema"
)

var updateFlag = flag.String("update", "", "update golden file to match tests' current behavior")

func parseString(src string) (*schema.WebRPCSchema, error) {
	fsys := fstest.MapFS{
		"main.ridl": {
			Data: []byte(src),
		},
	}
	return NewParser(fsys, "/", "main.ridl").Parse()
}

func TestRIDLHeader(t *testing.T) {
	{
		buf := `
    name = myapi
    service Example
      - Ping()
  `
		_, err := parseString(buf)
		assert.Error(t, err, `version is required when services are defined`)
	}

	{
		buf := `
    webrpc = v1

    name = myapi1
    name = myapi2
  `
		_, err := parseString(buf)
		assert.Error(t, err, `should not be able to declare "ridl" twice`)
	}

	{
		buf := `
    webrpc = v1 #comment
    # comment
  version = v0.1.1

  name= h_ello-webrpc
  `
		s, err := parseString(buf)
		assert.NoError(t, err)

		assert.Equal(t, "v1", s.WebrpcVersion)
		assert.Equal(t, "h_ello-webrpc", s.SchemaName)
		assert.Equal(t, "v0.1.1", s.SchemaVersion)
		assert.Equal(t, "", s.BasePath)
	}
}

func TestRIDLBasepathRequired(t *testing.T) {
	t.Run("services without basepath", func(t *testing.T) {
		_, err := parseString(`
webrpc = v1
name = example
version = v1.0.0

service Example
  - Ping()
`)
		assert.EqualError(t, err, "schema error: basepath is required when a schema defines services. Add 'basepath = /v1' (recommended for new services), or 'basepath = /rpc' to keep the paths that webrpc-gen used by default before, or any other prefix you prefer.")
	})

	t.Run("no services, no basepath", func(t *testing.T) {
		s, err := parseString(`
webrpc = v1
name = types

struct User
  - id: uint64
`)
		require.NoError(t, err)
		assert.Equal(t, "", s.BasePath)
	})
}

func TestRIDLImportBasepath(t *testing.T) {
	services := func(basepath string) string {
		return "webrpc = v1\nname = services\nversion = v1.0.0\n" + basepath + "\nservice Example\n  - Ping()\n"
	}
	main := func(basepath string) string {
		return "webrpc = v1\nname = main\nversion = v1.0.0\n" + basepath + "\nimport\n  - services.ridl\n"
	}
	// A types-only root importing one type from a file with its own basepath.
	typesRoot := "webrpc = v1\nname = main\n\nimport types.ridl\n  - User\n"
	types := "webrpc = v1\nname = types\nbasepath = /shared\n\nstruct User\n  - id: uint64\n"
	// services.ridl without a basepath, importing nested.ridl.
	servicesImportingNested := "webrpc = v1\nname = services\nversion = v1.0.0\n\nimport\n  - nested.ridl\n\nservice Example\n  - Ping()\n"
	nested := func(basepath string) string {
		return "webrpc = v1\nname = nested\n" + basepath + "\n\nstruct Item\n  - id: uint64\n"
	}

	tt := []struct {
		name         string
		main         string
		imports      string
		nested       string
		err          string
		wantBasePath string
		wantServices int
	}{
		{name: "import without basepath", main: main("basepath = /v1"), imports: services(""), wantBasePath: "/v1/", wantServices: 1},
		{
			name:    "imported services, root without basepath",
			main:    main(""),
			imports: services("basepath = /v1"),
			err:     "schema error: basepath is required when a schema defines services. Add 'basepath = /v1' (recommended for new services), or 'basepath = /rpc' to keep the paths that webrpc-gen used by default before, or any other prefix you prefer.",
		},
		{name: "import with the same basepath", main: main("basepath = /v1"), imports: services("basepath = /v1/"), wantBasePath: "/v1/", wantServices: 1},
		{
			name:    "import with a different basepath",
			main:    main("basepath = /v1"),
			imports: services("basepath = /v2"),
			err:     "schema error: basepath '/v2/' in /services.ridl conflicts with basepath '/v1/' in /main.ridl; a schema has a single basepath",
		},
		{name: "root without basepath, no services, import with basepath", main: typesRoot, wantBasePath: ""},
		{
			name:    "nested import with a different basepath",
			main:    main("basepath = /v1"),
			imports: servicesImportingNested,
			nested:  nested("basepath = /v2"),
			err:     "schema error: basepath '/v2/' in /nested.ridl conflicts with basepath '/v1/' in /main.ridl; a schema has a single basepath",
		},
		{
			name:         "nested import with the same basepath",
			main:         main("basepath = /v1"),
			imports:      servicesImportingNested,
			nested:       nested("basepath = /v1/"),
			wantBasePath: "/v1/",
			wantServices: 1,
		},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			fsys := fstest.MapFS{
				"main.ridl":     {Data: []byte(tc.main)},
				"services.ridl": {Data: []byte(tc.imports)},
				"types.ridl":    {Data: []byte(types)},
				"nested.ridl":   {Data: []byte(tc.nested)},
			}
			s, err := NewParser(fsys, "/", "main.ridl").Parse()
			if tc.err != "" {
				assert.EqualError(t, err, tc.err)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tc.wantBasePath, s.BasePath)
			assert.Len(t, s.Services, tc.wantServices)
		})
	}
}

// A reused Parser reads the files again: an import removed since the last
// Parse no longer counts, and a changed import is checked again.
func TestRIDLParserReuse(t *testing.T) {
	fsys := fstest.MapFS{
		"main.ridl":     {Data: []byte("webrpc = v1\nname = main\nversion = v1.0.0\nbasepath = /v1\n\nimport\n  - services.ridl\n")},
		"services.ridl": {Data: []byte("webrpc = v1\nname = services\nversion = v1.0.0\nbasepath = /v2\n\nservice Example\n  - Ping()\n")},
	}
	p := NewParser(fsys, "/", "main.ridl")

	_, err := p.Parse()
	require.ErrorContains(t, err, "conflicts with basepath '/v1/'")

	fsys["main.ridl"] = &fstest.MapFile{Data: []byte("webrpc = v1\nname = main\nversion = v1.0.0\nbasepath = /v1\n\nservice Local\n  - Ping()\n")}
	s, err := p.Parse()
	require.NoError(t, err)
	require.Len(t, s.Services, 1)
	assert.Equal(t, "Local", s.Services[0].Name)

	fsys["main.ridl"] = &fstest.MapFile{Data: []byte("webrpc = v1\nname = main\nversion = v1.0.0\nbasepath = /v2\n\nimport\n  - services.ridl\n")}
	_, err = p.Parse()
	require.NoError(t, err)

	fsys["services.ridl"] = &fstest.MapFile{Data: []byte("webrpc = v1\nname = services\nversion = v1.0.0\nbasepath = /v3\n\nservice Example\n  - Ping()\n")}
	_, err = p.Parse()
	require.ErrorContains(t, err, "basepath '/v3/' in /services.ridl conflicts")
}

func TestRIDLBasepathAndServiceSlash(t *testing.T) {
	buf := `
webrpc = v1
name = example
version = v1.0.0
basepath = /rpc

service V1/Example
  - Ping()
`
	s, err := parseString(buf)
	require.NoError(t, err)
	require.Len(t, s.Services, 1)
	assert.Equal(t, "/rpc/", s.BasePath)
	assert.Equal(t, "V1/Example", s.Services[0].Name)
}

func TestRIDLImports(t *testing.T) {
	fsys := fstest.MapFS{
		"schema/import-service.ridl": {Data: []byte(`
			webrpc = v1
			version = v0.1.1
			name = ImportService
	
			import
			- types.ridl
			`)},
		"schema/types.ridl": {Data: []byte(`
			webrpc = v1
			version = v1.0.0
			name = types

			import
			  - foo.ridl        # import from current directory
			  - subdir/bar.ridl # import from subdirectory
			  - ../common.ridl  # import from parent directory

			struct ExtraType
			  - name: string
			  - common: Common
			
			error 1000 Unauthorized   "Unauthorized access"   HTTP 401
		`)},
		"schema/foo.ridl": {Data: []byte(`
			webrpc = v1
			version = v0.8.0
			name = foo

			import
			  - ../common.ridl  # import from parent directory again

			struct Foo
			- name: string
			- common: Common	

			error 2000 FooError   "Foo, not enough access"   HTTP 403
		`)},
		"schema/subdir/bar.ridl": {Data: []byte(`
			webrpc = v1
			version = v0.8.0
			name = bar

			struct Bar
			- name: string	

			struct Baz
			- name: string	

			error 3000 BarError   "The bar is too high"   HTTP 400
			`)},
		"common.ridl": {Data: []byte(`
		webrpc = v1
		version = v1.0.0
		name = common

		struct Common
		- name: string	
		`)},
	}

	s, err := NewParser(fsys, "/", "schema/import-service.ridl").Parse()
	require.NoError(t, err)

	assert.Equal(t, "v1", s.WebrpcVersion)
	assert.Equal(t, "ImportService", s.SchemaName)
	assert.Equal(t, "v0.1.1", s.SchemaVersion)

	if assert.Equal(t, 5, len(s.Types)) {
		expected := []string{"Common", "Foo", "Bar", "Baz", "ExtraType"}
		names := make([]string, len(s.Types))
		for i, t := range s.Types {
			names[i] = t.Name
		}
		assert.Equal(t, expected, names)
	}

	if assert.Equal(t, 3, len(s.Errors)) {
		assert.Equal(t, "FooError", string(s.Errors[0].Name))
		assert.Equal(t, "BarError", string(s.Errors[1].Name))
		assert.Equal(t, "Unauthorized", string(s.Errors[2].Name))
	}
}

// TestRIDLImportsDiamondErrors exercises the diamond-import case where two
// sibling schemas each import a shared errors file. The shared file's errors
// must be deduplicated — not rejected as duplicate declarations.
func TestRIDLImportsDiamondErrors(t *testing.T) {
	fsys := fstest.MapFS{
		"schema/main.ridl": {Data: []byte(`
			webrpc = v1
			version = v0.1.0
			basepath = /rpc
			name = main

			import
			- dashboard.ridl
			- backoffice.ridl
			`)},
		"schema/dashboard.ridl": {Data: []byte(`
			webrpc = v1
			version = v0.1.0
			name = dashboard

			import
			- errors.ridl

			service Dashboard
			  - Ping() => (version: string)
			`)},
		"schema/backoffice.ridl": {Data: []byte(`
			webrpc = v1
			version = v0.1.0
			name = backoffice

			import
			- errors.ridl

			service Backoffice
			  - Ping() => (version: string)
			`)},
		"schema/errors.ridl": {Data: []byte(`
			webrpc = v1
			version = v0.1.0
			name = errors

			error 1000 Unauthorized "unauthorized access" HTTP 401
			error 1001 Forbidden    "forbidden"           HTTP 403
			`)},
	}

	s, err := NewParser(fsys, "/", "schema/main.ridl").Parse()
	require.NoError(t, err)

	if assert.Equal(t, 2, len(s.Errors)) {
		assert.Equal(t, "Unauthorized", string(s.Errors[0].Name))
		assert.Equal(t, "Forbidden", string(s.Errors[1].Name))
	}
}

func TestRIDLImportsCycle(t *testing.T) {
	fsys := fstest.MapFS{
		"schema/a.ridl": {Data: []byte(`
			webrpc = v1
			version = v0.1.1
			name = A
	
			import
			- b.ridl
			`)},
		"schema/b.ridl": {Data: []byte(`
			webrpc = v1
			version = v1.0.0
			name = B

			import
			  - c.ridl
		`)},
		"schema/c.ridl": {Data: []byte(`
			webrpc = v1
			version = v0.8.0
			name = foo

			import
			  - a.ridl        # cycles to a
		`)},
	}

	s, err := NewParser(fsys, "/", "schema/a.ridl").Parse()
	assert.ErrorContains(t, err, "circular import")
	assert.Nil(t, s)
	t.Logf("RIDL imports cycle:\n%s", err)
}

func TestRIDLDuplicateEnumSameFile(t *testing.T) {
	fsys := fstest.MapFS{
		"schema/a.ridl": {Data: []byte(`
			webrpc = v1
			version = v0.1.1
			name = A
	
			import
			- b.ridl
			`)},
		"schema/b.ridl": {Data: []byte(`
			webrpc = v1
			version = v1.0.0
			name = B

			import
			  - c.ridl
		`)},
		"schema/c.ridl": {Data: []byte(`
			webrpc = v1
			version = v0.8.0
			name = foo

			enum Foo:uint32
			- USER = 33
			
			enum Foo:uint32
			- USER = 33
		`)},
	}

	s, err := NewParser(fsys, "/", "schema/a.ridl").Parse()
	assert.ErrorContains(t, err, "declared")
	assert.Nil(t, s)
	t.Logf("RIDL duplicate enum same file:\n%s", err)
}

func TestRIDLDuplicateEnumDifferenFiles(t *testing.T) {
	fsys := fstest.MapFS{
		"schema/a.ridl": {Data: []byte(`
			webrpc = v1
			version = v0.1.1
			name = A
	
			import
			- b.ridl
			`)},
		"schema/b.ridl": {Data: []byte(`
			webrpc = v1
			version = v1.0.0
			name = B

			import
			  - c.ridl
			
			enum Foo:uint32
			- USER = 33
		`)},
		"schema/c.ridl": {Data: []byte(`
			webrpc = v1
			version = v0.8.0
			name = foo

			enum Foo:uint32
			- USER = 33
		`)},
	}

	s, err := NewParser(fsys, "/", "schema/a.ridl").Parse()
	assert.ErrorContains(t, err, "declared")
	assert.Nil(t, s)
	t.Logf("RIDL duplicate enum different files:\n%s", err)
}

func TestRIDLDuplicateStructSameFile(t *testing.T) {
	fsys := fstest.MapFS{
		"schema/a.ridl": {Data: []byte(`
			webrpc = v1
			version = v0.1.1
			name = A
	
			import
			- b.ridl
			`)},
		"schema/b.ridl": {Data: []byte(`
			webrpc = v1
			version = v1.0.0
			name = B

			import
			  - c.ridl
		`)},
		"schema/c.ridl": {Data: []byte(`
			webrpc = v1
			version = v0.8.0
			name = foo

			struct Foo
			- a: string
			
			struct Foo
			- a: string
		`)},
	}

	s, err := NewParser(fsys, "/", "schema/a.ridl").Parse()
	assert.ErrorContains(t, err, "declared")
	assert.Nil(t, s)
	t.Logf("RIDL duplicate struct same file:\n%s", err)
}

func TestRIDLDuplicateStructDifferenFiles(t *testing.T) {
	fsys := fstest.MapFS{
		"schema/a.ridl": {Data: []byte(`
			webrpc = v1
			version = v0.1.1
			name = A
	
			import
			- b.ridl
			`)},
		"schema/b.ridl": {Data: []byte(`
			webrpc = v1
			version = v1.0.0
			name = B

			import
			  - c.ridl
			
			struct Foo
			- a: string
		`)},
		"schema/c.ridl": {Data: []byte(`
			webrpc = v1
			version = v0.8.0
			name = foo

			struct Foo
			- a: string
		`)},
	}

	s, err := NewParser(fsys, "/", "schema/a.ridl").Parse()
	assert.ErrorContains(t, err, "declared")
	assert.Nil(t, s)
	t.Logf("RIDL duplicate struct different files:\n%s", err)
}

func TestRIDLEnum(t *testing.T) {
	{
		input := `
    webrpc = v1
    version = v0.1.1
  name = hello-webrpc

          # this is a comment
            # yep
          enum Kind:uint32
            - USER = 33             # comment
            - ADMIN = 44            # comment..

        # or.. just..
        enum   KindTwo:    uint32
          - USER                 # aka, = 0
          - ADMIN         # aka, = 1
          - OTHER
  `
		s, err := parseString(input)
		assert.NoError(t, err)

		assert.Equal(t, "v1", s.WebrpcVersion)
		assert.Equal(t, "hello-webrpc", s.SchemaName)
		assert.Equal(t, "v0.1.1", s.SchemaVersion)

		assert.Equal(t, "Kind", string(s.Types[0].Name))
		assert.Equal(t, "enum", string(s.Types[0].Kind))
		assert.Equal(t, "uint32", string(s.Types[0].Type.String()))

		assert.Equal(t, "USER", string(s.Types[0].Fields[0].Name))
		assert.Equal(t, "ADMIN", string(s.Types[0].Fields[1].Name))

		assert.Equal(t, "33", string(s.Types[0].Fields[0].Value))
		assert.Equal(t, "44", string(s.Types[0].Fields[1].Value))

		assert.Equal(t, (*schema.VarType)(nil), s.Types[0].Fields[0].Type)
		assert.Equal(t, (*schema.VarType)(nil), s.Types[0].Fields[1].Type)

		assert.Equal(t, "KindTwo", string(s.Types[1].Name))
		assert.Equal(t, "enum", string(s.Types[1].Kind))
		assert.Equal(t, "uint32", string(s.Types[1].Type.String()))

		assert.Equal(t, (*schema.VarType)(nil), s.Types[1].Fields[0].Type)
		assert.Equal(t, (*schema.VarType)(nil), s.Types[1].Fields[1].Type)
		assert.Equal(t, (*schema.VarType)(nil), s.Types[1].Fields[2].Type)

		assert.Equal(t, "0", string(s.Types[1].Fields[0].Value))
		assert.Equal(t, "1", string(s.Types[1].Fields[1].Value))
		assert.Equal(t, "2", string(s.Types[1].Fields[2].Value))
	}
}

func TestRIDLEnumStringWithExplicitValues(t *testing.T) {
	{
		// Test string enum with explicit values containing special characters
		input := `
			webrpc = v1
			version = v0.1.0
			name = test

			enum Version: string
				- v1_0 = "v1.0"
				- v1_5 = "v1.5"
				- v2_0 = "v2.0"
		`
		s, err := parseString(input)
		assert.NoError(t, err)

		assert.Equal(t, "Version", string(s.Types[0].Name))
		assert.Equal(t, "enum", string(s.Types[0].Kind))
		assert.Equal(t, "string", string(s.Types[0].Type.String()))

		// Field names
		assert.Equal(t, "v1_0", string(s.Types[0].Fields[0].Name))
		assert.Equal(t, "v1_5", string(s.Types[0].Fields[1].Name))
		assert.Equal(t, "v2_0", string(s.Types[0].Fields[2].Name))

		// Values from explicit assignment
		assert.Equal(t, "v1.0", string(s.Types[0].Fields[0].Value))
		assert.Equal(t, "v1.5", string(s.Types[0].Fields[1].Value))
		assert.Equal(t, "v2.0", string(s.Types[0].Fields[2].Value))
	}

	{
		// Test string enum with quoted explicit values
		input := `
			webrpc = v1
			version = v0.1.0
			name = test

			enum Country: string
				- US = "United States"
				- CA = "Canada"
		`
		s, err := parseString(input)
		assert.NoError(t, err)

		assert.Equal(t, "US", string(s.Types[0].Fields[0].Name))
		assert.Equal(t, "CA", string(s.Types[0].Fields[1].Name))

		assert.Equal(t, "United States", string(s.Types[0].Fields[0].Value))
		assert.Equal(t, "Canada", string(s.Types[0].Fields[1].Value))
	}

	{
		// Test string enum without explicit values defaults to field name
		input := `
			webrpc = v1
			version = v0.1.0
			name = test

			enum Intent: string
				- openSession
				- closeSession
		`
		s, err := parseString(input)
		assert.NoError(t, err)

		assert.Equal(t, "openSession", string(s.Types[0].Fields[0].Name))
		assert.Equal(t, "closeSession", string(s.Types[0].Fields[1].Name))

		// Without explicit value, string enums use the field name as value
		assert.Equal(t, "openSession", string(s.Types[0].Fields[0].Value))
		assert.Equal(t, "closeSession", string(s.Types[0].Fields[1].Value))
	}
}

func TestRIDLErrors(t *testing.T) {
	{
		input := `
			webrpc = v1
			version = v0.1.1
			name = webrpc-errors

			error 500100 MissingArgument "missing argument"
			error 500101 InvalidUsername "invalid username"
			error 400100 MemoryFull      "system memory is full"
			error 400200 Unauthorized    "Unauthorized" HTTP 401
			error 400300 UserNotFound    "user not found"
		`
		s, err := parseString(input)
		assert.NoError(t, err)

		if assert.NotNil(t, s) && assert.Equal(t, 5, len(s.Errors)) {
			assert.Equal(t, 500100, s.Errors[0].Code)
			assert.Equal(t, 500101, s.Errors[1].Code)
			assert.Equal(t, 400100, s.Errors[2].Code)
			assert.Equal(t, 400200, s.Errors[3].Code)
			assert.Equal(t, 400300, s.Errors[4].Code)

			assert.Equal(t, "MissingArgument", s.Errors[0].Name)
			assert.Equal(t, "InvalidUsername", s.Errors[1].Name)
			assert.Equal(t, "MemoryFull", s.Errors[2].Name)
			assert.Equal(t, "Unauthorized", s.Errors[3].Name)
			assert.Equal(t, "UserNotFound", s.Errors[4].Name)

			assert.Equal(t, "missing argument", s.Errors[0].Message)
			assert.Equal(t, "invalid username", s.Errors[1].Message)
			assert.Equal(t, "system memory is full", s.Errors[2].Message)
			assert.Equal(t, "Unauthorized", s.Errors[3].Message)
			assert.Equal(t, "user not found", s.Errors[4].Message)

			assert.Equal(t, 400, s.Errors[0].HTTPStatus)
			assert.Equal(t, 400, s.Errors[1].HTTPStatus)
			assert.Equal(t, 400, s.Errors[2].HTTPStatus)
			assert.Equal(t, 401, s.Errors[3].HTTPStatus)
			assert.Equal(t, 400, s.Errors[4].HTTPStatus)
		}
	}

	{
		input := `
			webrpc = v1
			version = v0.1.1
			name = webrpc-errors

			error 500100 MissingArgument "missing argument"
			error 500100 InvalidUsername "invalid username" # duplicated error code
		`
		s, err := parseString(input)
		assert.Error(t, err)
		assert.Nil(t, s)
	}

	{
		input := `
			webrpc = v1
			version = v0.1.1
			name = webrpc-errors

			error 500100 MissingArgument "missing argument 1"
			error 500101 MissingArgument "missing argument 2" # duplicated error name
		`
		s, err := parseString(input)
		assert.Error(t, err)
		assert.Nil(t, s)
	}

	{
		input := `
			webrpc = v1
			version = v0.1.1
			name = webrpc-errors

			error 4294967296 TooLarge "large code"
		`
		s, err := parseString(input)
		require.NoError(t, err)
		if assert.NotNil(t, s) && assert.Equal(t, 1, len(s.Errors)) {
			assert.Equal(t, 4294967296, s.Errors[0].Code)
		}
	}

	{
		input := `
			webrpc = v1
			version = v0.1.1
			name = webrpc-errors

			error 9223372036854775808 Overflow "overflow code"
		`
		s, err := parseString(input)
		assert.ErrorContains(t, err, "Overflow")
		assert.ErrorContains(t, err, "9223372036854775808")
		assert.Nil(t, s)
	}
}

func TestRIDLTypes(t *testing.T) {
	{
		input := `
    webrpc = v1
    version = v0.1.1
  name = hello-webrpc

  struct Empty
  `
		s, err := parseString(input)
		assert.NoError(t, err)

		assert.Equal(t, "struct", string(s.Types[0].Kind))
		assert.Equal(t, "Empty", string(s.Types[0].Name))
	}

	{
		input := `
    webrpc = v1
    version = v0.1.1
  name = hello-webrpc

  struct Empty # with a, comment
  `
		s, err := parseString(input)
		assert.NoError(t, err)

		assert.Equal(t, "struct", string(s.Types[0].Kind))
		assert.Equal(t, "Empty", string(s.Types[0].Name))

	}

	{
		input := `
    webrpc = v1
    version = v0.1.1
  name = hello-webrpc

  struct Simple # with a, comment
    - ID: uint32
    - Value?: uint32
  `
		s, err := parseString(input)
		assert.NoError(t, err)

		assert.Equal(t, "struct", string(s.Types[0].Kind))
		assert.Equal(t, "Simple", string(s.Types[0].Name))

		assert.Equal(t, "ID", string(s.Types[0].Fields[0].Name))
		assert.Equal(t, "uint32", string(s.Types[0].Fields[0].Type.String()))
		assert.Equal(t, false, s.Types[0].Fields[0].Optional)

		assert.Equal(t, "Value", string(s.Types[0].Fields[1].Name))
		assert.Equal(t, "uint32", string(s.Types[0].Fields[1].Type.String()))
		assert.Equal(t, true, s.Types[0].Fields[1].Optional)
	}

	{
		input := `
    webrpc = v1
    version = v0.1.1
  name = hello-webrpc

  struct Simple # with a-comment an,d meta fields
    - ID: uint32
  - Field2: uint64 # one two #t
      + json = field_2 # a comment
      #
        + go.tag.db = field_3
        #
  - Field3: bool
    + go.tag.db = - # omits the field from db


  struct Simple2 # with a-comment an,d meta fields
  `
		s, err := parseString(input)
		assert.NoError(t, err)

		assert.Equal(t, "struct", string(s.Types[0].Kind))
		assert.Equal(t, "Simple", string(s.Types[0].Name))

		assert.Equal(t, "struct", string(s.Types[1].Kind))
		assert.Equal(t, "Simple2", string(s.Types[1].Name))

		assert.Equal(t, "ID", string(s.Types[0].Fields[0].Name))
		assert.Equal(t, "Field2", string(s.Types[0].Fields[1].Name))
		assert.Equal(t, "Field3", string(s.Types[0].Fields[2].Name))

		assert.Equal(t, "field_2", s.Types[0].Fields[1].Meta[0]["json"])
		assert.Equal(t, "field_3", s.Types[0].Fields[1].Meta[1]["go.tag.db"])

		assert.Equal(t, "-", s.Types[0].Fields[2].Meta[0]["go.tag.db"])
	}

	{
		input := `
    webrpc = v1
    version = v0.1.1
  name = hello-webrpc

  struct Simple # with a-comment an,d meta fields
    - ID: uint32
  - Field2: map<string, string> # one two #t
      + json = field_2 # a comment
        + go.tag.db = field_2
  - Field3: []bool # one two #t
      + json = field_3 # a comment
        + go.tag.db = field_3
  - Field4: [][][]bool # one two #t
      + json = field_4 # a comment
        + go.tag.db = field_4

  struct Simple2 # with a-comment an,d meta fields
  `
		s, err := parseString(input)
		assert.NoError(t, err)

		assert.Equal(t, "map<string,string>", string(s.Types[0].Fields[1].Type.String()))
		assert.Equal(t, "[]bool", string(s.Types[0].Fields[2].Type.String()))
		assert.Equal(t, "[][][]bool", string(s.Types[0].Fields[3].Type.String()))
	}

	{
		input := `
    webrpc = v1
    version = v0.1.1
  name = hello-webrpc

  struct Simple # with a-comment an,d meta fields
    - ID: uint32
  - Field2: map<string, string> # one two #t
      + json = field_2 # a comment
        + go.tag.db = field_2 # a comment
    + go.tag.db.1 = default**:**now**()**,use_zero#000 # # # a comment

        + go.tag.db.2 = default**:**now**()**,use_zero,"// # a comment
        + go.tag.db.3 = "default**:**now**()**,use_zero,// # not a comment" # a comment
        + go.tag.db.4 = default**:**now**()**,use_zero`
		s, err := parseString(input)
		assert.NoError(t, err)

		assert.Equal(t, "map<string,string>", string(s.Types[0].Fields[1].Type.String()))
		assert.Equal(t, "field_2", s.Types[0].Fields[1].Meta[1]["go.tag.db"])
		assert.Equal(t, "default**:**now**()**,use_zero#000", s.Types[0].Fields[1].Meta[2]["go.tag.db.1"])
		assert.Equal(t, `default**:**now**()**,use_zero,"//`, s.Types[0].Fields[1].Meta[3]["go.tag.db.2"])
		assert.Equal(t, "default**:**now**()**,use_zero,// # not a comment", s.Types[0].Fields[1].Meta[4]["go.tag.db.3"])
		assert.Equal(t, "default**:**now**()**,use_zero", s.Types[0].Fields[1].Meta[5]["go.tag.db.4"])
	}
}

func TestRIDLService(t *testing.T) {
	{
		input := `
    webrpc = v1
    version = v0.1.1
    basepath = /rpc
  name = hello-webrpc

  service Pinger
    - Ping()
  `
		s, err := parseString(input)
		assert.NoError(t, err)

		assert.Equal(t, "Pinger", string(s.Services[0].Name))
		assert.Equal(t, "Ping", string(s.Services[0].Methods[0].Name))
	}

	{
		input := `
    webrpc = v1
    version = v0.1.1
    basepath = /rpc
          name = hello-webrpc

          service Simple
          - Ping()
          -  Status() => (status: bool)
          -  StatusStream(q: string) => stream (status: bool)`

		s, err := parseString(input)
		assert.NoError(t, err)

		assert.Equal(t, "Ping", string(s.Services[0].Methods[0].Name))
		assert.Equal(t, "Status", string(s.Services[0].Methods[1].Name))
		assert.Equal(t, "StatusStream", string(s.Services[0].Methods[2].Name))

		assert.Equal(t, 0, len(s.Services[0].Methods[1].Inputs))
		assert.Equal(t, "status", string(s.Services[0].Methods[1].Outputs[0].Name))
		assert.Equal(t, "bool", s.Services[0].Methods[1].Outputs[0].Type.String())

		assert.Equal(t, "q", string(s.Services[0].Methods[2].Inputs[0].Name))
		assert.Equal(t, "string", s.Services[0].Methods[2].Inputs[0].Type.String())

		assert.Equal(t, "status", string(s.Services[0].Methods[2].Outputs[0].Name))
		assert.Equal(t, "bool", s.Services[0].Methods[2].Outputs[0].Type.String())
	}

	{
		input := `
    webrpc = v1
    version = v0.1.1
    basepath = /rpc
    name = hello-webrpc

    service Simple
      -  stream Ping(code?: uint32) => (code: bool)
      -  PingStream(text: string) => stream (code?: bool)
    `
		s, err := parseString(input)
		assert.NoError(t, err)

		assert.Equal(t, "Ping", string(s.Services[0].Methods[0].Name))
		assert.True(t, s.Services[0].Methods[0].StreamInput)
		assert.False(t, s.Services[0].Methods[0].StreamOutput)
		assert.True(t, s.Services[0].Methods[0].Inputs[0].Optional)

		assert.False(t, s.Services[0].Methods[1].StreamInput)
		assert.True(t, s.Services[0].Methods[1].StreamOutput)
		assert.True(t, s.Services[0].Methods[1].Outputs[0].Optional)
	}

	{
		input := `
    webrpc = v1
    version = v0.1.1
    basepath = /rpc
    name = hello-webrpc

    service Simple
    -  Ping(header: map<string,[][]string>) => (code: bool)
      -  stream VerifyUsers(seq: int32, header?: map<string,[]string>, ids: []uint64) => (code?: bool, ids: []bool)
    - MoreTest(n: uint64, stuff: []map<uint64,   map<int32,             string>>, etc: string) => (code: bool)`
		s, err := parseString(input)
		assert.NoError(t, err)

		assert.Equal(t, "map<string,[][]string>", s.Services[0].Methods[0].Inputs[0].Type.String())
		assert.Equal(t, "[]map<uint64,map<int32,string>>", s.Services[0].Methods[2].Inputs[1].Type.String())
	}

	{
		input := `
    webrpc = v1
    version = v0.1.1
    basepath = /rpc
          name = hello-webrpc

					struct GetArticleRequest
						- articleId: uint32
							+ go.field.name = ArticleID

					struct GetArticleResponse
						- title: string

          service Simple
          - Ping()
          -  Status() => (status: bool)
          -  GetArticle(GetArticleRequest) => (GetArticleResponse)`

		s, err := parseString(input)
		assert.NoError(t, err)

		assert.Equal(t, "Ping", string(s.Services[0].Methods[0].Name))
		assert.Equal(t, "Status", string(s.Services[0].Methods[1].Name))
		assert.Equal(t, "GetArticle", string(s.Services[0].Methods[2].Name))

		assert.Equal(t, 0, len(s.Services[0].Methods[1].Inputs))
		assert.Equal(t, "status", string(s.Services[0].Methods[1].Outputs[0].Name))
		assert.Equal(t, "bool", s.Services[0].Methods[1].Outputs[0].Type.String())

		assert.Equal(t, 1, len(s.Services[0].Methods[2].Inputs))
		assert.Equal(t, "getArticleRequest", s.Services[0].Methods[2].Inputs[0].Name)
		assert.Equal(t, "GetArticleRequest", s.Services[0].Methods[2].Inputs[0].Type.String())

		assert.Equal(t, 1, len(s.Services[0].Methods[2].Outputs))
		assert.Equal(t, "getArticleResponse", s.Services[0].Methods[2].Outputs[0].Name)
		assert.Equal(t, "GetArticleResponse", s.Services[0].Methods[2].Outputs[0].Type.String())

		assert.True(t, s.Services[0].Methods[2].Succinct)
	}
}

func TestRIDLParse(t *testing.T) {
	fp, err := os.Open("_example/example0.ridl")
	assert.NoError(t, err)

	buf, err := io.ReadAll(fp)
	assert.NoError(t, err)

	s, err := parseString(string(buf))
	assert.NoError(t, err)

	jout, err := s.ToJSON()
	assert.NoError(t, err)

	assert.NotZero(t, jout)
}

func TestRIDLImportsExample1(t *testing.T) {
	exampleDirFS := os.DirFS("./_example")

	r := NewParser(exampleDirFS, "/", "example1.ridl")
	s, err := r.Parse()
	assert.NoError(t, err)

	jout, err := s.ToJSON()
	assert.NoError(t, err)

	current := []byte(jout)

	golden, err := os.ReadFile("./_example/example1-golden.json")
	assert.NoError(t, err)

	if *updateFlag == "./_example/example1-golden.json" {
		assert.NoError(t, os.WriteFile("./_example/example1-golden.json", current, 0o644))
		return
	}

	if !cmp.Equal(golden, current) {
		t.Error(cmp.Diff(golden, current))
		t.Log("To update the golden file, run go test ./schema/ridl -update=./_example/example1-golden.json")
	}
}

func TestRIDLImportsExample2(t *testing.T) {
	exampleDirFS := os.DirFS("./_example")

	r := NewParser(exampleDirFS, "/", "example2.ridl")
	s, err := r.Parse()
	assert.NoError(t, err)

	jout, err := s.ToJSON()
	assert.NoError(t, err)

	current := []byte(jout)

	golden, err := os.ReadFile("./_example/example2-golden.json")
	assert.NoError(t, err)

	if *updateFlag == "./_example/example2-golden.json" {
		assert.NoError(t, os.WriteFile("./_example/example2-golden.json", current, 0o644))
		return
	}

	if !cmp.Equal(golden, current) {
		t.Error(cmp.Diff(golden, current))
		t.Log("To update the golden file, run go test -update=./_example/example2-golden.json")
	}
}

func TestRIDLTypeAlias(t *testing.T) {
	input := `
		webrpc = v1
		version = v0.1.0
		name = test

		type Banana: string
		type Age: uint32
	`
	s, err := parseString(input)
	assert.NoError(t, err)

	assert.Equal(t, 2, len(s.Types))

	assert.Equal(t, "Banana", s.Types[0].Name)
	assert.Equal(t, "alias", s.Types[0].Kind)
	assert.Equal(t, "string", s.Types[0].Type.String())

	assert.Equal(t, "Age", s.Types[1].Name)
	assert.Equal(t, "alias", s.Types[1].Kind)
	assert.Equal(t, "uint32", s.Types[1].Type.String())
}

func TestRIDLTypeAliasWithMeta(t *testing.T) {
	input := `
		webrpc = v1
		version = v0.1.0
		name = test

		type Banana: string
			+ go.type = MyBanana
			+ ts.type = string

		type Age: uint32
			+ go.type = uint64
	`
	s, err := parseString(input)
	assert.NoError(t, err)

	assert.Equal(t, 2, len(s.Types))

	// Banana
	assert.Equal(t, "Banana", s.Types[0].Name)
	assert.Equal(t, "alias", s.Types[0].Kind)
	assert.Equal(t, "string", s.Types[0].Type.String())
	assert.Equal(t, 2, len(s.Types[0].Meta))
	assert.Equal(t, "MyBanana", s.Types[0].Meta[0]["go.type"])
	assert.Equal(t, "string", s.Types[0].Meta[1]["ts.type"])

	// Age
	assert.Equal(t, "Age", s.Types[1].Name)
	assert.Equal(t, "alias", s.Types[1].Kind)
	assert.Equal(t, "uint32", s.Types[1].Type.String())
	assert.Equal(t, 1, len(s.Types[1].Meta))
	assert.Equal(t, "uint64", s.Types[1].Meta[0]["go.type"])
}

func TestRIDLFileType(t *testing.T) {
	{
		// Valid placements: file/[]file inputs, input struct with top-level
		// file fields, and a single file output.
		input := `
			webrpc = v1
			version = v0.1.0
			basepath = /rpc
			name = test

			struct UploadReportRequest
				- title: string
				- document: file
				- attachments: []file

			service FileService
				- UploadAvatar(avatar: file) => (ok: bool)
				- UploadAttachments(attachments: []file)
				- UploadReport(req: UploadReportRequest) => (id: uint64)
				- DownloadReport(id: uint64) => (report: file)
		`
		s, err := parseString(input)
		require.NoError(t, err)

		req := s.GetTypeByName("UploadReportRequest")
		require.NotNil(t, req)
		assert.Equal(t, "file", req.Fields[1].Type.String())
		assert.Equal(t, "[]file", req.Fields[2].Type.String())

		assert.Equal(t, "file", s.Services[0].Methods[0].Inputs[0].Type.String())
		assert.Equal(t, "[]file", s.Services[0].Methods[1].Inputs[0].Type.String())
		assert.Equal(t, "file", s.Services[0].Methods[3].Outputs[0].Type.String())
	}

	{
		// []file is not a valid output.
		input := `
			webrpc = v1
			version = v0.1.0
			basepath = /rpc
			name = test

			service FileService
				- DownloadAll() => (files: []file)
		`
		_, err := parseString(input)
		assert.ErrorContains(t, err, "only a single 'file' output is allowed")
	}

	{
		// file output cannot mix with other outputs.
		input := `
			webrpc = v1
			version = v0.1.0
			basepath = /rpc
			name = test

			service FileService
				- Download() => (report: file, etag: string)
		`
		_, err := parseString(input)
		assert.ErrorContains(t, err, "only output")
	}

	{
		// file-carrying struct cannot be nested in another struct.
		input := `
			webrpc = v1
			version = v0.1.0
			basepath = /rpc
			name = test

			struct Payload
				- data: file

			struct Wrapper
				- payload: Payload

			service FileService
				- Upload(req: Wrapper)
		`
		_, err := parseString(input)
		assert.ErrorContains(t, err, "field 'payload' of struct 'Wrapper'")
	}

	{
		// file-carrying struct cannot be used as an output.
		input := `
			webrpc = v1
			version = v0.1.0
			basepath = /rpc
			name = test

			struct Payload
				- data: file

			service FileService
				- GetPayload() => (payload: Payload)
		`
		_, err := parseString(input)
		assert.ErrorContains(t, err, "GetPayload")
	}

	{
		// file cannot be used in maps.
		input := `
			webrpc = v1
			version = v0.1.0
			basepath = /rpc
			name = test

			service FileService
				- Upload(files: map<string,file>)
		`
		_, err := parseString(input)
		assert.ErrorContains(t, err, "invalid file placement")
	}

	{
		// file cannot be nested deeper than a single list level.
		input := `
			webrpc = v1
			version = v0.1.0
			basepath = /rpc
			name = test

			service FileService
				- Upload(files: [][]file)
		`
		_, err := parseString(input)
		assert.ErrorContains(t, err, "invalid file placement")
	}

	{
		// aliases cannot be declared over file.
		input := `
			webrpc = v1
			version = v0.1.0
			basepath = /rpc
			name = test

			type Upload: file

			service FileService
				- Ping()
		`
		_, err := parseString(input)
		assert.ErrorContains(t, err, "alias 'Upload'")
	}

	{
		// streaming methods cannot use files.
		input := `
			webrpc = v1
			version = v0.1.0
			basepath = /rpc
			name = test

			service FileService
				- Upload(data: file) => stream (ok: bool)
		`
		_, err := parseString(input)
		assert.ErrorContains(t, err, "streaming")
	}

	{
		// Succinct form: the file core type is allowed as a method's single
		// download output.
		input := `
			webrpc = v1
			version = v0.1.0
			basepath = /rpc
			name = test

			struct DownloadAvatarRequest
				- userId: uint64

			service FileService
				- DownloadAvatar(DownloadAvatarRequest) => (file)
		`
		s, err := parseString(input)
		require.NoError(t, err)

		m := s.Services[0].Methods[0]
		assert.True(t, m.Succinct)
		assert.Equal(t, "downloadAvatarRequest", m.Inputs[0].Name)
		assert.Equal(t, "file", m.Outputs[0].Type.String())
	}

	{
		// Succinct form: direct file input is forbidden; suggest named form.
		input := `
			webrpc = v1
			version = v0.1.0
			basepath = /rpc
			name = test

			service FileService
				- Echo(file) => (file)
		`
		_, err := parseString(input)
		assert.ErrorContains(t, err, "succinct file input")
		assert.ErrorContains(t, err, "Echo(data: file) => (data: file)")
		assert.ErrorContains(t, err, "Echo(EchoRequest) => (file)")
	}
}

func TestRIDLTypeAliasUsage(t *testing.T) {
	input := `
		webrpc = v1
		version = v0.1.0
		basepath = /rpc
		name = test

		type Banana: string
		type Age: uint32

		struct User
			- name: Banana
			- age: Age
			- tags?: []Banana

		service Fruits
			- GetUser(name: Banana) => (user: User)
			- SetAge(age: Age)
	`
	s, err := parseString(input)
	assert.NoError(t, err)

	// struct fields using alias types
	userType := s.GetTypeByName("User")
	assert.NotNil(t, userType)

	assert.Equal(t, "Banana", userType.Fields[0].Type.String())
	assert.Equal(t, "Age", userType.Fields[1].Type.String())
	assert.Equal(t, "[]Banana", userType.Fields[2].Type.String())

	// method arguments using alias types
	assert.Equal(t, 1, len(s.Services))
	assert.Equal(t, 2, len(s.Services[0].Methods))

	getUser := s.Services[0].Methods[0]
	assert.Equal(t, "Banana", getUser.Inputs[0].Type.String())
	assert.Equal(t, "User", getUser.Outputs[0].Type.String())

	setAge := s.Services[0].Methods[1]
	assert.Equal(t, "Age", setAge.Inputs[0].Type.String())
}

func TestRIDLServiceAndTypeNameInitialLetter(t *testing.T) {
	for _, svcName := range []string{"users", "_Internal"} {
		t.Run("service/"+svcName, func(t *testing.T) {
			input := fmt.Sprintf(`
				webrpc = v1
				name = test
				version = v1.0.0
				basepath = /v1

				service %s
					- Ping()
			`, svcName)
			_, err := parseString(input)
			assert.EqualError(t, err, fmt.Sprintf("schema error: service name must start with upper case: '%s'", svcName))
		})
	}

	for _, svcName := range []string{"Écho", "écho", "Дерево"} {
		t.Run("service/non-ascii/"+svcName, func(t *testing.T) {
			input := fmt.Sprintf(`
				webrpc = v1
				name = test
				version = v1.0.0
				basepath = /v1

				service %s
					- Ping()
			`, svcName)
			_, err := parseString(input)
			assert.Error(t, err)
		})
	}

	for _, typName := range []string{"user", "_Hidden"} {
		t.Run("type/"+typName, func(t *testing.T) {
			input := fmt.Sprintf(`
				webrpc = v1
				name = test
				version = v1.0.0

				struct %s
					- id: uint64
			`, typName)
			_, err := parseString(input)
			assert.EqualError(t, err, fmt.Sprintf("schema error: type name must start with upper case for '%s'", typName))
		})
	}

	for _, typName := range []string{"Éclair", "élan", "Дерево"} {
		t.Run("type/non-ascii/"+typName, func(t *testing.T) {
			input := fmt.Sprintf(`
				webrpc = v1
				name = test
				version = v1.0.0

				struct %s
					- id: uint64
			`, typName)
			_, err := parseString(input)
			assert.Error(t, err)
		})
	}

	t.Run("valid service with lowercase method", func(t *testing.T) {
		input := `
			webrpc = v1
			name = test
			version = v1.0.0
			basepath = /v1

			service Users
				- ping()
		`
		_, err := parseString(input)
		require.NoError(t, err)
	})
}

func TestMapKeyValidation(t *testing.T) {
	t.Run("struct as map key", func(t *testing.T) {
		input := `
			webrpc = v1
			name = test
			version = v1.0.0

			struct Key
				- id: string

			struct Holder
				- items: map<Key, string>
		`
		_, err := parseString(input)
		require.Error(t, err)
		assert.ErrorContains(t, err, "map key must be")
	})

	t.Run("alias of enum as map key", func(t *testing.T) {
		input := `
			webrpc = v1
			name = test
			version = v1.0.0

			enum Kind: string
				- A

			type KindAlias: Kind

			struct Holder
				- items: map<KindAlias, string>
		`
		_, err := parseString(input)
		require.NoError(t, err)
	})

	t.Run("alias of struct as map key", func(t *testing.T) {
		input := `
			webrpc = v1
			name = test
			version = v1.0.0

			struct Key
				- id: string

			type KeyAlias: Key

			struct Holder
				- items: map<KeyAlias, string>
		`
		_, err := parseString(input)
		require.Error(t, err)
		assert.ErrorContains(t, err, "map key must be")
	})

	t.Run("enum as map key", func(t *testing.T) {
		input := `
			webrpc = v1
			name = test
			version = v1.0.0

			enum Kind: string
				- A

			struct Holder
				- items: map<Kind, string>
		`
		_, err := parseString(input)
		require.NoError(t, err)
	})
}
