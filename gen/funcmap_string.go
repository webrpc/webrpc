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

// snakeCase converts input to snake_case. A word ends at any rune that is not
// a letter or a digit, and before an upper-case letter that follows a
// lower-case one. A run of capitals is one word, except its last letter when a
// lower-case letter follows, so "HTTPStatusV2" becomes "http_status_v2". Digits
// stay in the word before them.
func snakeCase(input string) string {
	runes := []rune(input)
	var b strings.Builder
	newWord := false
	for i, r := range runes {
		if !unicode.IsLetter(r) && !unicode.IsNumber(r) {
			newWord = true
			continue
		}
		if i > 0 && unicode.IsUpper(r) {
			prev := runes[i-1]
			if unicode.IsLetter(prev) && !unicode.IsUpper(prev) {
				newWord = true // fooBar
			} else if unicode.IsUpper(prev) && i+1 < len(runes) && unicode.IsLetter(runes[i+1]) && !unicode.IsUpper(runes[i+1]) {
				newWord = true // HTTPStatus
			}
		}
		if newWord && b.Len() > 0 {
			b.WriteByte('_')
		}
		newWord = false
		b.WriteRune(unicode.ToLower(r))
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
