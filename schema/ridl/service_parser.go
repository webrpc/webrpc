package ridl

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/webrpc/webrpc/schema"
)

const ridlfmtReleasesURL = "https://github.com/webrpc/ridlfmt/releases"

func parseStateServiceMethodDefinition(sn *ServiceNode) parserState {
	return func(p *parser) parserState {
		var streamInput, proxy bool

		// - <name>([arguments]) [=> [([ return values ])]]
		matches, err := p.match(tokenDash, tokenWhitespace, tokenWord)
		if err != nil {
			return p.stateError(err)
		}

		methodName := matches[2]

		if matches[2].val == "stream" {
			streamInput = true

			matches, err := p.match(tokenWhitespace, tokenWord)
			if err != nil {
				return p.stateError(err)
			}

			methodName = matches[1]
		}

		if matches[2].val == wordProxy {
			proxy = true

			matches, err := p.match(tokenWhitespace, tokenWord)
			if err != nil {
				return p.stateError(err)
			}

			methodName = matches[1]
		}

		mn := &MethodNode{
			name:    newTokenNode(methodName),
			proxy:   proxy,
			comment: parseComments(p.comments, matches[0].line),
			inputs: argumentList{
				stream:    streamInput,
				arguments: []*ArgumentNode{},
			},
			outputs: argumentList{
				arguments: []*ArgumentNode{},
			},
			annotations: []*AnnotationNode{},
		}

		if proxy {
			sn.methods = append(sn.methods, mn)

			return parserStateServiceMethod(sn)
		}

		inputArguments, err := p.expectArgumentList()
		if err != nil {
			return p.stateError(err)
		}
		mn.inputs.arguments = inputArguments

		matches, err = p.match(tokenWhitespace, tokenRocket, tokenWhitespace)
		if err == nil {

			// is stream?
			matches, err := p.match(tokenWord, tokenWhitespace)
			if err == nil {
				if matches[0].val == wordStream {
					mn.outputs.stream = true
				} else {
					return p.stateError(errUnexpectedToken)
				}
			}

			// => ()
			outputArguments, err := p.expectArgumentList()
			if err != nil {
				return p.stateError(err)
			}

			mn.outputs.arguments = outputArguments
		}

		// The 'errors A|B' clause was replaced by the '+ error A|B' option line.
		pos := p.pos
		matches, err = p.match(tokenWhitespace, tokenWord)
		if err == nil && matches[1].val == wordErrors {
			return p.stateError(fmt.Errorf("'errors A|B' after the method signature is no longer supported: declare errors below the method as '+ error A|B'"))
		}
		p.pos = pos // not an errors clause, e.g. a route line on the next line

		sn.methods = append(sn.methods, mn)

		return parserStateServiceMethod(sn)
	}
}

func parserStateServiceMethod(s *ServiceNode) parserState {
	return func(p *parser) parserState {
		tok := p.cursor()

		switch tok.tt {
		case tokenNewLine, tokenWhitespace:
			p.next()

		case tokenAt:
			switch p.peek().tt {
			case tokenWord:
			case tokenWhitespace:
				return p.stateError(fmt.Errorf("expecting annotation name immediately after '@', e.g. '+ @internal' (routes start with '+', e.g. '+ GET /path')"))
			default:
				return p.stateError(fmt.Errorf("expecting annotation name after '@', e.g. '+ @internal'"))
			}
			return p.stateError(fmt.Errorf("annotations above a method are no longer supported: write it below the method as '+ @name = value', or run 'ridlfmt -w <file>' to migrate, get ridlfmt at %s", ridlfmtReleasesURL))

		case tokenHash:
			err := p.continueUntilEOL()
			if err != nil {
				return p.stateError(err)
			}

		case tokenDash:
			state := parseStateServiceMethodDefinition(s)
			return state

		case tokenPlusSign:
			// + POST /users/{userId}, a REST route for the preceding method
			if err := parseMethodRoute(p, s); err != nil {
				return p.stateError(err)
			}

		case tokenWord:
			switch {
			case tok.val == wordPath:
				return p.stateError(fmt.Errorf("service-level 'path' is no longer supported: declare absolute routes under methods, e.g. '+ GET /users/{userId}'"))

			case schema.IsRouteVerb(tok.val):
				return p.stateError(fmt.Errorf("route '%s' must start with '+': write '+ %s /path' under the method", tok.val, tok.val))

			default:
				// any other word ends the service block
				p.emit(s)
				return parserDefaultState
			}

		default:
			p.emit(s)
			return parserDefaultState

		}

		return parserStateServiceMethod(s)
	}
}

// parseMethodRoute parses a route meta line, e.g. `+ GET /users/{userId}`,
// and appends it to the method defined just above it.
func parseMethodRoute(p *parser, s *ServiceNode) error {
	if _, err := p.match(tokenPlusSign); err != nil {
		return err
	}
	if p.cursor().tt == tokenWhitespace {
		p.next()
	}

	if p.cursor().tt == tokenAt {
		if next := p.peek(); next.tt == tokenWord && next.val == wordSuccess {
			return fmt.Errorf("'+ @success' is no longer supported: write '+ success <codes>' without '@', e.g. '+ success 201'")
		}
		return parseMethodAnnotations(p, s)
	}

	tok := p.cursor()
	if tok.tt == tokenWord && (tok.val == wordSuccess || tok.val == wordError) {
		if tok.val == wordSuccess {
			return parseRouteSuccess(p, s)
		}
		return parseMethodErrors(p, s)
	}

	if len(s.methods) == 0 {
		return fmt.Errorf("route must be declared under a service method")
	}
	mn := s.methods[len(s.methods)-1]

	verbTok := p.cursor()
	if verbTok.tt == tokenNewLine || verbTok.tt == tokenEOF {
		return fmt.Errorf("expecting route verb after '+'")
	}
	if verbTok.tt != tokenWord || !schema.IsRouteVerb(verbTok.val) {
		return fmt.Errorf("expecting route '+ VERB /path' with VERB one of %s, got %q", strings.Join(schema.RouteVerbs, ", "), verbTok.val)
	}
	p.next()

	if _, err := p.match(tokenWhitespace); err != nil {
		return fmt.Errorf("expecting route path after '%s': %w", verbTok.val, err)
	}

	pathToken, err := p.expectRoutePath()
	if err != nil {
		return fmt.Errorf("expecting route path after '%s': %w", verbTok.val, err)
	}
	if err := schema.CheckRoutePathSyntax(pathToken.val); err != nil {
		return fmt.Errorf("invalid route of method '%s': %w", mn.name.String(), err)
	}
	if err := p.expectOptionalCommentOrEOL(); err != nil {
		return err
	}

	mn.routes = append(mn.routes, &RouteNode{verb: newTokenNode(verbTok), path: newTokenNode(pathToken)})
	return nil
}

// parseMethodAnnotations parses a single `+ @name[ = value]` annotation (one
// annotation per line) and attaches it to the method defined just above it.
func parseMethodAnnotations(p *parser, s *ServiceNode) error {
	if len(s.methods) == 0 {
		return fmt.Errorf("annotation must be declared under a service method")
	}
	mn := s.methods[len(s.methods)-1]

	ann, err := parseAnnotation(p)
	if err != nil {
		return err
	}
	for _, existing := range mn.annotations {
		if existing.AnnotationType().String() == ann.AnnotationType().String() {
			return fmt.Errorf("duplicate annotation type: %s", ann.AnnotationType().String())
		}
	}
	if err := p.expectOptionalCommentOrEOL(); err != nil {
		if tok := p.cursor(); tok.tt == tokenWord {
			return fmt.Errorf("expecting '=' before the annotation value, e.g. '+ @%s = %s'", ann.AnnotationType().String(), tok.val)
		}
		return fmt.Errorf("expecting comment or end of line after annotation, got %q", p.cursor().val)
	}
	mn.annotations = append(mn.annotations, ann)
	return nil
}

// parseRouteSuccess parses a `+ success <code>` option line and records the
// method's success codes; ridl.go applies them to every route of the method.
func parseRouteSuccess(p *parser, s *ServiceNode) error {
	nameTok := p.cursor()
	if nameTok.tt != tokenWord || nameTok.val != wordSuccess {
		return fmt.Errorf("expecting 'success <code>' after '+', e.g. '+ success 201'")
	}
	p.next()

	if len(s.methods) == 0 {
		return fmt.Errorf("'+ success' must be declared under a service method")
	}
	mn := s.methods[len(s.methods)-1]
	if mn.successCodes != nil {
		return fmt.Errorf("method '%s' already declares '+ success'", mn.name.String())
	}

	if _, err := p.match(tokenWhitespace); err != nil {
		return fmt.Errorf("expecting status code after '+ success': %w", err)
	}
	codeTok := p.cursor()
	if codeTok.tt != tokenWord {
		return fmt.Errorf("expecting '+ success' status code to be a number but got '%s'", codeTok.val)
	}
	// A pipe-separated set of allowed success codes, e.g. `+ success 200|201`;
	// the first is the default the handler can override at runtime.
	codes := []*TokenNode{}
	seen := map[int]bool{}
	for _, val := range strings.Split(codeTok.val, "|") {
		if expectNumber(codeTok, val) != nil {
			return fmt.Errorf("expecting '+ success' status code to be a number but got '%s'", codeTok.val)
		}
		code, err := strconv.Atoi(val)
		if err != nil {
			return fmt.Errorf("expecting '+ success' status code to be a number but got '%s'", codeTok.val)
		}
		if code < 200 || code > 299 {
			return fmt.Errorf("invalid '+ success' status code '%s' of method '%s': must be a 2xx code (200-299)", val, mn.name.String())
		}
		if seen[code] {
			return fmt.Errorf("duplicate '+ success' status code '%s' of method '%s'", val, mn.name.String())
		}
		seen[code] = true
		codes = append(codes, newTokenNode(&token{tt: codeTok.tt, val: val, pos: codeTok.pos, line: codeTok.line, col: codeTok.col}))
	}
	p.next()

	if err := p.expectOptionalCommentOrEOL(); err != nil {
		return err
	}

	mn.successCodes = codes
	return nil
}

// parseMethodErrors parses a `+ error ErrOne|ErrTwo` option line and appends the
// names to the method's error list; ridl.go maps them onto schema.Method.Errors.
func parseMethodErrors(p *parser, s *ServiceNode) error {
	nameTok := p.cursor()
	if nameTok.tt != tokenWord || nameTok.val != wordError {
		return fmt.Errorf("expecting 'error <Name>' after '+', e.g. '+ error NotFound'")
	}
	p.next()

	if len(s.methods) == 0 {
		return fmt.Errorf("'+ error' must be declared under a service method")
	}
	mn := s.methods[len(s.methods)-1]

	errorNames, err := p.expectErrorList()
	if err != nil {
		return fmt.Errorf("expecting error name after '+ error', e.g. '+ error NotFound': %w", err)
	}
	if err := p.expectOptionalCommentOrEOL(); err != nil {
		return err
	}

	// Reject a name declared twice, within one list or across '+ error' lines.
	for _, name := range errorNames {
		for _, declared := range mn.errors {
			if declared.String() == name.String() {
				return fmt.Errorf("method '%s' declares error '%s' twice", mn.name.String(), name.String())
			}
		}
		mn.errors = append(mn.errors, name)
	}
	return nil
}

func parserStateService(p *parser) parserState {
	matches, err := p.match(tokenWord, tokenWhitespace)
	if err != nil {
		return p.stateError(err)
	}

	if matches[0].val != "service" {
		return p.stateError(errUnexpectedToken)
	}

	serviceName, err := p.expectLiteralValue()
	if err != nil {
		return p.stateError(err)
	}
	if err := p.expectOptionalCommentOrEOL(); err != nil {
		return p.stateError(err)
	}

	return parserStateServiceMethod(&ServiceNode{
		name:    newTokenNode(serviceName),
		methods: []*MethodNode{},
		comment: parseComments(p.comments, matches[0].line),
	})
}

// parseAnnotation parses one `+ @name[ = value]` annotation. A bare value ends at
// the first whitespace or '#' and keeps backslashes literal; a quoted value keeps
// its spaces and escapes.
func parseAnnotation(p *parser) (*AnnotationNode, error) {
	nameMatches, err := p.match(tokenAt, tokenWord)
	if err != nil {
		return nil, fmt.Errorf("expecting annotation name after '@', e.g. '+ @internal'")
	}
	ann := &AnnotationNode{annotationType: newTokenNode(nameMatches[1])}
	name := ann.annotationType.String()

	for p.cursor().tt == tokenWhitespace {
		p.next()
	}
	switch p.cursor().tt {
	case tokenEqual:
		p.next()
		for p.cursor().tt == tokenWhitespace {
			p.next()
		}
		switch p.cursor().tt {
		case tokenHash, tokenNewLine, tokenEOF:
			return nil, fmt.Errorf("expecting value after '=' in annotation '@%s'", name)
		}
		value, err := p.expectAnnotationValue()
		if err != nil {
			return nil, fmt.Errorf("expecting value after '=' in annotation '@%s': %w", name, err)
		}
		ann.value = newTokenNode(value)
		for p.cursor().tt == tokenWhitespace {
			p.next()
		}
		if tok := p.cursor(); tok.tt != tokenAt && tok != eofToken && tok.tt != tokenNewLine && tok.tt != tokenHash {
			return nil, fmt.Errorf("unexpected %q after the value of annotation '@%s': quote values containing spaces, e.g. '+ @%s = \"two words\"'", tok.val, name, name)
		}
	case tokenColon:
		return nil, fmt.Errorf("expecting '=' before the annotation value, e.g. '+ @%s = value'", name)
	}

	if p.cursor().tt == tokenAt {
		return nil, fmt.Errorf("unexpected '@': one annotation per line")
	}
	return ann, nil
}
