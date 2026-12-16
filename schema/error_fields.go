package schema

import (
	"fmt"
	"slices"
	"strings"
)

// reservedErrorFieldNames are the keys the error object already carries.
var reservedErrorFieldNames = []string{"error", "code", "msg", "cause", "status"}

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
			return fmt.Errorf("schema error: field name '%s' in %s is reserved", f.Name, owner)
		}

		lower := strings.ToLower(f.Name)
		if seen[lower] {
			return fmt.Errorf("schema error: duplicate field name '%s' in %s", f.Name, owner)
		}
		seen[lower] = true

		for _, g := range global {
			if strings.EqualFold(g.Name, f.Name) {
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
