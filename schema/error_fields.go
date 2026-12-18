package schema

import (
	"fmt"
	"go/token"
	"slices"
	"strings"
)

// reservedErrorFieldNames are the keys and members a global field must not use in any target.
var reservedErrorFieldNames = []string{"error", "code", "msg", "cause", "status", "name", "message", "details"}

// reservedErrorWireKeys are the JSON keys a global field must not use; name and message would shadow Error.name and Error.message in TypeScript, and details is the nested object.
var reservedErrorWireKeys = []string{"error", "code", "msg", "cause", "status", "name", "message", "details"}

// reservedGoErrorMembers are the exported Go members of WebrpcError and its generated methods.
var reservedGoErrorMembers = []string{
	"Error", "Is", "Unwrap", "WithCause", "WithCausef", "StackFrames", "As", "WithDetails",
	"MarshalJSON", "UnmarshalJSON", "Name", "Code", "Message", "Cause", "HTTPStatus",
}

// IsReservedErrorFieldName reports whether a global field may not use name.
func IsReservedErrorFieldName(name string) bool {
	return slices.ContainsFunc(reservedErrorFieldNames, func(r string) bool {
		return strings.EqualFold(r, name)
	})
}

// validateErrorFields checks the global fields and each error's details, after types are parsed.
func (s *WebRPCSchema) validateErrorFields() error {
	if err := validateErrorFieldSet(s, "error block", true, s.ErrorFields); err != nil {
		return err
	}

	for _, e := range s.Errors {
		if len(e.Details) == 0 {
			continue
		}
		owner := fmt.Sprintf("error '%s'", e.Name)
		if err := validateErrorFieldSet(s, owner, false, e.Details); err != nil {
			return err
		}

		// The generated Go types for the details and the error would collide with this type.
		for _, t := range s.Types {
			if strings.EqualFold(t.Name, e.Name+"Details") {
				return fmt.Errorf("schema error: type '%s' clashes with the details of error '%s', rename the type", t.Name, e.Name)
			}
			if strings.EqualFold(t.Name, e.Name+"Error") {
				return fmt.Errorf("schema error: type '%s' clashes with the Go type of error '%s', rename the type", t.Name, e.Name)
			}
		}
	}

	return nil
}

// checkErrorFieldGoTagJSON applies the struct rule for go.tag.json to an error field or detail.
func checkErrorFieldGoTagJSON(owner string, f *TypeField) error {
	for _, meta := range f.Meta {
		v, ok := meta["go.tag.json"]
		if !ok {
			continue
		}
		tag, ok := v.(string)
		if !ok {
			return fmt.Errorf("schema error: invalid go.tag.json type '%T' in field '%s' in %s: must be string", v, f.Name, owner)
		}
		// Error fields and details are always sent, so Go's JSON must not drop them.
		if tag == "-" {
			return fmt.Errorf("schema error: go.tag.json '-' in field '%s' in %s: error fields and details must be sent, remove '+ go.tag.json = -'", f.Name, owner)
		}
		if problem, fix := goTagJSONProblem(tag, f.SchemaJSONName(), false, errorFieldGoName(f)); problem != "" {
			return fmt.Errorf("schema error: %s in field '%s' in %s: %s", problem, f.Name, owner, fix)
		}
	}
	return nil
}

// CheckErrorFieldName checks one global field or detail by name; the RIDL parser calls it to add a position.
func CheckErrorFieldName(owner string, global bool, f *TypeField) error {
	if f == nil || f.Name == "" {
		return fmt.Errorf("schema error: empty field name in %s", owner)
	}
	if !IsValidArgName(f.Name) {
		return fmt.Errorf("schema error: invalid field name '%s' in %s", f.Name, owner)
	}

	wire := f.SchemaJSONName()
	if !IsValidArgName(wire) {
		return fmt.Errorf("schema error: invalid json name '%s' of field '%s' in %s", wire, f.Name, owner)
	}

	for _, meta := range f.Meta {
		// A Go name override must be an exported identifier, or the generated field is unusable.
		if v, ok := meta["go.field.name"].(string); ok && !(token.IsIdentifier(v) && token.IsExported(v)) {
			return fmt.Errorf("schema error: go.field.name '%s' of field '%s' in %s is not an exported Go identifier", v, f.Name, owner)
		}
	}

	// Details sit in their own object and type, so only the Go details type limits them.
	if !global {
		if errorFieldGoName(f) == "Error" {
			return fmt.Errorf("schema error: field '%s' in %s collides with the Error method of the generated Go details type", f.Name, owner)
		}
		return nil
	}

	if IsReservedErrorFieldName(f.Name) {
		return fmt.Errorf("schema error: field name '%s' in %s is reserved (reserved: %s)", f.Name, owner, strings.Join(reservedErrorFieldNames, ", "))
	}
	if slices.Contains(reservedGoErrorMembers, errorFieldGoName(f)) {
		return fmt.Errorf("schema error: field '%s' in %s collides with the generated Go member %s of WebrpcError", f.Name, owner, errorFieldGoName(f))
	}
	// The wire key is what the field sends, so it is what must not collide.
	if slices.Contains(reservedErrorWireKeys, strings.ToLower(wire)) {
		return fmt.Errorf("schema error: json name '%s' of field '%s' in %s is reserved", wire, f.Name, owner)
	}
	return nil
}

func validateErrorFieldSet(s *WebRPCSchema, owner string, global bool, fields []*TypeField) error {
	seen := map[string]bool{}
	seenGo := map[string]string{}
	for _, f := range fields {
		if err := CheckErrorFieldName(owner, global, f); err != nil {
			return err
		}

		lower := strings.ToLower(f.SchemaJSONName())
		if seen[lower] {
			return fmt.Errorf("schema error: duplicate field name '%s' in %s", f.SchemaJSONName(), owner)
		}
		seen[lower] = true

		if prev, ok := seenGo[errorFieldGoName(f)]; ok {
			return fmt.Errorf("schema error: fields '%s' and '%s' in %s share the Go name %s, rename one or set '+ go.field.name'", prev, f.Name, owner, errorFieldGoName(f))
		}
		seenGo[errorFieldGoName(f)] = f.Name

		if err := checkErrorFieldGoTagJSON(owner, f); err != nil {
			return err
		}

		if f.Type == nil {
			return fmt.Errorf("schema error: field '%s' in %s has no type", f.Name, owner)
		}
		if err := f.Type.Parse(s); err != nil {
			return fmt.Errorf("schema error: field '%s' in %s: %w", f.Name, owner, err)
		}
		if s.varTypeHasFile(f.Type, nil) {
			return fmt.Errorf("schema error: field '%s' in %s uses the file type, which error fields cannot carry", f.Name, owner)
		}
	}
	return nil
}
