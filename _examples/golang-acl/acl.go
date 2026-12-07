package main

import (
	"fmt"
	"net/http"

	"github.com/webrpc/webrpc/_examples/golang-acl/proto"
)

// ACL is a bitmask of the session types allowed to call a method.
type ACL = SessionType

// rpcACL maps service -> method -> allowed session types.
// Deny by default: any method missing from this map has a zero ACL and is rejected.
var rpcACL = map[string]map[string]ACL{
	"Store": {
		"Ping":         SessionPublic | SessionUser | SessionAdmin,
		"ListProducts": SessionPublic | SessionUser | SessionAdmin,
		"GetProfile":   SessionUser | SessionAdmin,
		"PlaceOrder":   SessionUser,
		"ListOrders":   SessionUser | SessionAdmin,
	},
	"Admin": {
		"ListUsers": SessionAdmin,
		"BanUser":   SessionAdmin,
	},
}

// ValidateACL checks that every method in proto.WebRPCServices has a non-zero
// entry in rpcACL and that rpcACL has no stale entries for removed methods.
// Call this at startup and in tests so a new method cannot ship accidentally open.
func ValidateACL() error {
	for service, methods := range proto.WebRPCServices {
		svcACL, ok := rpcACL[service]
		if !ok {
			return fmt.Errorf("acl: missing service %q", service)
		}
		for _, method := range methods {
			if svcACL[method] == 0 {
				return fmt.Errorf("acl: missing entry for %s.%s", service, method)
			}
		}
	}

	known := make(map[string]map[string]bool, len(proto.WebRPCServices))
	for service, methods := range proto.WebRPCServices {
		known[service] = make(map[string]bool, len(methods))
		for _, m := range methods {
			known[service][m] = true
		}
	}
	for service, methods := range rpcACL {
		for method := range methods {
			if !known[service][method] {
				return fmt.Errorf("acl: unknown method %s.%s", service, method)
			}
		}
	}
	return nil
}

// ACLMiddleware checks the caller's SessionType against rpcACL using the
// generated proto.WebrpcMethods() lookup table.
func ACLMiddleware(next http.Handler) http.Handler {
	methods := proto.WebrpcMethods()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		m, ok := methods[r.URL.Path]
		if !ok {
			// Not an RPC method: let the webrpc handler answer 404.
			next.ServeHTTP(w, r)
			return
		}

		allowed := rpcACL[m.Service()][m.Name()] // zero (denied) if missing
		s := SessionFromContext(r.Context())
		if allowed&s.Type == 0 {
			if s.Type == SessionPublic {
				proto.RespondWithError(w, proto.ErrUnauthorized)
			} else {
				proto.RespondWithError(w, proto.ErrPermissionDenied)
			}
			return
		}

		next.ServeHTTP(w, r)
	})
}
