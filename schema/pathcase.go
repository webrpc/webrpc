package schema

import (
	"fmt"
	"strings"
)

const (
	PathCaseCamel  = "camelCase"
	PathCasePascal = "PascalCase"
)

func normalizePathCase(value string) (string, error) {
	for i := 0; i < len(value); i++ {
		if value[i] >= 0x80 {
			return "", fmt.Errorf("schema error: invalid pathcase '%s': valid values are literal, camelCase, PascalCase", value)
		}
	}
	switch strings.ToLower(value) {
	case "", "literal":
		return "", nil
	case "camelcase":
		return PathCaseCamel, nil
	case "pascalcase":
		return PathCasePascal, nil
	default:
		return "", fmt.Errorf("schema error: invalid pathcase '%s': valid values are literal, camelCase, PascalCase", value)
	}
}

func applyPathCase(name, pathCase string) string {
	if len(name) == 0 {
		return name
	}
	switch pathCase {
	case PathCaseCamel:
		if name[0] >= 'A' && name[0] <= 'Z' {
			return string(name[0]+('a'-'A')) + name[1:]
		}
	case PathCasePascal:
		if name[0] >= 'a' && name[0] <= 'z' {
			return string(name[0]-('a'-'A')) + name[1:]
		}
	}
	return name
}

// ServiceRPCName is the service's segment of the default RPC path.
func ServiceRPCName(svc *Service) string {
	if svc == nil {
		return ""
	}
	pc := ""
	if svc.Schema != nil {
		pc = svc.Schema.PathCase
	}
	return applyPathCase(svc.Name, pc)
}

// MethodRPCName is the method's segment of the default RPC path.
func MethodRPCName(m *Method) string {
	if m == nil {
		return ""
	}
	pc := ""
	if m.Service != nil && m.Service.Schema != nil {
		pc = m.Service.Schema.PathCase
	}
	return applyPathCase(m.Name, pc)
}
