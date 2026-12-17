package schema

import (
	"fmt"
	"slices"
	"strings"
)

// reservedErrorFieldNames are the keys and members the error already has in each target.
var reservedErrorFieldNames = []string{"error", "code", "msg", "cause", "status", "name", "message"}

// reservedErrorWireKeys are the JSON keys the error object already carries.
var reservedErrorWireKeys = []string{"error", "code", "msg", "cause", "status"}

// reservedGoErrorMembers are the exported Go members of WebrpcError and its generated methods.
var reservedGoErrorMembers = []string{
	"Error", "Is", "Unwrap", "WithCause", "WithCausef", "StackFrames", "As", "WithDetails",
	"MarshalJSON", "UnmarshalJSON", "Name", "Code", "Message", "Cause", "HTTPStatus",
}

// IsReservedErrorFieldName reports whether a global field or error detail may not use name.
func IsReservedErrorFieldName(name string) bool {
	return slices.ContainsFunc(reservedErrorFieldNames, func(r string) bool {
		return strings.EqualFold(r, name)
	})
}

// validateErrorFields checks the global fields and each error's details, after types are parsed.
func (s *WebRPCSchema) validateErrorFields() error {
	if err := validateErrorFieldSet(s, "error block", nil, s.ErrorFields); err != nil {
		return err
	}

	for _, e := range s.Errors {
		if len(e.Details) == 0 {
			continue
		}
		owner := fmt.Sprintf("error '%s'", e.Name)
		if err := validateErrorFieldSet(s, owner, s.ErrorFields, e.Details); err != nil {
			return err
		}

		// The generated Go type for the details would collide with this type.
		for _, t := range s.Types {
			if strings.EqualFold(t.Name, e.Name+"Details") {
				return fmt.Errorf("schema error: type '%s' clashes with the details of error '%s', rename the type", t.Name, e.Name)
			}
		}
	}

	return nil
}

// validateErrorFieldSet checks one list of fields; global holds the fields details must not reuse.
func validateErrorFieldSet(s *WebRPCSchema, owner string, global, fields []*TypeField) error {
	seen := map[string]bool{}
	for _, f := range fields {
		if f == nil || f.Name == "" {
			return fmt.Errorf("schema error: empty field name in %s", owner)
		}
		if !IsValidArgName(f.Name) {
			return fmt.Errorf("schema error: invalid field name '%s' in %s", f.Name, owner)
		}
		if IsReservedErrorFieldName(f.Name) {
			return fmt.Errorf("schema error: field name '%s' in %s is reserved (reserved: %s)", f.Name, owner, strings.Join(reservedErrorFieldNames, ", "))
		}
		if slices.Contains(reservedGoErrorMembers, errorFieldGoName(f)) {
			return fmt.Errorf("schema error: field '%s' in %s collides with the generated Go member %s of WebrpcError", f.Name, owner, errorFieldGoName(f))
		}

		// The wire key is what the field sends, so it is what must not collide.
		wire := f.SchemaJSONName()
		if !IsValidArgName(wire) {
			return fmt.Errorf("schema error: invalid json name '%s' of field '%s' in %s", wire, f.Name, owner)
		}
		if slices.Contains(reservedErrorWireKeys, strings.ToLower(wire)) {
			return fmt.Errorf("schema error: json name '%s' of field '%s' in %s is reserved", wire, f.Name, owner)
		}

		lower := strings.ToLower(wire)
		if seen[lower] {
			return fmt.Errorf("schema error: duplicate field name '%s' in %s", wire, owner)
		}
		seen[lower] = true

		for _, g := range global {
			if strings.EqualFold(g.SchemaJSONName(), wire) {
				return fmt.Errorf("schema error: field '%s' in %s reuses the name of a global error field", f.Name, owner)
			}
		}

		if f.Type == nil {
			return fmt.Errorf("schema error: field '%s' in %s has no type", f.Name, owner)
		}
		if err := f.Type.Parse(s); err != nil {
			return fmt.Errorf("schema error: field '%s' in %s: %w", f.Name, owner, err)
		}
	}
	return nil
}
