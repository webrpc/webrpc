package schema

import (
	"fmt"
	"strings"
)

type Service struct {
	Name     string    `json:"name"`
	Methods  []*Method `json:"methods"`
	Comments []string  `json:"comments"`

	Schema *WebRPCSchema `json:"-"` // denormalize/back-reference
}

type Method struct {
	Name        string      `json:"name"`
	Annotations Annotations `json:"annotations"`
	Comments    []string    `json:"comments"`
	Succinct    bool        `json:"succinct,omitempty"`

	StreamInput  bool `json:"streamInput,omitempty"`
	StreamOutput bool `json:"streamOutput,omitempty"`
	Proxy        bool `json:"-"` // TODO: actual implementation

	Routes []*MethodRoute `json:"routes,omitempty"` // REST routes in declaration order; the first is canonical

	Inputs  []*MethodArgument `json:"inputs"`
	Outputs []*MethodArgument `json:"outputs"`
	Errors  []string          `json:"errors,omitempty"` // List of errors this method can throw

	Service *Service `json:"-"` // denormalize/back-reference
}

type MethodArgument struct {
	Name     string   `json:"name"`
	Type     *VarType `json:"type"`
	Optional bool     `json:"optional"`

	InputArg  bool `json:"-"` // denormalize/back-reference
	OutputArg bool `json:"-"` // denormalize/back-reference

	TypeExtra `json:",omitempty"`
}

// checkGoTagJSON applies the go.tag.json rule of struct fields to a method
// argument, whose Go request or response struct carries the same tag.
func (a *MethodArgument) checkGoTagJSON(kind, methodName, serviceName string) error {
	wireName, omitted := a.Name, false
	goTag, hasGoTag := "", false
	for _, meta := range a.Meta {
		if v, ok := meta["json"].(string); ok {
			wireName, omitted = v, v == "-"
		}
		if v, ok := meta["go.tag.json"]; ok {
			s, ok := v.(string)
			if !ok {
				return fmt.Errorf("schema error: invalid go.tag.json type '%T' in %s '%s' of method '%s' in service '%s': must be string", v, kind, a.Name, methodName, serviceName)
			}
			goTag, hasGoTag = s, true
		}
	}
	if !hasGoTag {
		return nil
	}
	if problem, fix := goTagJSONProblem(goTag, wireName, omitted, ""); problem != "" {
		return fmt.Errorf("schema error: %s in %s '%s' of method '%s' in service '%s': %s", problem, kind, a.Name, methodName, serviceName, fix)
	}
	return nil
}

type Annotations map[string]*Annotation

type Annotation struct {
	AnnotationType string `json:"annotationType"`
	Value          string `json:"value"`
}

func (s *Service) Parse(schema *WebRPCSchema) error {
	s.Schema = schema // back-ref

	// Service name
	serviceName := s.Name
	if string(s.Name) == "" {
		return fmt.Errorf("schema error: service name cannot be empty")
	}
	if !startsWithUpper(serviceName) {
		return fmt.Errorf("schema error: service name must start with upper case: '%s'", serviceName)
	}

	// Ensure we don't have dupe service names (w/ normalization)
	name := strings.ToLower(s.Name)
	for _, svc := range schema.Services {
		if svc != s && name == strings.ToLower(string(svc.Name)) {
			return fmt.Errorf("schema error: duplicate service name detected in service '%s'", serviceName)
		}
	}

	// Ensure methods is defined
	if len(s.Methods) == 0 {
		return fmt.Errorf("schema error: methods cannot be empty for service '%s'", serviceName)
	}

	// Verify method names and ensure we don't have any duplicate method names
	methodList := map[string]string{}
	for _, method := range s.Methods {
		if string(method.Name) == "" {
			return fmt.Errorf("schema error: detected empty method name in service '%s", serviceName)
		}

		methodName := method.Name
		methodNameLower := strings.ToLower(methodName)

		if _, ok := methodList[methodNameLower]; ok {
			return fmt.Errorf("schema error: detected duplicate method name of '%s' in service '%s'", methodName, serviceName)
		}
		methodList[methodNameLower] = methodName
	}

	// Parse+validate methods
	for _, method := range s.Methods {
		err := method.Parse(schema, s)
		if err != nil {
			return err
		}
	}

	return nil
}

func (m *Method) Parse(schema *WebRPCSchema, service *Service) error {
	if service == nil {
		return fmt.Errorf("parse error, service arg cannot be nil")
	}
	m.Service = service // back-ref
	for _, route := range m.Routes {
		route.Method = m // back-ref
	}
	serviceName := service.Name

	// Parse+validate inputs
	if len(m.Inputs) > 1 && m.Succinct {
		return fmt.Errorf("schema error: detected multiple input arguments using succinct form for method '%s' in service '%s'", m.Name, serviceName)
	}
	for _, input := range m.Inputs {
		input.InputArg = true // back-ref
		if input.Name == "" {
			return fmt.Errorf("schema error: detected empty input argument name for method '%s' in service '%s'", m.Name, serviceName)
		}
		// A JSON schema's argument names are free text, but __proto__ would set
		// a prototype in the JavaScript decoders instead of a property.
		if input.Name == "__proto__" {
			return fmt.Errorf("schema error: invalid input argument name '%s' for method '%s' in service '%s'", input.Name, m.Name, serviceName)
		}
		err := input.Type.Parse(schema)
		if err != nil {
			return err
		}
		if err := input.checkGoTagJSON("input argument", m.Name, serviceName); err != nil {
			return err
		}
	}

	// Parse+validate outputs
	if len(m.Outputs) > 1 && m.Succinct {
		return fmt.Errorf("schema error: detected multiple output arguments using succinct form for method '%s' in service '%s'", m.Name, serviceName)
	}
	for _, output := range m.Outputs {
		output.OutputArg = true // back-ref
		if output.Name == "" {
			return fmt.Errorf("schema error: detected empty output name for method '%s' in service '%s'", m.Name, serviceName)
		}
		if output.Name == "__proto__" {
			return fmt.Errorf("schema error: invalid output name '%s' for method '%s' in service '%s'", output.Name, m.Name, serviceName)
		}
		err := output.Type.Parse(schema)
		if err != nil {
			return err
		}
		if err := output.checkGoTagJSON("output", m.Name, serviceName); err != nil {
			return err
		}
	}

	// Parse+validate errors
	for _, errorName := range m.Errors {
		found := false
		for _, schemaError := range schema.Errors {
			if schemaError.Name == errorName {
				found = true
				break
			}
		}
		if !found {
			return fmt.Errorf("schema error: method '%s' in service '%s' references undefined error '%s'", m.Name, serviceName, errorName)
		}
	}

	// Note, we allow zero inputs and zero outputs

	return nil
}
