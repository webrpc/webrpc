package ridl

import (
	"fmt"
	"testing"
	"testing/fstest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/webrpc/webrpc/schema"
)

func TestRIDLPathCaseHeader(t *testing.T) {
	valid := []struct {
		raw  string
		want string
	}{
		{"literal", ""},
		{"Literal", ""},
		{"camelCase", schema.PathCaseCamel},
		{"camelcase", schema.PathCaseCamel},
		{"CAMELCASE", schema.PathCaseCamel},
		{"PascalCase", schema.PathCasePascal},
		{"pascalcase", schema.PathCasePascal},
	}
	for _, tc := range valid {
		t.Run("valid/"+tc.raw, func(t *testing.T) {
			s, err := parseString(fmt.Sprintf(`
webrpc = v1
name = test
version = v1.0.0
basepath = /v1
pathcase = %s

service Example
  - GetUser()
`, tc.raw))
			require.NoError(t, err)
			assert.Equal(t, tc.want, s.PathCase)
		})
	}

	t.Run("repeated header", func(t *testing.T) {
		_, err := parseString(`
webrpc = v1
name = test
version = v1.0.0
basepath = /v1
pathcase = camelCase
pathcase = PascalCase

service Example
  - GetUser()
`)
		assert.ErrorContains(t, err, "pathcase was previously declared")
	})

	t.Run("repeated literal header", func(t *testing.T) {
		_, err := parseString(`
webrpc = v1
name = test
version = v1.0.0
basepath = /v1
pathcase = literal
pathcase = literal

service Example
  - GetUser()
`)
		assert.ErrorContains(t, err, "pathcase was previously declared")
	})

	t.Run("invalid value", func(t *testing.T) {
		_, err := parseString(`
webrpc = v1
name = test
version = v1.0.0
basepath = /v1
pathcase = snake_case

service Example
  - GetUser()
`)
		assert.EqualError(t, err, "schema error: invalid pathcase 'snake_case': valid values are literal, camelCase, PascalCase")
	})
}

func TestRIDLPathCaseImports(t *testing.T) {
	headerLine := func(pc string) string {
		if pc == "omitted" {
			return ""
		}
		return "pathcase = " + pc + "\n"
	}
	effective := func(pc string) string {
		if pc == "omitted" || pc == "literal" {
			return "literal"
		}
		return pc
	}

	roots := []string{"omitted", "literal", "camelCase"}
	children := []string{"omitted", "literal", "camelCase", "PascalCase"}

	for _, rootPC := range roots {
		for _, childPC := range children {
			t.Run(fmt.Sprintf("root=%s/child=%s", rootPC, childPC), func(t *testing.T) {
				fsys := fstest.MapFS{
					"root.ridl": {Data: []byte(fmt.Sprintf(`webrpc = v1
name = root
version = v1.0.0
basepath = /v1
%s
import ./child.ridl
`, headerLine(rootPC)))},
					"child.ridl": {Data: []byte(fmt.Sprintf(`webrpc = v1
name = child
version = v1.0.0
%s
service Child
  - GetItem()
`, headerLine(childPC)))},
				}

				s, err := NewParser(fsys, "/", "root.ridl").Parse()
				wantConflict := childPC != "omitted" && effective(childPC) != effective(rootPC)
				if wantConflict {
					assert.EqualError(t, err, fmt.Sprintf("schema error: pathcase '%s' in /child.ridl conflicts with pathcase '%s' in /root.ridl; a schema has a single pathcase", effective(childPC), effective(rootPC)))
					return
				}
				require.NoError(t, err)
				wantPath := "/v1/Child/GetItem"
				if effective(rootPC) == "camelCase" {
					wantPath = "/v1/child/getItem"
				}
				assert.Equal(t, wantPath, schema.MethodRPCPath(s.Services[0].Methods[0]))
			})
		}
	}

	t.Run("nested import without basepath inherits root pathcase", func(t *testing.T) {
		fsys := fstest.MapFS{
			"root.ridl": {Data: []byte(`webrpc = v1
name = root
version = v1.0.0
basepath = /v1
pathcase = camelCase

import ./mid.ridl
`)},
			"mid.ridl": {Data: []byte(`webrpc = v1
name = mid
version = v1.0.0

import ./leaf.ridl
`)},
			"leaf.ridl": {Data: []byte(`webrpc = v1
name = leaf
version = v1.0.0

service Leaf
  - DoWork()
`)},
		}
		s, err := NewParser(fsys, "/", "root.ridl").Parse()
		require.NoError(t, err)
		assert.Equal(t, "/v1/leaf/doWork", schema.MethodRPCPath(s.Services[0].Methods[0]))
	})

	t.Run("three-file nested import validates routes under root pathcase", func(t *testing.T) {
		// root (camelCase) -> mid (omitted) -> leaf (camelCase).
		// leaf has unrouted Users.GetUser (default /v1/users/getUser under root's
		// camelCase) and a legacy POST /Users/GetUser route, which must not fail
		// while mid is parsed without pathcase.
		fsys := fstest.MapFS{
			"root.ridl": {Data: []byte(`webrpc = v1
name = root
version = v1.0.0
basepath = /v1
pathcase = camelCase

import ./mid.ridl
`)},
			"mid.ridl": {Data: []byte(`webrpc = v1
name = mid
version = v1.0.0

import ./leaf.ridl
`)},
			"leaf.ridl": {Data: []byte(`webrpc = v1
name = leaf
version = v1.0.0
pathcase = camelCase

service Users
  - GetUser()
  - Legacy()
      + POST /Users/GetUser
`)},
		}
		s, err := NewParser(fsys, "/", "root.ridl").Parse()
		require.NoError(t, err)
		assert.Equal(t, "/v1/users/getUser", schema.MethodRPCPath(s.Services[0].Methods[0]))
	})

	t.Run("three-file nested import rejects route overlapping root pathcase default", func(t *testing.T) {
		fsys := fstest.MapFS{
			"root.ridl": {Data: []byte(`webrpc = v1
name = root
version = v1.0.0
basepath = /v1
pathcase = camelCase

import ./mid.ridl
`)},
			"mid.ridl": {Data: []byte(`webrpc = v1
name = mid
version = v1.0.0

import ./leaf.ridl
`)},
			"leaf.ridl": {Data: []byte(`webrpc = v1
name = leaf
version = v1.0.0
pathcase = camelCase

service Users
  - GetUser()
  - Conflict()
      + POST /users/getUser
`)},
		}
		_, err := NewParser(fsys, "/", "root.ridl").Parse()
		assert.ErrorContains(t, err, "overlaps the default webrpc dispatch path")
	})

	t.Run("selectively excluded service still validates route syntax and bindings", func(t *testing.T) {
		fsys := fstest.MapFS{
			"root.ridl": {Data: []byte(`webrpc = v1
name = root
version = v1.0.0
basepath = /v1
pathcase = camelCase

import ./defs.ridl
  - Good
`)},
			"defs.ridl": {Data: []byte(`webrpc = v1
name = defs
version = v1.0.0

service Good
  - Ping()

service Bad
  - Get()
      + GET /items/{missing}
`)},
		}
		_, err := NewParser(fsys, "/", "root.ridl").Parse()
		assert.ErrorContains(t, err, "missing")
	})

	t.Run("cyclic alias in root schema with route fails without hanging", func(t *testing.T) {
		_, err := parseString(`webrpc = v1
name = root
version = v1.0.0
basepath = /v1

type A: B
type B: A

service Bad
  - Get(id: A)
      + GET /items/{id}
`)
		assert.ErrorContains(t, err, "cyclic type alias")
		assert.ErrorContains(t, err, "A -> B -> A")
	})

	t.Run("cyclic alias in selectively excluded import fails without hanging", func(t *testing.T) {
		fsys := fstest.MapFS{
			"root.ridl": {Data: []byte(`webrpc = v1
name = root
version = v1.0.0
basepath = /v1
pathcase = camelCase

import ./defs.ridl
  - Good
`)},
			"defs.ridl": {Data: []byte(`webrpc = v1
name = defs
version = v1.0.0

type A: B
type B: A

service Good
  - Ping()

service Bad
  - Get(id: A)
      + GET /items/{id}
`)},
		}
		_, err := NewParser(fsys, "/", "root.ridl").Parse()
		assert.ErrorContains(t, err, "cyclic type alias")
		assert.ErrorContains(t, err, "A -> B -> A")
	})

	t.Run("reused parser gives identical result on second Parse", func(t *testing.T) {
		fsys := fstest.MapFS{
			"root.ridl": {Data: []byte(`webrpc = v1
name = root
version = v1.0.0
basepath = /v1
pathcase = camelCase

import ./child.ridl
`)},
			"child.ridl": {Data: []byte(`webrpc = v1
name = child
version = v1.0.0
pathcase = camelCase

service Child
  - GetItem()
`)},
		}
		p := NewParser(fsys, "/", "root.ridl")
		s1, err := p.Parse()
		require.NoError(t, err)
		s2, err := p.Parse()
		require.NoError(t, err)
		assert.Equal(t, schema.MethodRPCPath(s1.Services[0].Methods[0]), schema.MethodRPCPath(s2.Services[0].Methods[0]))
	})
}
