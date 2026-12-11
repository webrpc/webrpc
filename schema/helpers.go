package schema

import "strings"

// SchemaUsesBigInts reports whether any declared type or method argument uses bigint.
func SchemaUsesBigInts(s *WebRPCSchema) bool {
	return schemaUsesCoreType(s, T_BigInt)
}

// SchemaUsesAny reports whether a value can contain data without a declared type.
func SchemaUsesAny(s *WebRPCSchema) bool {
	return schemaUsesCoreType(s, T_Any)
}

func schemaUsesCoreType(s *WebRPCSchema, typ CoreType) bool {
	if s == nil {
		return false
	}
	seen := map[*VarType]bool{}
	var uses func(*VarType) bool
	uses = func(v *VarType) bool {
		if v == nil || seen[v] {
			return false
		}
		seen[v] = true
		if v.Type == typ {
			return true
		}
		switch v.Type {
		case T_Alias:
			return v.Alias != nil && v.Alias.Type != nil && uses(v.Alias.Type.Type)
		case T_List:
			return v.List != nil && uses(v.List.Elem)
		case T_Map:
			return v.Map != nil && uses(v.Map.Value)
		case T_Struct:
			if v.Struct != nil && v.Struct.Type != nil {
				for _, f := range v.Struct.Type.Fields {
					if uses(f.Type) {
						return true
					}
				}
			}
		}
		return strings.EqualFold(v.Expr, typ.String())
	}
	for _, t := range s.Types {
		if uses(t.Type) {
			return true
		}
		for _, f := range t.Fields {
			if uses(f.Type) {
				return true
			}
		}
	}
	for _, svc := range s.Services {
		for _, m := range svc.Methods {
			for _, args := range [][]*MethodArgument{m.Inputs, m.Outputs} {
				for _, arg := range args {
					if arg != nil && uses(arg.Type) {
						return true
					}
				}
			}
		}
	}
	return false
}

// SchemaBigIntFieldsByType inspects the schema and returns a map of struct type names to a list of fields
// that are of type bigint (case insensitive), including nested structs and lists of bigints.
//
// This function is used as a template helper for adding bigint support in various codegen targets.
//
// NOTE: we also add support for "compat" mode / flag, used for old typescript generation that uses
// the names Args and Return for suffixes instead of Request and Resposne suffixes for implicit method types.
func SchemaBigIntFieldsByType(s *WebRPCSchema, optCompatMode ...bool) map[string][]any {
	out := make(map[string][]any)
	isBigInt := func(v *VarType) bool {
		if v != nil && v.Type == T_Alias {
			v, _ = resolveRouteScalar(v)
		}
		return v != nil && strings.EqualFold(v.Expr, "bigint")
	}
	// cache for recursive detection to avoid cycles
	visited := make(map[string]bool)
	memo := make(map[string]bool)

	var structHasBigIntRecursive func(t *Type) bool
	structHasBigIntRecursive = func(t *Type) bool {
		if t == nil || t.Kind != TypeKind_Struct {
			return false
		}
		name := t.Name
		if v, ok := memo[name]; ok {
			return v
		}
		if visited[name] { // cycle guard
			return false
		}
		visited[name] = true
		defer func() { visited[name] = false }()

		for _, f := range t.Fields {
			if f.Type == nil {
				continue
			}
			// direct scalar bigint
			if isBigInt(f.Type) {
				memo[name] = true
				return true
			}
			// list of bigint
			if f.Type.Type == T_List && f.Type.List != nil && isBigInt(f.Type.List.Elem) {
				memo[name] = true
				return true
			}
			// nested struct (struct types are parsed as T_Struct)
			if f.Type.Type == T_Struct && f.Type.Struct != nil && structHasBigIntRecursive(f.Type.Struct.Type) {
				memo[name] = true
				return true
			}
			// list of nested struct
			if f.Type.Type == T_List && f.Type.List != nil && f.Type.List.Elem.Type == T_Struct && f.Type.List.Elem.Struct != nil && structHasBigIntRecursive(f.Type.List.Elem.Struct.Type) {
				memo[name] = true
				return true
			}
		}
		memo[name] = false
		return false
	}

	// helper to collect bigint-related fields for a given struct type
	collectStruct := func(t *Type) []any {
		var list []any
		for _, f := range t.Fields {
			if f.Type == nil {
				continue
			}
			// Match the JSON wire / TypeScript property name (meta "json", stripping ",omitempty").
			name := f.Name
			for _, meta := range f.Meta {
				if v, ok := meta["json"].(string); ok {
					if v = strings.SplitN(v, ",", 2)[0]; v != "" && v != "-" {
						name = v
					}
				}
			}
			// scalar bigint
			if isBigInt(f.Type) {
				list = append(list, name)
				continue
			}
			// list of bigint
			if f.Type.Type == T_List && f.Type.List != nil && isBigInt(f.Type.List.Elem) {
				list = append(list, name+"[]")
				continue
			}
			// nested struct containing (directly or transitively) bigint
			if f.Type.Type == T_Struct && f.Type.Struct != nil && structHasBigIntRecursive(f.Type.Struct.Type) {
				list = append(list, [2]string{name, f.Type.Struct.Name})
				continue
			}
			// list of nested struct containing bigint
			if f.Type.Type == T_List && f.Type.List != nil && f.Type.List.Elem.Type == T_Struct && f.Type.List.Elem.Struct != nil && structHasBigIntRecursive(f.Type.List.Elem.Struct.Type) {
				list = append(list, [2]string{name, f.Type.List.Elem.Struct.Name + "[]"})
				continue
			}
		}
		return list
	}

	for _, t := range s.Types {
		if t.Kind != TypeKind_Struct {
			continue
		}
		list := collectStruct(t)
		if len(list) > 0 {
			out[t.Name] = list
		}
	}

	// Synthetic implicit req/resp types for non-succinct method inputs/outputs.
	// For a method Foo with Succinct=false (or unspecified), we have implicit FooResponse
	// comprised of its output arguments. If any output argument (directly or nested)
	// contains bigint, include FooResponse in the result. For nested structs, we emit
	// [fieldName, StructName] similar to real struct handling.
	// Likewise, implicit FooRequest (or FooArgs in compat mode) is synthesized from inputs.
	for _, svc := range s.Services {
		for _, m := range svc.Methods {
			if m == nil || m.Succinct { // skip succinct methods, they don't get FooResponse types
				continue
			}

			// Build synthetic request type from inputs
			requestName := m.Name
			if len(optCompatMode) > 0 && optCompatMode[0] {
				requestName += "Args"
			} else {
				requestName += "Request"
			}
			var reqList []any
			for _, arg := range m.Inputs {
				if arg == nil || arg.Type == nil {
					continue
				}
				vt := arg.Type
				if isBigInt(vt) { // scalar bigint
					reqList = append(reqList, string(arg.Name))
					continue
				}
				if vt.Type == T_List && vt.List != nil && isBigInt(vt.List.Elem) { // list of bigint
					reqList = append(reqList, string(arg.Name)+"[]")
					continue
				}
				if vt.Type == T_Struct && vt.Struct != nil && structHasBigIntRecursive(vt.Struct.Type) { // nested struct
					reqList = append(reqList, [2]string{string(arg.Name), vt.Struct.Name})
					continue
				}
				if vt.Type == T_List && vt.List != nil && vt.List.Elem.Type == T_Struct && vt.List.Elem.Struct != nil && structHasBigIntRecursive(vt.List.Elem.Struct.Type) { // list of nested struct
					reqList = append(reqList, [2]string{string(arg.Name), vt.List.Elem.Struct.Name + "[]"})
					continue
				}
			}
			if len(reqList) > 0 {
				out[requestName] = reqList
			}

			responseName := m.Name
			if len(optCompatMode) > 0 && optCompatMode[0] {
				responseName += "Return"
			} else {
				responseName += "Response"
			}
			var respList []any
			for _, arg := range m.Outputs {
				if arg == nil || arg.Type == nil {
					continue
				}
				vt := arg.Type
				// direct scalar bigint
				if isBigInt(vt) {
					respList = append(respList, string(arg.Name))
					continue
				}
				// list of bigint
				if vt.Type == T_List && vt.List != nil && isBigInt(vt.List.Elem) {
					respList = append(respList, string(arg.Name)+"[]")
					continue
				}
				// nested struct
				if vt.Type == T_Struct && vt.Struct != nil && structHasBigIntRecursive(vt.Struct.Type) {
					respList = append(respList, [2]string{string(arg.Name), vt.Struct.Name})
					continue
				}
				// list of nested struct
				if vt.Type == T_List && vt.List != nil && vt.List.Elem.Type == T_Struct && vt.List.Elem.Struct != nil && structHasBigIntRecursive(vt.List.Elem.Struct.Type) {
					respList = append(respList, [2]string{string(arg.Name), vt.List.Elem.Struct.Name + "[]"})
					continue
				}
			}
			if len(respList) > 0 {
				out[responseName] = respList
			}
		}
	}
	return out
}
