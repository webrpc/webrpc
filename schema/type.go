package schema

import (
	"fmt"
	"strings"
)

const (
	TypeKind_Struct = "struct"
	TypeKind_Enum   = "enum"
	TypeKind_Alias  = "alias"
)

type Type struct {
	Kind      string       `json:"kind"`
	Name      string       `json:"name"`
	Type      *VarType     `json:"type,omitempty"`
	Fields    []*TypeField `json:"fields,omitempty"`
	TypeExtra `json:",omitempty"`
	Comments  []string `json:"comments,omitempty"`
}

type TypeField struct {
	Comments []string `json:"comments,omitempty"`
	Name     string   `json:"name"`

	Type      *VarType `json:"type,omitempty"`
	TypeExtra `json:",omitempty"`
}

type TypeExtra struct {
	Optional bool   `json:"optional,omitempty"` // used by structs
	Value    string `json:"value,omitempty"`    // used by enums

	// Meta store extra metadata on a field for plugins
	Meta []TypeFieldMeta `json:"meta,omitempty"`
}

type TypeFieldMeta map[string]interface{}

func (t *Type) Parse(schema *WebRPCSchema) error {
	// Type name
	typName := string(t.Name)
	if typName == "" {
		return fmt.Errorf("schema error: type name cannot be empty")
	}
	if !startsWithUpper(typName) {
		return fmt.Errorf("schema error: type name must start with upper case for '%s'", typName)
	}

	// Ensure we don't have dupe types (w/ normalization)
	name := strings.ToLower(typName)
	for _, msg := range schema.Types {
		if msg != t && name == strings.ToLower(string(msg.Name)) {
			return fmt.Errorf("schema error: type '%s' was already declared", typName)
		}
	}

	// Ensure we have a valid kind
	if t.Kind != TypeKind_Enum && t.Kind != TypeKind_Struct && t.Kind != TypeKind_Alias {
		return fmt.Errorf("schema error: type must be one of 'enum', 'struct', or 'alias' for '%s'", typName)
	}

	// For aliases, parse the underlying type if unresolved (e.g. from JSON) and return early
	if t.Kind == TypeKind_Alias {
		if t.Type == nil {
			return fmt.Errorf("schema error: alias '%s' must have an underlying type", typName)
		}
		if t.Type.Type == T_Unknown {
			return t.Type.Parse(schema)
		}
		return nil
	}

	// Verify field names and ensure we don't have any duplicate field names
	// NOTE: Allow structs with no fields.
	fieldList := map[string]string{}
	var jsonFieldList []string
	for _, field := range t.Fields {
		if string(field.Name) == "" {
			return fmt.Errorf("schema error: detected empty field name in type '%s", typName)
		}

		fieldName := string(field.Name)

		// Verify name format
		if !IsValidArgName(fieldName) {
			return fmt.Errorf("schema error: invalid field name of '%s' in type '%s'", fieldName, typName)
		}

		// Ensure no dupes
		fieldNameLower := strings.ToLower(fieldName)
		if _, ok := fieldList[fieldNameLower]; ok {
			return fmt.Errorf("schema error: detected duplicate field name of '%s' in type '%s'", fieldName, typName)
		}
		fieldList[fieldNameLower] = fieldName

		// Verify json meta format, as it overrides field name in JSON
		// and in JavaScript/TypeScript generated code.
		jsonFieldName := fieldName
		jsonOmitted := false
		goTag, hasGoTag := "", false
		for _, meta := range field.TypeExtra.Meta {
			if jsonMeta, ok := meta["json"]; ok {
				jsonMetaString, ok := jsonMeta.(string)
				if !ok {
					return fmt.Errorf("schema error: invalid json type '%T' in field '%s' in type '%s': must be string", jsonMeta, fieldName, typName)
				}

				if jsonMetaString == "-" {
					// `json = -` omits the field from JSON in generated clients/servers.
					jsonFieldName = ""
					jsonOmitted = true
				} else {
					if !IsValidArgName(jsonMetaString) {
						return fmt.Errorf("schema error: invalid json name '%s' in field '%s' in type '%s'", jsonMetaString, fieldName, typName)
					}

					jsonFieldName = jsonMetaString
					jsonOmitted = false
				}
			}
			if t.Kind == TypeKind_Struct {
				if goTagMeta, ok := meta["go.tag.json"]; ok {
					goTagString, ok := goTagMeta.(string)
					if !ok {
						return fmt.Errorf("schema error: invalid go.tag.json type '%T' in field '%s' in type '%s': must be string", goTagMeta, fieldName, typName)
					}
					goTag, hasGoTag = goTagString, true
				}
			}
		}

		// go.tag.json carries Go tag options. It can't rename the field: Go
		// would then use a JSON key that no other target knows.
		if hasGoTag {
			if problem, fix := goTagJSONProblem(goTag, jsonFieldName, jsonOmitted, fieldGoName(field)); problem != "" {
				return fmt.Errorf("schema error: %s in field '%s' in type '%s': %s", problem, fieldName, typName, fix)
			}
		}

		// Ensure no dupes on JSON wire names, using strings.EqualFold to match
		// Go's encoding/json semantics. Go's JSON key is the wire name too.
		if !jsonOmitted {
			for _, seen := range jsonFieldList {
				if strings.EqualFold(seen, jsonFieldName) {
					return fmt.Errorf("schema error: detected duplicate json name '%s' in field '%s' in type '%s'", jsonFieldName, fieldName, typName)
				}
			}
			jsonFieldList = append(jsonFieldList, jsonFieldName)
		}
	}

	// For enums only, ensure all field types are the same
	if t.Kind == TypeKind_Enum {
		// ensure enum type is one of the allowed types.. aka integer
		fieldType := t.Type
		validCoreTypes := append(VarIntegerCoreTypes, T_String)
		if !isValidVarType(fieldType.String(), validCoreTypes) {
			return fmt.Errorf("schema error: enum '%s' field '%s' is invalid. must be an integer type", t.Name, fieldType.String())
		}
		isStringEnum := fieldType.String() == T_String.String()

		// ensure enum fields have value key set
		jsonValueList := map[string]string{}
		for _, field := range t.Fields {
			if field.Value == "" {
				return fmt.Errorf("schema error: enum '%s' with field '%s' is missing value", t.Name, field.Name)
			}
			if field.Type != nil {
				return fmt.Errorf("schema error: enum '%s' with field '%s', must omit 'type'", t.Name, field.Name)
			}

			// Verify json meta format, as it overrides the field's own name
			// as the wire string in generated String()/MarshalText()/
			// UnmarshalText() helpers (int-backed enums only — a string enum
			// already carries its wire value in Value, so + json on one is
			// redundant and rejected). Unlike a struct field's json meta,
			// this is not a Go identifier, so it is not run through
			// IsValidArgName — it may contain dots, etc.
			for _, meta := range field.Meta {
				jsonMeta, ok := meta["json"]
				if !ok {
					continue
				}

				if isStringEnum {
					return fmt.Errorf("schema error: enum '%s' field '%s' has a 'json' meta, but is a string enum — its value is already the wire string, remove the redundant + json", t.Name, field.Name)
				}

				jsonMetaString, ok := jsonMeta.(string)
				if !ok {
					return fmt.Errorf("schema error: invalid json type '%T' in enum '%s' field '%s': must be string", jsonMeta, t.Name, field.Name)
				}
				if jsonMetaString == "" {
					return fmt.Errorf("schema error: empty json value in enum '%s' field '%s'", t.Name, field.Name)
				}

				if existing, ok := jsonValueList[jsonMetaString]; ok {
					return fmt.Errorf("schema error: detected duplicate json value '%s' in enum '%s' fields '%s' and '%s'", jsonMetaString, t.Name, existing, field.Name)
				}
				jsonValueList[jsonMetaString] = field.Name
			}
		}
	}

	// For structs only
	if t.Kind == TypeKind_Struct {
		for _, field := range t.Fields {
			// Parse+validate type fields
			err := field.Type.Parse(schema)
			if err != nil {
				return err
			}

			// Ensure value isn't set
			if field.Value != "" {
				return fmt.Errorf("schema error: struct '%s' with field '%s' cannot contain value field - please remove it", t.Name, field.Name)
			}
		}

	}

	return nil
}

// goTagJSONProblem checks a go.tag.json value against the wire name of its
// field or argument, the `json` meta or else the name; omitted says that
// `json = -` leaves it out of JSON. The Go generator copies the value into the
// struct tag as it is. go.tag.json is for tag options such as ",omitempty", so
// its key, the part before the first comma, must be the wire name; the value
// "-" alone hides the field from Go's JSON. An empty key is no shorthand: Go
// names the key after the Go field then: goName, or "" for a method argument.
// It returns what is wrong and how to fix it, or two empty strings.
func goTagJSONProblem(tag, wireName string, omitted bool, goName string) (problem, fix string) {
	key, options, hasOptions := strings.Cut(tag, ",")
	if hasOptions {
		options = "," + options
	}
	switch {
	case tag == "-":
		return "", ""
	case key == "-":
		return fmt.Sprintf("go.tag.json '%s' is the literal JSON key '-' in Go", tag), "use '+ go.tag.json = -', without a comma, to leave the field out of Go's JSON"
	case key == "" && omitted:
		return fmt.Sprintf("go.tag.json '%s' has no key", tag), "'+ json = -' leaves the field out of JSON; use '+ go.tag.json = -' to leave it out of Go's JSON too"
	case key == "":
		problem = fmt.Sprintf("go.tag.json '%s' has no key", tag)
		fix = fmt.Sprintf("write the key, '+ go.tag.json = %s%s'", wireName, options)
		if goName == "" {
			return problem, fix
		}
		if goName != wireName && IsValidArgName(goName) {
			fix += fmt.Sprintf(". Without a key Go names it '%s'; to keep that name in every target, use '+ json = %s' with '+ go.tag.json = %s%s'", goName, goName, goName, options)
		}
		return problem, fix + ". To leave the field out of Go's JSON, use '+ go.tag.json = -'"
	case omitted:
		problem = fmt.Sprintf("go.tag.json key '%s' names a field that '+ json = -' leaves out of JSON", key)
	case key != wireName:
		problem = fmt.Sprintf("go.tag.json key '%s' differs from the wire name '%s'", key, wireName)
	default:
		return "", ""
	}
	switch {
	case IsValidArgName(key):
		return problem, fmt.Sprintf("go.tag.json can't rename a field; use '+ json = %s' to rename it for every target", key)
	case omitted:
		return problem, "use '+ go.tag.json = -' to leave it out of Go's JSON too"
	default:
		return problem, fmt.Sprintf("go.tag.json can't rename a field; make its key '%s'", wireName)
	}
}

func (t *Type) RequiredFields() []*TypeField {
	requiredFields := make([]*TypeField, 0)
	for _, field := range t.Fields {
		if !field.Optional {
			requiredFields = append(requiredFields, field)
		}
	}

	return requiredFields
}

func startsWithUpper(s string) bool {
	return len(s) > 0 && s[0] >= 'A' && s[0] <= 'Z'
}

func (s *WebRPCSchema) validateAliasCycles() error {
	for _, t := range s.Types {
		if t.Kind != TypeKind_Alias {
			continue
		}
		visited := map[*Type]bool{t: true}
		chain := []string{t.Name}
		cur := t.Type
		for cur != nil && cur.Type == T_Alias {
			if cur.Alias == nil || cur.Alias.Type == nil {
				break
			}
			next := cur.Alias.Type
			chain = append(chain, next.Name)
			if visited[next] {
				return fmt.Errorf("schema error: cyclic type alias: %s", strings.Join(chain, " -> "))
			}
			visited[next] = true
			cur = next.Type
		}
	}
	return nil
}
