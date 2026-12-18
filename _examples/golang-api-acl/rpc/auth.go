package rpc

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"time"

	"github.com/go-chi/jwtauth/v5"

	"github.com/webrpc/webrpc/_examples/golang-api-acl/proto"
)

// UserStore verifies that a JWT's subject still exists and checks its current
// role and ban status. Return (nil, nil) if the account does not exist.
type UserStore interface {
	GetUser(ctx context.Context, userID string) (*proto.User, error)
}

// AuthOptions configures the VerifyToken and Session middlewares.
type AuthOptions struct {
	JWTSecret string
	UserStore UserStore

	// Reject answers a request the middlewares refuse; nil sends the bare error.
	Reject func(w http.ResponseWriter, r *http.Request, rpcErr proto.WebrpcError)
}

// reject fails closed: the request never reaches the next handler.
func (o AuthOptions) reject(w http.ResponseWriter, r *http.Request, err error) {
	var rpcErr proto.WebrpcError
	if !errors.As(err, &rpcErr) {
		rpcErr = proto.ErrWebrpcInternalError
	}
	if o.Reject != nil {
		o.Reject(w, r, rpcErr)
		return
	}
	setBearerChallenge(w, rpcErr)
	proto.RespondWithError(w, rpcErr)
}

// setBearerChallenge adds the WWW-Authenticate header a 401 requires.
func setBearerChallenge(w http.ResponseWriter, rpcErr proto.WebrpcError) {
	if rpcErr.HTTPStatus == http.StatusUnauthorized {
		w.Header().Set("WWW-Authenticate", "Bearer")
	}
}

// Config is a generic per-method configuration map: map[service]map[method]T.
type Config[T any] map[string]map[string]T

// Get resolves the config entry for a request path using proto.WebrpcMethods().
func (c Config[T]) Get(path string) (v T, ok bool) {
	if c == nil {
		return v, false
	}
	m, ok := proto.WebrpcMethods()[path]
	if !ok {
		return v, false
	}
	v, ok = c[m.Service()][m.Name()]
	return v, ok
}

// Verify checks that every method in proto.WebRPCServices has an entry in c,
// and that c contains no stale entries for removed methods.
func (c Config[T]) Verify(webrpcServices map[string][]string) error {
	var errs []error
	known := make(map[string]map[string]bool, len(webrpcServices))
	for service, methods := range webrpcServices {
		known[service] = make(map[string]bool, len(methods))
		for _, method := range methods {
			known[service][method] = true
			if _, ok := c[service][method]; !ok {
				errs = append(errs, fmt.Errorf("acl: %s.%s not found", service, method))
			}
		}
	}
	for service, methods := range c {
		for method := range methods {
			if !known[service][method] {
				errs = append(errs, fmt.Errorf("acl: unknown method %s.%s", service, method))
			}
		}
	}
	return errors.Join(errs...)
}

// ACL is a bitfield of allowed SessionType values (SessionType(n) is bit n).
type ACL uint64

// NewACL builds an ACL allowing the given session types.
func NewACL(sessions ...proto.SessionType) ACL {
	var a ACL
	return a.And(sessions...)
}

// And returns a copy of the ACL with additional session types enabled.
func (a ACL) And(sessions ...proto.SessionType) ACL {
	for _, s := range sessions {
		a |= 1 << s
	}
	return a
}

// Includes reports whether the ACL allows the given session type.
func (a ACL) Includes(session proto.SessionType) bool {
	return a&ACL(1<<session) != 0
}

type (
	sessionTypeCtxKey struct{}
	userCtxKey        struct{}
)

func WithSessionType(ctx context.Context, s proto.SessionType) context.Context {
	return context.WithValue(ctx, sessionTypeCtxKey{}, s)
}

func GetSessionType(ctx context.Context) (proto.SessionType, bool) {
	s, ok := ctx.Value(sessionTypeCtxKey{}).(proto.SessionType)
	return s, ok
}

func WithUser(ctx context.Context, u *proto.User) context.Context {
	return context.WithValue(ctx, userCtxKey{}, u)
}

func GetUser(ctx context.Context) (*proto.User, bool) {
	u, ok := ctx.Value(userCtxKey{}).(*proto.User)
	return u, ok
}

// VerifyToken parses and verifies Authorization: Bearer <jwt>, if present.
//
// A missing header passes through as anonymous. A present but invalid header is
// rejected here, never downgraded to public.
func VerifyToken(opts AuthOptions) func(http.Handler) http.Handler {
	tokenAuth := newTokenAuth(opts.JWTSecret)

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			token, err := jwtauth.VerifyRequest(tokenAuth, r, jwtauth.TokenFromHeader)
			if err != nil {
				if errors.Is(err, jwtauth.ErrExpired) {
					opts.reject(w, r, proto.ErrSessionExpired)
					return
				}
				if !errors.Is(err, jwtauth.ErrNoTokenFound) || r.Header.Get("Authorization") != "" {
					opts.reject(w, r, proto.ErrUnauthorized.WithCause(err))
					return
				}
			}

			ctx := r.Context()
			if token != nil {
				ctx = jwtauth.NewContext(ctx, token, nil)
			}
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// Session resolves the verified JWT subject via UserStore into a SessionType
// (Public, User, or Admin) and stores it on the request context.
//
// UserStore is required (Session panics if nil): the JWT only identifies the
// subject, while role and ban status always come from the store.
//
// A rejected request never reaches the next handler.
func Session(opts AuthOptions) func(http.Handler) http.Handler {
	if opts.UserStore == nil {
		panic("rpc.Session: UserStore is required")
	}

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			reject := func(err error) { opts.reject(w, r, err) }

			ctx := r.Context()
			token, claims, err := jwtauth.FromContext(ctx)
			if err != nil && !errors.Is(err, jwtauth.ErrNoTokenFound) {
				reject(proto.ErrUnauthorized.WithCause(err))
				return
			}

			if token == nil {
				next.ServeHTTP(w, r.WithContext(WithSessionType(ctx, SessionType_Public)))
				return
			}

			sub, _ := claims["sub"].(string)
			if sub == "" {
				reject(proto.ErrUnauthorized.WithCausef("missing subject claim"))
				return
			}

			// The JWT identifies the subject; role and ban status always come from
			// UserStore so a forged or stale claim cannot escalate privileges and
			// bans take effect immediately.
			u, err := opts.UserStore.GetUser(ctx, sub)
			if err != nil {
				log.Printf("session user lookup failed for %q: %v", sub, err)
				reject(proto.ErrWebrpcInternalError)
				return
			}
			if u == nil {
				log.Printf("session rejected: unknown account %q", sub)
				reject(proto.ErrUnauthorized)
				return
			}
			if u.Banned {
				log.Printf("session rejected: account %q is banned", sub)
				reject(proto.ErrPermissionDenied)
				return
			}
			ctx = WithUser(ctx, u)

			var sessionType proto.SessionType
			switch u.Role {
			case "user":
				sessionType = SessionType_User
			case "admin":
				sessionType = SessionType_Admin
			default:
				reject(proto.ErrUnauthorized.WithCausef("unknown role %q", u.Role))
				return
			}

			next.ServeHTTP(w, r.WithContext(WithSessionType(ctx, sessionType)))
		})
	}
}

// AccessControl returns the error that denies r, or nil. Methods missing from acl are denied, and so is a request with no session on the context.
func AccessControl(acl Config[ACL], r *http.Request) error {
	session, ok := GetSessionType(r.Context())
	if !ok {
		// No session on the context means Session did not run: fail closed.
		return proto.ErrUnauthorized
	}
	if allowed, ok := acl.Get(r.URL.Path); ok && allowed.Includes(session) {
		return nil
	}

	if session > SessionType_Public {
		return proto.ErrPermissionDenied
	}
	return proto.ErrUnauthorized
}

func newTokenAuth(secret string) *jwtauth.JWTAuth {
	return jwtauth.New("HS256", []byte(secret), nil)
}

// MintToken signs an HS256 JWT identifying the subject and lifetime.
// Role and ban status are resolved from UserStore on each request.
func MintToken(jwtSecret, userID, email string, ttl time.Duration) (string, error) {
	tokenAuth := newTokenAuth(jwtSecret)
	now := time.Now().UTC()
	claims := map[string]any{
		"sub":   userID,
		"email": email,
		"iat":   now.Unix(),
		"exp":   now.Add(ttl).Unix(),
	}
	_, tokenString, err := tokenAuth.Encode(claims)
	if err != nil {
		return "", fmt.Errorf("mint token: %w", err)
	}
	return tokenString, nil
}
