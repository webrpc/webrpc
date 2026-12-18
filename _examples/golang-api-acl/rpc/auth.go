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

// ErrHandler handles auth and ACL middleware errors.
type ErrHandler func(w http.ResponseWriter, r *http.Request, err error)

// UserStore verifies that a JWT's subject still exists and checks its current
// role and ban status. Return (nil, nil) if the account does not exist.
type UserStore interface {
	GetUser(ctx context.Context, userID string) (*proto.User, error)
}

// AuthOptions configures the VerifyToken, Session, and AccessControl middlewares.
type AuthOptions struct {
	JWTSecret string
	UserStore UserStore
	OnError   ErrHandler
}

func (o *AuthOptions) applyDefaults() {
	if o.OnError == nil {
		o.OnError = defaultErrHandler
	}
}

func defaultErrHandler(w http.ResponseWriter, _ *http.Request, err error) {
	var rpcErr proto.WebRPCError
	if errors.As(err, &rpcErr) && rpcErr.HTTPStatus == http.StatusUnauthorized {
		w.Header().Set("WWW-Authenticate", "Bearer")
	}
	proto.RespondWithError(w, err)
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
// A missing Authorization header passes through as an unauthenticated request.
// Any present Authorization header that does not yield a valid token (empty
// Bearer, malformed, expired, bad signature) is rejected with 401 rather than
// downgraded to public.
func VerifyToken(opts AuthOptions) func(http.Handler) http.Handler {
	opts.applyDefaults()
	tokenAuth := jwtauth.New("HS256", []byte(opts.JWTSecret), nil)

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			token, err := jwtauth.VerifyRequest(tokenAuth, r, jwtauth.TokenFromHeader)
			if err != nil {
				if errors.Is(err, jwtauth.ErrExpired) {
					opts.OnError(w, r, proto.ErrSessionExpired)
					return
				}
				if !errors.Is(err, jwtauth.ErrNoTokenFound) || r.Header.Get("Authorization") != "" {
					opts.OnError(w, r, proto.ErrUnauthorized.WithCause(err))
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
func Session(opts AuthOptions) func(http.Handler) http.Handler {
	if opts.UserStore == nil {
		panic("rpc.Session: UserStore is required")
	}
	opts.applyDefaults()

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := r.Context()
			token, claims, err := jwtauth.FromContext(ctx)
			if err != nil && !errors.Is(err, jwtauth.ErrNoTokenFound) {
				opts.OnError(w, r, proto.ErrUnauthorized.WithCause(err))
				return
			}

			if token == nil {
				next.ServeHTTP(w, r.WithContext(WithSessionType(ctx, SessionType_Public)))
				return
			}

			sub, _ := claims["sub"].(string)
			if sub == "" {
				opts.OnError(w, r, proto.ErrUnauthorized.WithCausef("missing subject claim"))
				return
			}

			// The JWT identifies the subject; role and ban status always come from
			// UserStore so a forged or stale claim cannot escalate privileges and
			// bans take effect immediately.
			u, err := opts.UserStore.GetUser(ctx, sub)
			if err != nil {
				log.Printf("session user lookup failed for %q: %v", sub, err)
				opts.OnError(w, r, proto.ErrWebrpcInternalError)
				return
			}
			// Log the reason instead of returning it, so clients can't probe account status.
			if u == nil {
				log.Printf("session rejected: unknown account %q", sub)
				opts.OnError(w, r, proto.ErrUnauthorized)
				return
			}
			if u.Banned {
				log.Printf("session rejected: account %q is banned", sub)
				opts.OnError(w, r, proto.ErrPermissionDenied)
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
				opts.OnError(w, r, proto.ErrUnauthorized.WithCausef("unknown role %q", u.Role))
				return
			}

			next.ServeHTTP(w, r.WithContext(WithSessionType(ctx, sessionType)))
		})
	}
}

// AccessControl enforces per-method ACLs using proto.WebrpcMethods().
//
// Unlike a pass-through middleware, this middleware is deliberately
// deny-by-default: any recognized webrpc method missing from the ACL table is
// rejected (401 for public callers, 403 for authenticated callers). Unknown
// paths pass through so the webrpc handler answers 404.
func AccessControl(acl Config[ACL], opts AuthOptions) func(http.Handler) http.Handler {
	opts.applyDefaults()
	methods := proto.WebrpcMethods()

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if _, isMethod := methods[r.URL.Path]; !isMethod {
				next.ServeHTTP(w, r)
				return
			}

			if err := CheckACL(acl, r); err != nil {
				opts.OnError(w, r, err)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// CheckACL checks the request's session against the method ACL, denying by default.
// Returns nil when allowed, PermissionDenied for authenticated callers,
// Unauthorized for public ones.
func CheckACL(acl Config[ACL], r *http.Request) error {
	session, ok := GetSessionType(r.Context())
	if !ok {
		// Fail closed if the Session middleware did not run.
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

// MintToken signs an HS256 JWT identifying the subject and lifetime.
// Role and ban status are resolved from UserStore on each request.
func MintToken(jwtSecret, userID, email string, ttl time.Duration) (string, error) {
	tokenAuth := jwtauth.New("HS256", []byte(jwtSecret), nil)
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
