package gen

import (
	"fmt"
	"strings"

	"github.com/Masterminds/sprig/v3"
	"github.com/davecgh/go-spew/spew"
	"github.com/webrpc/webrpc/schema"
)

// Template functions are part of webrpc-gen API. Keep backward-compatible.
func templateFuncMap(opts map[string]interface{}) map[string]interface{} {
	f := sprig.FuncMap()
	extra := map[string]interface{}{
		// Template flow, errors, debugging.
		"stderrPrint":  stderrPrint,  // v0.13.0
		"stderrPrintf": stderrPrintf, // v0.7.0
		"exit":         exit,         // v0.7.0
		"minVersion":   minVersion,   // v0.7.0
		"dump":         spew.Sdump,   // v0.13.0
		"hasField":     hasField,     // v0.13.0

		// Schema type helpers.
		"isBasicType":   isCoreType,   // v0.7.0 (deprecated in v0.9.0)
		"isCoreType":    isCoreType,   // v0.9.0
		"isStructType":  isStructType, // v0.7.0
		"isEnumType":    isEnumType,   // v0.7.0
		"isAliasType":   isAliasType,
		"enumWireValue": enumWireValue, // v0.47.0
		"isMapType":     isMapType,     // v0.7.0
		"isByteType":    isByteType,
		"isListType":    isListType,   // v0.7.0
		"mapKeyType":    mapKeyType,   // v0.7.0
		"mapValueType":  mapValueType, // v0.7.0
		"listElemType":  listElemType, // v0.7.0
		"isString": func(v interface{}) bool { // v0.30.0
			_, ok := v.(string)
			return ok
		},

		// Dictionary (map[string]any).
		"dict":   dict,   // v0.7.0
		"get":    get,    // v0.7.0
		"set":    set,    // v0.7.0
		"exists": exists, // v0.7.0

		// Generic utils.
		"lastIndex": lastIndex, // v0.18.0
		"array":     array,     // v0.11.2 (string support since v0.8.0)
		"append":    appendFn,  // v0.11.2 (string support since v0.7.0)
		"first":     first,     // v0.11.2 (string support since v0.7.0)
		"last":      last,      // v0.11.2 (string support since v0.7.0)
		"sort":      sortFn,    // v0.11.2 (string support since v0.8.0)
		"coalesce":  coalesce,  // v0.7.0
		"default":   defaultFn, // v0.7.0
		"in":        in,        // v0.7.0
		"ternary":   ternary,   // v0.7.0

		// String utils.
		"join":       join,                                            // v0.7.0
		"split":      split,                                           // v0.7.0
		"hasPrefix":  strings.HasPrefix,                               // v0.7.0
		"hasSuffix":  strings.HasSuffix,                               // v0.7.0
		"trimPrefix": strings.TrimPrefix,                              // v0.8.0
		"trimSuffix": strings.TrimSuffix,                              // v0.8.0
		"toLower":    applyStringFunction("toLower", strings.ToLower), // v0.7.0
		"toUpper":    applyStringFunction("toLower", strings.ToUpper), // v0.7.0
		"firstLetterToLower": applyStringFunction("firstLetterToLower", func(input string) string { // v0.7.0
			if input == "" {
				return ""
			}
			return strings.ToLower(input[:1]) + input[1:]
		}),
		"firstLetterToUpper": applyStringFunction("firstLetterToUpper", func(input string) string { // v0.7.0
			if input == "" {
				return ""
			}
			return strings.ToUpper(input[:1]) + input[1:]
		}),
		"firstWordToLower": applyStringFunction("firstWordToLower", func(input string) string { // v0.29.0
			if input == "" {
				return ""
			}
			if input[0] >= 'a' && input[0] <= 'z' {
				return input
			}

			letters := []rune(input)
			length := len(letters)
			if length == 0 {
				return ""
			}

			isUpper := func(r rune) bool { return r >= 'A' && r <= 'Z' }
			isLower := func(r rune) bool { return r >= 'a' && r <= 'z' }
			isDigit := func(r rune) bool { return r >= '0' && r <= '9' }

			j := 0
			if isUpper(letters[0]) {
				for j < length && isUpper(letters[j]) {
					j++
				}
				if j > 1 && j < length && isLower(letters[j]) && (j+1) < length && isLower(letters[j+1]) {
					j--
				}
				for j < length && (isLower(letters[j]) || isDigit(letters[j])) {
					j++
				}
			} else {
				for j < length && (isLower(letters[j]) || isDigit(letters[j])) {
					j++
				}
			}

			// Lowercase the first word prefix and append the rest unchanged.
			prefix := strings.ToLower(string(letters[:j]))
			return prefix + string(letters[j:])
		}),
		"camelCase":  applyStringFunction("camelCase", camelCase),   // v0.7.0
		"pascalCase": applyStringFunction("pascalCase", pascalCase), // v0.7.0
		"snakeCase":  applyStringFunction("snakeCase", snakeCase),   // v0.7.0
		"kebabCase":  applyStringFunction("kebabCase", kebabCase),   // v0.7.0
		"replaceAll": strings.ReplaceAll,

		// Go alias wire encoding
		"goAliasEncodingTarget": goAliasEncodingTarget,

		// Schema bigint analysis + helpers
		"SchemaUsesAny":            schema.SchemaUsesAny,
		"tsMethodShapes":           tsMethodShapes,
		"tsSharedMethodName":       tsSharedMethodName,
		"SchemaUsesBigInts":        schema.SchemaUsesBigInts,        // v0.30.0
		"SchemaBigIntFieldsByType": schema.SchemaBigIntFieldsByType, // v0.30.0

		// Schema file upload/download analysis + helpers
		"MethodHasBareInput":    methodHasBareInput,
		"MethodHasFileUpload":   schema.MethodHasFileUpload,   // v0.46.0
		"MethodHasFileDownload": schema.MethodHasFileDownload, // v0.46.0
		"MethodFileParts":       schema.MethodFileParts,       // v0.46.0

		// Schema REST route analysis + helpers
		"MethodHasRoute":         schema.MethodHasRoute,         // v0.47.0
		"MethodCanonicalRoute":   schema.MethodCanonicalRoute,   // v0.47.0
		"RouteHasBody":           schema.RouteHasBody,           // v0.47.0
		"RouteHasBodyFields":     schema.RouteHasBodyFields,     // v0.47.0
		"RoutePath":              schema.RoutePath,              // v0.47.0
		"RoutePattern":           schema.RoutePattern,           // v0.47.0
		"RouteSuccessStatus":     schema.RouteSuccessStatus,     // v0.47.0
		"RouteSuccessCodes":      schema.RouteSuccessCodes,      // v0.47.0
		"MethodHasEmptyResponse": schema.MethodHasEmptyResponse, // v0.47.0
		"RouteRestBehavior":      routeRestBehavior,             // static WriteHeader split
		"RouteParams":            schema.RouteParams,            // v0.47.0
		"RouteShapeOf":           schema.RouteShapeOf,           // switch-based REST router
		"RouteHandlerField":      schema.RouteHandlerField,      // switch-based REST router
		"RestRouter":             schema.RestRouter,             // switch-based REST router
		"RestFeaturesOf":         schema.RestFeaturesOf,         // switch-based REST router
		"RestSegHelpers":         schema.RestSegHelpers,         // switch-based REST router
		"QuotedList":             schema.QuotedList,             // switch-based REST router
		"RPCPathCondition":       schema.RPCPathCondition,       // switch-based REST router
		"RestVarName":            schema.RestVarName,            // switch-based REST router

		// Schema default RPC path casing helpers
		"ServiceRPCName": schema.ServiceRPCName,
		"MethodRPCName":  schema.MethodRPCName,
		"MethodRPCPath":  schema.MethodRPCPath,
	}

	for k, v := range extra {
		f[k] = v
	}

	return f
}

// routeRestBehavior renders the two restHandler status args that fix one
// route's WriteHeader responsibility at codegen time: status is 0 on
// multi-code routes, where the handler writes one of the declared codes, and
// the declared status on single-code routes, where the framework writes it;
// writeBody is false for an empty response whose set contains 204 or 205.
func routeRestBehavior(r *schema.MethodRoute) string {
	codes := schema.RouteSuccessCodes(r)
	bodyless := false
	if r.Method != nil && schema.MethodHasEmptyResponse(r.Method) {
		for _, code := range codes {
			if code == 204 || code == 205 {
				bodyless = true
			}
		}
	}
	status := codes[0]
	if len(codes) > 1 {
		status = 0
	}
	return fmt.Sprintf("%d, %t", status, !bodyless)
}
