package ridl

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/webrpc/webrpc/schema"
	"github.com/webrpc/webrpc/schema/ridl/internal/graph"
)

var (
	schemaTypeKindEnum   = "enum"
	schemaTypeKindStruct = "struct"
	schemaTypeKindAlias  = "alias"
)

type Parser struct {
	parent  *Parser
	imports *graph.Graph[string]
	cache   map[string]*schema.WebRPCSchema // cache for already parsed schemas

	path     string
	root     string
	fsys     fs.FS
	warnings []string

	// headers holds the basepath and pathcase declared by each imported file,
	// which must match the root's.
	headers          []importedHeader
	pathCaseDeclared bool
}

type importedHeader struct {
	file             string
	basePath         string
	pathCase         string
	pathCaseDeclared bool
}

func displayPathCase(pc string) string {
	if pc == "" {
		return "literal"
	}
	return pc
}

func NewParser(fsys fs.FS, root, path string) *Parser {
	return &Parser{
		fsys:    fsys,
		path:    path,
		root:    root,
		imports: graph.New(path),
		cache:   make(map[string]*schema.WebRPCSchema),
	}
}

func (p *Parser) Parse() (*schema.WebRPCSchema, error) {
	// A root parser starts each Parse afresh, so a reused parser sees the
	// files as they are now: no imports, warnings or basepaths are kept from
	// a previous call.
	if p.parent == nil {
		p.imports = graph.New(p.path)
		p.cache = make(map[string]*schema.WebRPCSchema)
		p.warnings = nil
		p.headers = nil
		p.pathCaseDeclared = false
	}

	s, err := p.parse()
	if err != nil {
		return nil, err
	}

	// Only the root parser prints: imported files' warnings are propagated up
	// to it, so every warning reaches stderr exactly once.
	if p.parent == nil {
		for _, w := range p.warnings {
			fmt.Fprintln(os.Stderr, w)
		}
	}

	// Run schema validation. Imported files defer route/path validation so it
	// runs once on the root schema with its effective basepath and pathcase.
	if p.parent == nil {
		err = s.Validate()
	} else {
		err = s.ValidateImport()
	}
	if err != nil {
		return nil, err
	}

	// Only the root's basepath and pathcase count. When the root declares a
	// basepath, an imported file may omit it or declare the same one. An
	// imported file that declares pathcase (literal included) must match the
	// root's effective pathcase.
	if p.parent == nil {
		if err := s.ValidateBasePath(); err != nil {
			return nil, err
		}
		for _, imported := range p.headers {
			if s.BasePath != "" && imported.basePath != "" && imported.basePath != s.BasePath {
				return nil, fmt.Errorf("schema error: basepath '%s' in %s conflicts with basepath '%s' in %s; a schema has a single basepath", imported.basePath, imported.file, s.BasePath, filepath.Join(p.root, p.path))
			}
			if imported.pathCaseDeclared && imported.pathCase != s.PathCase {
				return nil, fmt.Errorf("schema error: pathcase '%s' in %s conflicts with pathcase '%s' in %s; a schema has a single pathcase", displayPathCase(imported.pathCase), imported.file, displayPathCase(s.PathCase), filepath.Join(p.root, p.path))
			}
		}
	}

	return s, nil
}

// Warnings returns the deprecation and other warnings collected while parsing
// this file and its imports. Populated after a successful Parse.
func (p *Parser) Warnings() []string {
	return p.warnings
}

func (p *Parser) importParser(filename string) (*Parser, error) {
	p.imports.AddNode(filename)
	p.imports.AddEdge(p.path, filename)

	if p.imports.IsCircular() {
		return nil, fmt.Errorf("circular import %q in file %q", path.Base(filename), p.path)
	}

	m := NewParser(p.fsys, p.root, filename)
	m.imports = p.imports
	m.cache = p.cache
	m.parent = p
	return m, nil
}

func newImportError(parser *Parser, cause error) error {
	if errors.As(cause, &importError{}) {
		return cause
	}
	var stack []string
	for p := parser; p != nil; p = p.parent {
		stack = append(stack, filepath.Join(p.root, p.path))
	}
	return importError{
		stack: stack,
		err:   cause,
	}
}

type importError struct {
	stack []string
	err   error
}

func (e importError) Error() string {
	if len(e.stack) == 0 {
		return e.err.Error()
	}

	s := strings.Builder{}
	s.WriteString(e.err.Error())
	s.WriteString("\nstack trace:\n")
	for i, file := range e.stack {
		fmt.Fprintf(&s, "  - %s", file)
		if i < len(e.stack)-1 {
			s.WriteString("\n")
		}
	}
	return s.String()
}

func (p *Parser) parse() (*schema.WebRPCSchema, error) {
	if !fs.ValidPath(p.path) {
		return nil, fmt.Errorf("invalid fs.FS path %q, see https://pkg.go.dev/io/fs#ValidPath", p.path)
	}

	src, err := fs.ReadFile(p.fsys, p.path)
	if err != nil {
		return nil, fmt.Errorf("failed to read file: %w", err)
	}

	q, err := newParser(p.path, src)
	if err != nil {
		return nil, err
	}

	if err = q.run(); err != nil {
		return nil, err
	}
	p.warnings = append(p.warnings, q.warnings...)

	s := &schema.WebRPCSchema{
		Types:    []*schema.Type{},
		Errors:   []*schema.Error{},
		Services: []*schema.Service{},
	}

	// main definitions
	for _, line := range q.root.Definitions() {
		key, value := line.Left().String(), line.Right().String()

		switch key {
		case wordWebRPC:
			if s.WebrpcVersion != "" {
				return nil, fmt.Errorf(`webrpc was previously declared`)
			}
			s.WebrpcVersion = value
		case wordName:
			if s.SchemaName != "" {
				return nil, fmt.Errorf(`name was previously declared`)
			}
			s.SchemaName = value
		case wordBasepath:
			if s.BasePath != "" {
				return nil, fmt.Errorf(`basepath was previously declared`)
			}
			s.BasePath = value
		case wordPathcase:
			if p.pathCaseDeclared {
				return nil, fmt.Errorf(`pathcase was previously declared`)
			}
			p.pathCaseDeclared = true
			s.PathCase = value
		case wordVersion:
			if s.SchemaVersion != "" {
				return nil, fmt.Errorf(`version was previously declared`)
			}
			s.SchemaVersion = value
		default:
			return nil, fmt.Errorf("unknown definition %q", key)
		}
	}

	// imports
	var errorFieldsFrom string
	for _, line := range q.root.Imports() {
		importPath := path.Join(path.Dir(p.path), line.Path().String())

		if _, ok := p.cache[importPath]; !ok {
			parser, err := p.importParser(importPath)
			if err != nil {
				return nil, err
			}
			if p.cache[importPath], err = parser.Parse(); err != nil {
				return nil, newImportError(parser, err)
			}
			// The child's warnings carry their own file:line prefix.
			p.warnings = append(p.warnings, parser.warnings...)
			imported := p.cache[importPath]
			if imported.BasePath != "" || parser.pathCaseDeclared {
				p.headers = append(p.headers, importedHeader{
					file:             filepath.Join(p.root, importPath),
					basePath:         imported.BasePath,
					pathCase:         imported.PathCase,
					pathCaseDeclared: parser.pathCaseDeclared,
				})
			}
			p.headers = append(p.headers, parser.headers...)
		}

		members := []string{}
		for _, member := range line.Members() {
			members = append(members, member.String())
		}

		if imported := p.cache[importPath]; imported != nil {
			// The global error fields apply to the whole schema, so a
			// selective import still brings them.
			if len(imported.ErrorFields) > 0 {
				if s.ErrorFields != nil && &s.ErrorFields[0] != &imported.ErrorFields[0] {
					return nil, fmt.Errorf("error block in %s conflicts with the bare error block in %s: a schema has one bare error block", importPath, errorFieldsFrom)
				}
				s.ErrorFields = imported.ErrorFields
				errorFieldsFrom = importPath
			}
			for i := range imported.Types {
				if !slices.Contains(s.Types, imported.Types[i]) && isImportAllowed(imported.Types[i].Name, members) {
					s.Types = append(s.Types, imported.Types[i])
				}
			}
			for i := range imported.Errors {
				if !slices.Contains(s.Errors, imported.Errors[i]) && isImportAllowed(imported.Errors[i].Name, members) {
					s.Errors = append(s.Errors, imported.Errors[i])
				}
			}
			for i := range imported.Services {
				if isImportAllowed(imported.Services[i].Name, members) {
					s.Services = append(s.Services, imported.Services[i])
				}
			}
		}
	}

	// pushing type aliases (1st pass)
	for _, line := range q.root.TypeAliases() {
		s.Types = append(s.Types, &schema.Type{
			Kind:     schemaTypeKindAlias,
			Name:     line.Name().String(),
			Comments: parseComment(line.Comments()),
		})
	}

	// pushing enums (1st pass)
	for _, line := range q.root.Enums() {
		s.Types = append(s.Types, &schema.Type{
			Kind:   schemaTypeKindEnum,
			Name:   line.Name().String(),
			Fields: []*schema.TypeField{},
		})
	}

	// pushing types (1st pass)
	for _, line := range q.root.Structs() {
		s.Types = append(s.Types, &schema.Type{
			Kind:     schemaTypeKindStruct,
			Name:     line.Name().String(),
			Comments: parseComment(line.Comment()),
		})
	}

	// pushing services (1st pass)
	for _, service := range q.root.Services() {
		srv := &schema.Service{
			Name:     service.Name().String(),
			Comments: parseComment(service.Comment()),
		}

		s.Services = append(s.Services, srv)
	}

	// type alias resolution
	for _, line := range q.root.TypeAliases() {
		name := line.Name().String()
		aliasDef := s.GetTypeByName(name)

		if aliasDef == nil {
			return nil, fmt.Errorf("unexpected error, could not find definition for: %v", name)
		}

		var aliasType schema.VarType
		err := schema.ParseVarTypeExpr(s, line.TypeName().String(), &aliasType)
		if err != nil {
			return nil, fmt.Errorf("type alias %q: %w", name, err)
		}
		aliasDef.Type = &aliasType

		for _, meta := range line.Meta() {
			key, val := meta.Left().String(), meta.Right().String()
			aliasDef.Meta = append(aliasDef.Meta, schema.TypeFieldMeta{
				key: val,
			})
		}
	}

	// enum fields
	for _, line := range q.root.Enums() {
		name := line.Name().String()
		enumDef := s.GetTypeByName(name)

		if enumDef == nil {
			return nil, fmt.Errorf("unexpected error, could not find definition for: %v", name)
		}

		var enumType schema.VarType
		err := schema.ParseVarTypeExpr(s, line.TypeName().String(), &enumType)
		if err != nil {
			return nil, fmt.Errorf("enum %q: %w", name, err)
		}
		enumDef.Type = &enumType

		for i, def := range line.Values() {
			key, val := def.Left().String(), def.Right().String()
			if val == "" {
				if enumType.String() == "string" {
					// For string enums without an explicit value, use the
					// field name as the value.
					val = key
				} else {
					val = strconv.Itoa(i)
				}
			}

			elems := &schema.TypeField{
				Name: key,
				TypeExtra: schema.TypeExtra{
					Value: val,
				},
				Comments: parseComment(def.Comment()),
			}
			for _, meta := range def.Meta() {
				key, val := meta.Left().String(), meta.Right().String()
				elems.Meta = append(elems.Meta, schema.TypeFieldMeta{
					key: val,
				})
			}

			enumDef.Fields = append(enumDef.Fields, elems)
		}
	}

	// global error fields
	for i, block := range q.root.ErrorFields() {
		if i > 0 {
			return nil, fmt.Errorf("%d:%d: a schema has one bare error block, this is a second one", block.tok.line, block.tok.col)
		}
		if s.ErrorFields != nil {
			return nil, fmt.Errorf("%d:%d: error block conflicts with the bare error block in %s: a schema has one bare error block", block.tok.line, block.tok.col, errorFieldsFrom)
		}
		if err := checkErrorFieldNames(block.Fields(), nil, "error block"); err != nil {
			return nil, err
		}
		fields, err := appendFields(nil, s, block.Fields(), "error block")
		if err != nil {
			return nil, err
		}
		s.ErrorFields = fields
	}

	// error types
	for _, line := range q.root.Errors() {
		var errorType schema.Error
		code, err := strconv.Atoi(line.code.String())
		if err != nil {
			return nil, fmt.Errorf("error '%s': invalid error code '%s': %w", line.name.String(), line.code.String(), err)
		}
		errorType.Code = code
		errorType.Name = line.name.String()
		errorType.Message = line.message.String()
		if line.httpStatus != nil {
			httpStatus, _ := strconv.ParseInt(line.httpStatus.String(), 10, 32)
			errorType.HTTPStatus = int(httpStatus)
		} else {
			errorType.HTTPStatus = 400 // Default HTTP status code
		}
		if len(line.Details()) > 0 {
			owner := fmt.Sprintf("error %q", errorType.Name)
			if err := checkErrorFieldNames(line.Details(), s.ErrorFields, owner); err != nil {
				return nil, err
			}
			details, err := appendFields(nil, s, line.Details(), owner)
			if err != nil {
				return nil, err
			}
			errorType.Details = details
		}

		s.Errors = append(s.Errors, &errorType)
	}

	// struct fields
	for _, line := range q.root.Structs() {
		name := line.Name().String()
		structDef := s.GetTypeByName(string(name))

		if structDef == nil {
			return nil, fmt.Errorf("unexpected error, could not find definition for: %v", name)
		}

		structDef.Fields, err = appendFields(structDef.Fields, s, line.Fields(), fmt.Sprintf("struct %q", name))
		if err != nil {
			return nil, err
		}
	}

	// Services
	for _, service := range q.root.Services() {
		methods := []*schema.Method{}

		for _, method := range service.Methods() {
			inputs, succinctInput, err := buildArgumentsList(s, method.Inputs())
			if err != nil {
				return nil, err
			}

			outputs, succinctOutput, err := buildArgumentsList(s, method.Outputs())
			if err != nil {
				return nil, err
			}

			if succinctInput || succinctOutput {
				if !succinctInput || !succinctOutput {
					return nil, fmt.Errorf("method definition must be in succinct form for both inputs and outputs of method '%s'", method.Name().String())
				}
			}

			// Convert error tokens to strings
			methodErrors := make([]string, len(method.Errors()))
			for i, errorToken := range method.Errors() {
				methodErrors[i] = errorToken.String()
			}

			// push m
			m := &schema.Method{
				Name:         method.Name().String(),
				StreamInput:  method.StreamInput(),
				StreamOutput: method.StreamOutput(),
				Inputs:       inputs,
				Outputs:      outputs,
				Errors:       methodErrors,
				Comments:     parseComment(method.Comment()),
				Annotations:  buildAnnotations(method),
				Succinct:     succinctInput && succinctOutput,
			}
			// Method-level `+ success` applies to every route of the method.
			if codes := method.SuccessCodes(); codes != nil {
				if len(method.Routes()) == 0 {
					return nil, fmt.Errorf("%d:%d: '+ success' requires at least one route on method '%s'", codes[0].tok.line, codes[0].tok.col, method.Name().String())
				}
				for _, route := range method.Routes() {
					route.success = codes
				}
			}
			for _, route := range method.Routes() {
				r := &schema.MethodRoute{
					Verb: route.Verb().String(),
					Path: route.Path().String(),
				}
				for _, tok := range route.Success() {
					code, _ := strconv.Atoi(tok.String())
					r.Success = append(r.Success, code)
				}
				m.Routes = append(m.Routes, r)
			}

			methods = append(methods, m)
		}

		serviceDef := s.GetServiceByName(service.Name().String())
		serviceDef.Methods = methods
	}

	return s, nil
}

func (p *Parser) trace(err error, tok *TokenNode) error {
	return fmt.Errorf(
		"%v\nnear string %q\n\tfrom %v:%d:%d",
		err,
		tok.tok.val,
		p.path,
		tok.tok.line,
		tok.tok.col,
	)
}

func isImportAllowed(name string, whitelist []string) bool {
	if len(whitelist) < 1 {
		return true
	}
	for i := range whitelist {
		if name == whitelist[i] {
			return true
		}
	}
	return false
}

func buildArgumentsList(s *schema.WebRPCSchema, args []*ArgumentNode) ([]*schema.MethodArgument, bool, error) {
	output := []*schema.MethodArgument{}

	// succinct form
	if len(args) == 1 && args[0].inlineStruct != nil {
		node := args[0].inlineStruct
		structName := node.tok.val

		// The file core type is allowed in succinct form as a method's single
		// download output, e.g. DownloadAvatar(DownloadAvatarRequest) => (file)
		if ct, ok := schema.CoreTypeFromString[structName]; ok && ct == schema.T_File {
			var varType schema.VarType
			err := schema.ParseVarTypeExpr(s, structName, &varType)
			if err != nil {
				return nil, true, fmt.Errorf("parsing argument %v: %w", structName, err)
			}

			output = append(output, &schema.MethodArgument{
				Name:     structName,
				Type:     &varType,
				Optional: false,
			})

			return output, true, nil
		}

		typ := s.GetTypeByName(structName)
		if typ == nil {
			return nil, true, fmt.Errorf("unknown type for succinct definition of '%s'", structName)
		}
		if typ.Kind != "struct" {
			return nil, true, fmt.Errorf("expecting struct type for succinct definition of '%s'", structName)
		}

		var varType schema.VarType
		err := schema.ParseVarTypeExpr(s, typ.Name, &varType)
		if err != nil {
			return nil, true, fmt.Errorf("parsing argument %v: %w", typ.Name, err)
		}

		output = append(output, &schema.MethodArgument{
			Name:     toLowerFirstChar(typ.Name),
			Type:     &varType,
			Optional: false,
		})

		return output, true, nil
	}

	// normal form
	for _, arg := range args {
		var varType schema.VarType
		err := schema.ParseVarTypeExpr(s, arg.TypeName().String(), &varType)
		if err != nil {
			return nil, false, fmt.Errorf("parsing argument %v: %w", arg.TypeName(), err)
		}

		methodArgument := &schema.MethodArgument{
			Name:     arg.Name().String(),
			Type:     &varType,
			Optional: arg.Optional(),
		}
		output = append(output, methodArgument)
	}

	return output, false, nil
}

func parseComment(comment string) []string {
	if comment == "" {
		return []string{}
	}

	return strings.Split(comment, "\n")
}

func buildAnnotations(method *MethodNode) schema.Annotations {
	annotations := make(map[string]*schema.Annotation)

	for _, a := range method.Annotations() {
		an := &schema.Annotation{
			AnnotationType: a.AnnotationType().String(),
		}
		if a.Value() != nil {
			an.Value = a.Value().String()
		}

		annotations[a.AnnotationType().String()] = an
	}

	return schema.Annotations(annotations)
}

func toLowerFirstChar(s string) string {
	if s == "" {
		return ""
	}

	rs := []rune(s)
	rs[0] = unicode.ToLower(rs[0])
	return string(rs)
}

// appendFields appends the `- name: type` lines as fields; owner names them in errors.
func appendFields(fields []*schema.TypeField, s *schema.WebRPCSchema, defs []*DefinitionNode, owner string) ([]*schema.TypeField, error) {
	for _, def := range defs {
		fieldName, fieldType := def.Left().String(), def.Right().String()

		var varType schema.VarType
		err := schema.ParseVarTypeExpr(s, fieldType, &varType)
		if err != nil {
			return nil, fmt.Errorf("%s: field %q: %w", owner, fieldName, err)
		}

		field := &schema.TypeField{
			Name: fieldName,
			Type: &varType,
			TypeExtra: schema.TypeExtra{
				Optional: def.Optional(),
			},
			Comments: parseComment(def.Comment()),
		}
		for _, meta := range def.Meta() {
			key, val := meta.Left().String(), meta.Right().String()
			field.Meta = append(field.Meta, schema.TypeFieldMeta{
				key: val,
			})
		}
		fields = append(fields, field)
	}
	return fields, nil
}

// checkErrorFieldNames rejects reserved names, and details that reuse a global field's name.
func checkErrorFieldNames(defs []*DefinitionNode, global []*schema.TypeField, owner string) error {
	for _, def := range defs {
		name, tok := def.Left().String(), def.Left().tok
		if schema.IsReservedErrorFieldName(name) {
			return fmt.Errorf("%d:%d: field name '%s' in %s is reserved: error, code, msg, cause and status are taken", tok.line, tok.col, name, owner)
		}
		for _, g := range global {
			if strings.EqualFold(g.Name, name) {
				return fmt.Errorf("%d:%d: field '%s' in %s reuses the name of a global error field", tok.line, tok.col, name, owner)
			}
		}
	}
	return nil
}
