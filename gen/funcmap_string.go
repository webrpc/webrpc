package gen

import (
	"fmt"
	"strings"
	"unicode"

	"github.com/webrpc/webrpc/schema"
)

func toString(v interface{}) string {
	switch t := v.(type) {
	case schema.VarType:
		return t.String()
	case *schema.VarType:
		if t != nil {
			return t.String()
		}
		panic(fmt.Sprintf("toString(): nil %T", v))
	case schema.Type:
		return t.Kind
	case *schema.Type:
		return t.Kind
	case string:
		return t
	case map[string]interface{}:
		var b strings.Builder
		for k, v := range t {
			b.WriteString(fmt.Sprintf("%v=%v\n", k, v))
		}
		return b.String()
	default:
		panic(fmt.Sprintf("toString(): unknown arg type %T", v))
	}
}

func join(elems interface{}, sep string) string {
	switch v := elems.(type) {
	case []string:
		return strings.Join(v, sep)
	case []interface{}:
		strElems := make([]string, len(v))
		for i, elem := range v {
			strElems[i] = toString(elem)
		}
		return strings.Join(strElems, sep)
	default:
		panic(fmt.Sprintf("join(): unknown arg type %T", v))
	}
}

func split(sep string, str string) []string {
	return strings.Split(str, sep)
}

// splitWords splits input into lower-case words. A word ends at any rune that
// is not a letter or a digit, and before an upper-case letter that follows a
// lower-case one. A run of capitals is one word, except its last letter when a
// lower-case letter follows, so "HTTPStatusV2" is "http", "status", "v2". A
// lone "s" that ends the word after a run of capitals is a plural and stays
// with the run, so "URLsList" is "urls", "list". Digits stay in the word
// before them.
func splitWords(input string) []string {
	runes := []rune(input)
	isLower := func(i int) bool {
		return i < len(runes) && unicode.IsLetter(runes[i]) && !unicode.IsUpper(runes[i])
	}
	// isPluralS reports whether runes[i] is an "s" that ends its word.
	isPluralS := func(i int) bool {
		if i >= len(runes) || runes[i] != 's' {
			return false
		}
		if i+1 == len(runes) {
			return true
		}
		next := runes[i+1]
		return unicode.IsUpper(next) || (!unicode.IsLetter(next) && !unicode.IsNumber(next))
	}

	var words []string
	var word []rune
	for i, r := range runes {
		if !unicode.IsLetter(r) && !unicode.IsNumber(r) {
			if len(word) > 0 {
				words = append(words, string(word))
				word = nil
			}
			continue
		}
		if unicode.IsUpper(r) && len(word) > 0 {
			prev := runes[i-1]
			afterLower := unicode.IsLetter(prev) && !unicode.IsUpper(prev)        // fooBar
			lastOfRun := unicode.IsUpper(prev) && isLower(i+1) && !isPluralS(i+1) // HTTPStatus, not URLs
			if afterLower || lastOfRun {
				words = append(words, string(word))
				word = nil
			}
		}
		word = append(word, unicode.ToLower(r))
	}
	if len(word) > 0 {
		words = append(words, string(word))
	}
	return words
}

// capitalize upper-cases the first rune of a word from splitWords.
func capitalize(word string) string {
	runes := []rune(word)
	runes[0] = unicode.ToUpper(runes[0])
	return string(runes)
}

// snakeCase converts input to snake_case: "HTTPStatusV2" becomes "http_status_v2".
func snakeCase(input string) string {
	return strings.Join(splitWords(input), "_")
}

// kebabCase converts input to kebab-case: "HTTPStatusV2" becomes "http-status-v2".
func kebabCase(input string) string {
	return strings.Join(splitWords(input), "-")
}

// pascalCase converts input to PascalCase: "HTTPStatusV2" becomes "HttpStatusV2".
func pascalCase(input string) string {
	var b strings.Builder
	for _, word := range splitWords(input) {
		b.WriteString(capitalize(word))
	}
	return b.String()
}

// camelCase converts input to camelCase: "HTTPStatusV2" becomes "httpStatusV2".
func camelCase(input string) string {
	var b strings.Builder
	for i, word := range splitWords(input) {
		if i > 0 {
			word = capitalize(word)
		}
		b.WriteString(word)
	}
	return b.String()
}

func applyStringFunction(fnName string, fn func(string) string) func(v interface{}) string {
	return func(v interface{}) string {
		switch t := v.(type) {
		case string:
			return fn(t)
		default:
			panic(fmt.Errorf("%v(): unknown arg type %T", fnName, v))
		}
	}
}
