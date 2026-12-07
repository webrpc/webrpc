package gen

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestMinVersion(t *testing.T) {
	tt := []struct {
		Version    string
		MinVersion string
		Result     bool
	}{
		{"v1.0.0", "v1", true},
		{"v1.0.0", "v1.0", true},
		{"v1.0.0", "v1.0.0", true},
		{"v2.5.8", "v1", true},
		{"v2.5.8", "v2.0", true},
		{"v2.5.8", "v1.1", true},
		{"v2.5.8", "v1.5.8", true},
		{"v2.5.8", "v2", true},
		{"v2.5.8", "v2.5", true},
		{"v2.5.8", "v2.5.5", true},

		{"v1.0.0", "v2", false},
		{"v1.0.0", "v2.0", false},
		{"v1.0.0", "v1.1", false},
		{"v1.0.0", "v1.5.8", false},
		{"v1.0.0", "v2", false},
		{"v2.5.8", "v3", false},
		{"v2.5.8", "v2.6", false},
		{"v2.5.8", "v2.6.0", false},
		{"v2.5.8", "v2.6.6", false},

		{"v0.13.0-dev", "v0.13.0", true},

		// Dev/untagged builds satisfy any minimum version.
		{"", "v0.9.0", true},
		{"unknown", "v0.9.0", true},
		{"(devel)", "v0.9.0", true},
		{"v0.0.0-dev", "v0.9.0", true},
	}

	for _, tc := range tt {
		if result := minVersion(tc.Version, tc.MinVersion); result != tc.Result {
			t.Errorf("unexpected result: minVersion(%q, %q) = %v", tc.Version, tc.MinVersion, result)
		}
	}
}

func TestParseMajorMinorVersion(t *testing.T) {
	tt := []struct {
		Version string
		Major   int
		Minor   int
		Error   bool
	}{
		{"v0.7", 0, 7, false},
		{"v0.7.0", 0, 7, false},
		{"v0.7.5", 0, 7, false},
		{"v0.7.0-dev", 0, 7, false},
		{"v0.7.x-dev", 0, 7, false},

		{"v1", 1, 0, false},
		{"v1.0", 1, 0, false},
		{"v1.1", 1, 1, false},
		{"v1.0.1", 1, 0, false},
		{"v1.1.1", 1, 1, false},
		{"v2", 2, 0, false},
		{"v2.0", 2, 0, false},
		{"v2.2", 2, 2, false},
		{"v2.2.0", 2, 2, false},
		{"v2.2.2", 2, 2, false},

		{"1", 1, 0, false},
		{"1.0", 1, 0, false},
		{"1.1", 1, 1, false},
		{"1.0.1", 1, 0, false},
		{"1.1.1", 1, 1, false},
		{"2", 2, 0, false},
		{"2.0", 2, 0, false},
		{"2.2", 2, 2, false},
		{"2.2.0", 2, 2, false},
		{"2.2.2", 2, 2, false},

		// Errors:
		{"", 0, 0, true},
		{"err", 0, 0, true},
	}

	for _, tc := range tt {
		major, minor, err := parseMajorMinorVersion(tc.Version)
		if err != nil && !tc.Error {
			t.Errorf("unexpected error: parseMajorMinorVersion(%q): %v", tc.Version, err)
		}
		if err == nil && tc.Error {
			t.Errorf("expected error: parseMajorMinorVersion(%q)", tc.Version)
		}
		if major != tc.Major {
			t.Errorf("major, _, _ := parseMajorMinorVersion(%q): got %v, expected %v", tc.Version, major, tc.Major)
		}
		if minor != tc.Minor {
			t.Errorf("_, minor, _ := parseMajorMinorVersion(%q): got %v, expected %v", tc.Version, minor, tc.Minor)
		}
	}
}

func TestArray(t *testing.T) {
	var a, b, c, d interface{} = "a", "b", "c", "d"

	arr := array(c, d)
	if got := len(arr); got != 2 {
		t.Errorf("array: expected two elements, got %v", got)
	}

	arr = appendFn(arr, a, b)
	if got := len(arr); got != 4 {
		t.Errorf("append: expected four elements, got %v", got)
	}

	sorted := sortFn(arr)
	if got := fmt.Sprintf("%v", sorted); got != "[a b c d]" {
		t.Errorf("sort: expected sorted array, got %v", got)
	}

	if got, _ := first(sorted); got != "a" {
		t.Errorf("first: expected a, got %v", got)
	}

	if got, _ := last(sorted); got != "d" {
		t.Errorf("last: expected d, got %v", got)
	}

	if got, err := first([]interface{}{}); err == nil || got != "" {
		t.Errorf("first(empty): expected error")
	}

	if got, err := last([]interface{}{}); err == nil || got != "" {
		t.Errorf("last(empty): expected error")
	}
}

func TestLastIndex(t *testing.T) {
	big := [...]int{3, 4, 5, 6}
	tt := []struct {
		Array  interface{}
		Result int
	}{
		{[...]int{3, 4, 5}, 2},
		{[...]string{"a", "b", "c"}, 2},
		{[...]int{}, -1},
		{[...]int{1}, 0},
		{big, 3},
		{big[0:1], 0},
		{big[1:], 2},
	}

	for _, tc := range tt {
		got := lastIndex(tc.Array)
		if got != tc.Result {
			t.Errorf("lastIndex of %v expected %d but got %d", tc.Array, tc.Result, got)
		}
	}
}

func TestSnakeCase(t *testing.T) {
	tt := []struct {
		in, out string
	}{
		// Acronym runs: the last capital starts the next word when a
		// lower-case letter follows.
		{"HTTPStatusV2", "http_status_v2"},
		{"HTTPStatus", "http_status"},
		{"getHTTPResponse", "get_http_response"},
		{"ID", "id"},
		{"userID", "user_id"},
		{"someTEXT", "some_text"},
		{"JSONToXML", "json_to_xml"},
		{"ABc", "a_bc"},
		// A lone "s" that ends the word after a run of capitals is a plural.
		{"URLs", "urls"},
		{"userIDs", "user_ids"},
		{"URLsList", "urls_list"},
		{"URLs_list", "urls_list"},
		{"HTTPServer", "http_server"}, // "s" starts a word here
		{"URLs2", "ur_ls2"},           // "s" doesn't end the word here
		// Digits stay in the word before them, and a capital after a digit
		// doesn't start a new word.
		{"V2", "v2"},
		{"item2", "item2"},
		{"Get2FACode", "get2fa_code"},
		{"base64Url", "base64url"},
		{"Status2Code", "status2code"},
		// Cases that already worked.
		{"", ""},
		{"a", "a"},
		{"A", "a"},
		{"id", "id"},
		{"GetUser", "get_user"},
		{"getUser", "get_user"},
		{"childId", "child_id"},
		{"already_snake", "already_snake"},
		{"SCREAMING_SNAKE", "screaming_snake"},
		{"kebab-case", "kebab_case"},
		{"Hello World!", "hello_world"},
		{"  __leading and trailing__  ", "leading_and_trailing"},
		{"a__b", "a_b"},
		{"ÜberCool", "über_cool"},
	}
	for _, tc := range tt {
		if got := snakeCase(tc.in); got != tc.out {
			t.Errorf("snakeCase(%q) = %q, want %q", tc.in, got, tc.out)
		}
	}
}

// The four case functions share one word splitter, so each name is checked
// in all four forms.
func TestCaseFunctions(t *testing.T) {
	tt := []struct {
		in, camel, pascal, snake, kebab string
	}{
		// Acronym runs.
		{"HTTPStatusV2", "httpStatusV2", "HttpStatusV2", "http_status_v2", "http-status-v2"},
		{"HTTPServer", "httpServer", "HttpServer", "http_server", "http-server"},
		{"getHTTPResponse", "getHttpResponse", "GetHttpResponse", "get_http_response", "get-http-response"},
		{"APIKey", "apiKey", "ApiKey", "api_key", "api-key"},
		{"JSONToXML", "jsonToXml", "JsonToXml", "json_to_xml", "json-to-xml"},
		{"userID", "userId", "UserId", "user_id", "user-id"},
		{"ID", "id", "Id", "id", "id"},
		{"V2", "v2", "V2", "v2", "v2"},
		{"CSharp", "cSharp", "CSharp", "c_sharp", "c-sharp"},
		// Plural acronyms.
		{"URLs", "urls", "Urls", "urls", "urls"},
		{"IDs", "ids", "Ids", "ids", "ids"},
		{"APIs", "apis", "Apis", "apis", "apis"},
		{"NFTs", "nfts", "Nfts", "nfts", "nfts"},
		{"userIDs", "userIds", "UserIds", "user_ids", "user-ids"},
		{"URLsList", "urlsList", "UrlsList", "urls_list", "urls-list"},
		// Digits stay in the word before them.
		{"Get2FACode", "get2faCode", "Get2faCode", "get2fa_code", "get2fa-code"},
		{"base64Url", "base64url", "Base64url", "base64url", "base64url"},
		// Names without acronyms, separators, and non-ASCII letters.
		{"", "", "", "", ""},
		{"a", "a", "A", "a", "a"},
		{"GetUser", "getUser", "GetUser", "get_user", "get-user"},
		{"getUser", "getUser", "GetUser", "get_user", "get-user"},
		{"user_id", "userId", "UserId", "user_id", "user-id"},
		{"SCREAMING_SNAKE", "screamingSnake", "ScreamingSnake", "screaming_snake", "screaming-snake"},
		{"kebab-case", "kebabCase", "KebabCase", "kebab_case", "kebab-case"},
		{"Hello World!", "helloWorld", "HelloWorld", "hello_world", "hello-world"},
		{"  __leading and trailing__  ", "leadingAndTrailing", "LeadingAndTrailing", "leading_and_trailing", "leading-and-trailing"},
		{"ÜberCool", "überCool", "ÜberCool", "über_cool", "über-cool"},
	}
	for _, tc := range tt {
		for _, f := range []struct {
			name string
			fn   func(string) string
			want string
		}{
			{"camelCase", camelCase, tc.camel},
			{"pascalCase", pascalCase, tc.pascal},
			{"snakeCase", snakeCase, tc.snake},
			{"kebabCase", kebabCase, tc.kebab},
		} {
			if got := f.fn(tc.in); got != f.want {
				t.Errorf("%s(%q) = %q, want %q", f.name, tc.in, got, f.want)
			}
		}
	}
}

func TestTemplateFuncMap(t *testing.T) {
	funcMap := templateFuncMap(map[string]interface{}{})

	{
		firstLetterToLowerFn, ok := funcMap["firstLetterToLower"]
		require.True(t, ok)
		require.NotNil(t, firstLetterToLowerFn)

		s := "Example"
		expect := "example"
		result := firstLetterToLowerFn.(func(interface{}) string)(s)
		require.Equal(t, expect, result)
	}

	{
		firstWordToLowerFn, ok := funcMap["firstWordToLower"]
		require.True(t, ok)
		require.NotNil(t, firstWordToLowerFn)

		table := []struct {
			input  string
			expect string
		}{
			{"ExampleString", "exampleString"},
			{"Example", "example"},
			{"example", "example"},
			{"", ""},
			{"apiService", "apiService"},
			{"APIService", "apiService"},
			{"API", "api"},
			{"APIv2Service", "apiv2Service"},
			{"APIv2", "apiv2"},
		}

		for _, row := range table {
			result := firstWordToLowerFn.(func(interface{}) string)(row.input)
			require.Equal(t, row.expect, result, "input: %q", row.input)
		}
	}
}
