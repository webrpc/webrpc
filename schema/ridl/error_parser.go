package ridl

import (
	"fmt"
	"strings"
)

// Bare `error` line: the global fields every error carries.
func parserStateBareError(p *parser) parserState {
	tok := p.cursor()
	p.next()

	if err := p.expectOptionalCommentOrEOL(); err != nil {
		return p.stateError(err)
	}

	if !p.indentedFieldFollows() {
		return p.stateError(fmt.Errorf("error block must list at least one indented '- name: type' field"))
	}

	return parserStateStructField(&ErrorFieldsNode{tok: tok})
}

// error <code> <name> <message> [HTTP <status code>]
func parserStateError(p *parser) parserState {
	if p.isBareErrorLine() {
		return parserStateBareError
	}

	// error <code> <name>
	matches, err := p.match(tokenWord, tokenWhitespace, tokenWord, tokenWhitespace, tokenWord, tokenWhitespace)
	if err != nil {
		return p.stateError(err)
	}

	if matches[0].val != wordError {
		return p.stateError(errUnexpectedToken)
	}

	if err := expectNumber(matches[2], matches[2].val); err != nil {
		return p.stateError(fmt.Errorf("expecting error code to be a number but got '%s'", matches[2].val))
	}

	// A '|' in the name would make the method's `+ error A|B` option unable to
	// reference it, since the option splits the list on the bar.
	if strings.Contains(matches[4].val, "|") {
		return p.stateError(fmt.Errorf("error name may not contain '|': got '%s'", matches[4].val))
	}

	return parserStateErrorMessage(&ErrorNode{
		code: newTokenNode(matches[2]),
		name: newTokenNode(matches[4]),
	})
}

// <message> [HTTP <status code>]
func parserStateErrorMessage(et *ErrorNode) parserState {
	return func(p *parser) parserState {
		var err error
		tok := p.cursor()

		// message, err := p.expectLiteralValue()
		// if err != nil {
		// 	return p.stateError(err)
		// }

		switch tok.tt {

		// "<message>"
		case tokenQuote:
			tok, err = p.expectStringValue()
			if err != nil {
				return p.stateError(err)
			}
			et.message = newTokenNode(tok)

		// <message>
		case tokenWord:
			et.message = newTokenNode(tok)
			p.next()

		default:
			return p.stateError(fmt.Errorf("expected <message> but got %v", tok))
		}

		return parserStateErrorExplicitStatusCode(et)
	}
}

// [HTTP <status code>]
func parserStateErrorExplicitStatusCode(et *ErrorNode) parserState {
	return func(p *parser) parserState {
		// Try to match HTTP
		matches, err := p.match(tokenWhitespace, tokenWord)
		if err != nil {
			return p.finishErrorLine(et)
		}

		if err := expectWord(matches[1], "HTTP"); err != nil {
			p.rewind(1)
			return p.stateError(fmt.Errorf("expecting optional 'HTTP <status code>' but got '%s'", matches[1].val))
		}

		// Match <status code>
		matches, err = p.match(tokenWhitespace, tokenWord)
		if err != nil {
			return p.stateError(fmt.Errorf("expecting '<status code>': %w", err))
		}

		if err := expectNumber(matches[1], matches[1].val); err != nil {
			p.rewind(1)
			return p.stateError(fmt.Errorf("expecting HTTP '<status code>' to be a number but got '%s'", matches[1].val))
		}

		et.httpStatus = newTokenNode(matches[1])

		return p.finishErrorLine(et)
	}
}

// Indented `- name: type` lines below an error line are its details.
func (p *parser) finishErrorLine(et *ErrorNode) parserState {
	if err := p.expectOptionalCommentOrEOL(); err != nil {
		return p.stateError(err)
	}

	if p.indentedFieldFollows() {
		return parserStateStructField(et)
	}

	p.emit(et)
	return parserDefaultState
}

// isBareErrorLine reports whether the cursor's `error` word is alone on its line.
func (p *parser) isBareErrorLine() bool {
	next := p.peek()
	if next.tt == tokenWhitespace {
		next = p.tokenAfter(p.pos + 2)
	}
	return next.tt == tokenNewLine || next.tt == tokenEOF || next.tt == tokenHash
}

// indentedFieldFollows reports whether the next content line is an indented `- name` line.
func (p *parser) indentedFieldFollows() bool {
	for i := p.pos; i < p.length; i++ {
		tok := &p.tokens[i]
		switch tok.tt {
		case tokenNewLine, tokenWhitespace:
		case tokenHash:
			for i < p.length && p.tokens[i].tt != tokenNewLine {
				i++
			}
		case tokenDash:
			return tok.col > 1
		default:
			return false
		}
	}
	return false
}

func (p *parser) tokenAfter(i int) *token {
	if i >= p.length {
		return eofToken
	}
	return &p.tokens[i]
}
