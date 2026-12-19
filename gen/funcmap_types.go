package gen

import (
	"fmt"
	"strings"

	"github.com/webrpc/webrpc/schema"
)

// Returns true if given type is core type.
func isCoreType(v interface{}) bool {
	_, isCoreType := schema.CoreTypeFromString[toString(v)]
	return isCoreType
}

// Returns true if given type is struct.
func isStructType(v interface{}) bool {
	switch t := v.(type) {
	case schema.Type:
		return t.Kind == "struct"
	case *schema.Type:
		return t.Kind == "struct"
	case schema.VarType:
		return t.Type == schema.T_Struct
	case *schema.VarType:
		if t != nil {
			return t.Type == schema.T_Struct
		}
		return false
	default:
		return false
	}
}

// tsSharedMethodName reports whether a method of another service has the same
// name and named arguments. TypeScript merges their Request and Response
// interfaces, so the method's own types are written out instead.
func tsSharedMethodName(m *schema.Method) bool {
	if m.Service == nil || m.Service.Schema == nil {
		return false
	}
	for _, service := range m.Service.Schema.Services {
		if service == m.Service {
			continue
		}
		for _, other := range service.Methods {
			if other.Name == m.Name && !other.Succinct {
				return true
			}
		}
	}
	return false
}

// tsMethodShapes describes the synthetic interfaces also accepted by JsonDecode.
// Methods sharing an interface name across services contribute fields to it,
// as they do in TypeScript declaration merging.
func tsMethodShapes(services []*schema.Service, compat bool) map[string][]*schema.MethodArgument {
	request, response := "Request", "Response"
	if compat {
		request, response = "Args", "Return"
	}
	shapes := map[string][]*schema.MethodArgument{}
	add := func(name string, args []*schema.MethodArgument) {
		if len(args) != 0 {
			shapes[name] = append(shapes[name], args...)
		}
	}
	for _, service := range services {
		for _, method := range service.Methods {
			if !method.Succinct {
				add(method.Name+request, method.Inputs)
				if !schema.MethodHasFileDownload(method) {
					add(method.Name+response, method.Outputs)
				}
			}
		}
	}
	return shapes
}

// methodHasBareInput reports whether the JSON body is a succinct value other
// than a struct or map. Named arguments, structs and maps use the object-body
// decoder. Validation has already resolved aliases and rejected cycles.
func methodHasBareInput(m *schema.Method) bool {
	if !m.Succinct || len(m.Inputs) != 1 {
		return false
	}
	t := underlyingType(m.Inputs[0].Type)
	return t.Type != schema.T_Struct && t.Type != schema.T_Map
}

func isByteType(t *schema.VarType) bool {
	t = underlyingType(t)
	return t.Type == schema.T_Byte || t.Type == schema.T_Uint8
}

// Alias cycles are rejected during schema validation.
func underlyingType(t *schema.VarType) *schema.VarType {
	for t.Type == schema.T_Alias {
		t = t.Alias.Type.Type
	}
	return t
}

// Returns true if given type is enum.
func isEnumType(v interface{}) bool {
	switch t := v.(type) {
	case schema.Type:
		return t.Kind == "enum"
	case *schema.Type:
		return t.Kind == "enum"
	case schema.VarType:
		if t.Enum == nil {
			return t.Type == schema.T_Enum
		}
		return t.Enum.Type.Kind == "enum"
	case *schema.VarType:
		if t.Enum == nil {
			return t.Type == schema.T_Enum
		}
		return t.Enum.Type.Kind == "enum"
	default:
		return false
	}
}

// enumWireValue returns the string an enum field marshals as: its
// + json meta override if present, else the field's own name (the
// pre-existing behavior every language generator used before + json
// existed). schema/type.go rejects + json on a string enum (its Value is
// already the wire string there), so this only ever changes behavior for
// int-backed enums.
func enumWireValue(field *schema.TypeField) string {
	for _, meta := range field.Meta {
		if jsonValue, ok := meta["json"]; ok {
			if s, ok := jsonValue.(string); ok {
				return s
			}
		}
	}
	return field.Name
}

// Returns true if given type is alias.
func isAliasType(v interface{}) bool {
	switch t := v.(type) {
	case schema.Type:
		return t.Kind == "alias"
	case *schema.Type:
		return t.Kind == "alias"
	case schema.VarType:
		return t.Type == schema.T_Alias
	case *schema.VarType:
		if t != nil {
			return t.Type == schema.T_Alias
		}
		return false
	default:
		return false
	}
}

// Returns true if given type is list (ie. `[]T`).
func isListType(v interface{}) bool {
	return strings.HasPrefix(toString(v), "[]")
}

// Return true if given type is map (ie. map<T1,T2>).
func isMapType(v interface{}) bool {
	key, value, found := strings.Cut(toString(v), ",")
	return found && strings.HasPrefix(key, "map<") && strings.HasSuffix(value, ">")
}

// Returns given map's key type (ie. `T1` from `map<T1,T2>`)
func mapKeyType(v interface{}) string {
	switch t := v.(type) {
	case schema.VarType:
		return toString(t.Map.Key)
	case *schema.VarType:
		return toString(t.Map.Key)
	default:
		str := toString(v)
		key, value, found := strings.Cut(str, ",")
		if !found || !strings.HasPrefix(key, "map<") || !strings.HasSuffix(value, ">") {
			panic(fmt.Errorf("mapKeyValue: expected map<Type1,Type2>, got %v", str))
		}
		return strings.TrimPrefix(key, "map<")
	}
}

// Returns given map's value type (ie. `T2` from `map<T1,T2>`)
func mapValueType(v interface{}) string {
	str := toString(v)
	key, value, found := strings.Cut(str, ",")
	if !found || !strings.HasPrefix(key, "map<") || !strings.HasSuffix(value, ">") {
		panic(fmt.Errorf("mapKeyValue: expected map<Type1,Type2>, got %v", str))
	}
	return strings.TrimSuffix(value, ">")
}

// Returns list's element type (ie. `T` from `[]T`)
func listElemType(v interface{}) any {
	switch t := v.(type) {
	case schema.VarType:
		return t.List.Elem
	case *schema.VarType:
		return t.List.Elem
	default:
		str := toString(v)
		if !strings.HasPrefix(str, "[]") {
			panic(fmt.Errorf("listElemType: expected []Type, got %v", str))
		}
		return strings.TrimPrefix(str, "[]")
	}
}

// aliasEncodingTarget is the type whose JSON and text encoding a Go alias must keep.
type aliasEncodingTarget struct {
	Kind string // "bigint", "timestamp" or "enum"
	Name string // enum name, empty for the other kinds
}

// goName is the Go type that implements the target's JSON and text encoding.
func (t *aliasEncodingTarget) goName() string {
	switch t.Kind {
	case "bigint":
		return "BigInt"
	case "timestamp":
		return "time.Time"
	}
	return t.Name
}

// goAliasEncodingTarget resolves an alias, through aliases of aliases, to a
// bigint, timestamp or enum. It returns nil for any other target, and when an
// alias on the way overrides its Go type, since the Go type then has no
// schema-defined encoding to delegate to. The one override it looks through is
// a go.alias on an alias in the chain that names the target's own Go type
// (for example `+ go.alias = BigInt`): that is the same type, so its methods
// are there to delegate to.
func goAliasEncodingTarget(t *schema.Type) *aliasEncodingTarget {
	if t == nil || t.Kind != schema.TypeKind_Alias {
		return nil
	}
	if _, _, ok := goTypeOverride(t); ok {
		return nil
	}
	return walkAliasTarget(t, map[*schema.Type]bool{})
}

// goTypeOverride reports the go.type or go.alias of t. go.alias wins, as it
// does in the alias template.
func goTypeOverride(t *schema.Type) (goType string, isAlias, ok bool) {
	var imported bool
	for _, meta := range t.Meta {
		if v, has := meta["go.type"]; has {
			goType, ok = fmt.Sprint(v), true
		}
		if v, has := meta["go.alias"]; has {
			goType, isAlias, ok = fmt.Sprint(v), true, true
		}
		if _, has := meta["go.type.import"]; has {
			imported = true
		}
	}
	if imported {
		// The template prefixes the import's package, so it is not the target's own type.
		goType = ""
	}
	return goType, isAlias, ok
}

// walkAliasTarget follows t's value type. t's own overrides are already handled.
func walkAliasTarget(t *schema.Type, seen map[*schema.Type]bool) *aliasEncodingTarget {
	if seen[t] || t.Type == nil {
		return nil
	}
	seen[t] = true
	vt := t.Type
	switch vt.Type {
	case schema.T_BigInt:
		return &aliasEncodingTarget{Kind: "bigint"}
	case schema.T_Timestamp:
		return &aliasEncodingTarget{Kind: "timestamp"}
	case schema.T_Enum:
		if vt.Enum == nil {
			return nil
		}
		return &aliasEncodingTarget{Kind: "enum", Name: vt.Enum.Name}
	case schema.T_Alias:
		if vt.Alias == nil || vt.Alias.Type == nil {
			return nil
		}
		next := vt.Alias.Type
		target := walkAliasTarget(next, seen)
		goType, isAlias, ok := goTypeOverride(next)
		switch {
		case !ok:
			return target
		case isAlias && target != nil && goType == target.goName():
			return target
		}
	}
	return nil
}
