package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/go-chi/jwtauth/v5"

	"github.com/webrpc/webrpc/_examples/golang-acl/proto"
)

// SessionType is a bitfield of session kinds so ACL rules can list exactly
// which callers may invoke a method.
type SessionType uint8

const (
	SessionPublic SessionType = 1 << iota // no credentials
	SessionUser                           // a valid user JWT
	SessionAdmin                          // a valid JWT with role=admin
)

type Session struct {
	Type   SessionType
	UserID string
	Email  string
}

type sessionContextKey struct{}

func WithSession(ctx context.Context, s Session) context.Context {
	return context.WithValue(ctx, sessionContextKey{}, s)
}

func SessionFromContext(ctx context.Context) Session {
	if s, ok := ctx.Value(sessionContextKey{}).(Session); ok {
		return s
	}
	return Session{Type: SessionPublic}
}

func respondUnauthorized(w http.ResponseWriter, err error) {
	w.Header().Set("WWW-Authenticate", "Bearer")
	proto.RespondWithError(w, err)
}

// SessionMiddleware turns the JWT verified by jwtauth.Verifier into a Session
// stored on the request context.
//
// A missing Authorization header becomes SessionPublic. Any present Authorization
// header that does not yield a valid token (empty Bearer, malformed, expired,
// bad signature) is rejected with 401 Unauthorized rather than downgraded to public.
//
// For valid tokens, it also looks up the account in the user store so banned or
// deleted accounts are rejected immediately instead of waiting for JWT expiry.
func SessionMiddleware(state *State) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			token, claims, err := jwtauth.FromContext(r.Context())
			if err != nil {
				if errors.Is(err, jwtauth.ErrNoTokenFound) && r.Header.Get("Authorization") == "" {
					next.ServeHTTP(w, r.WithContext(WithSession(r.Context(), Session{Type: SessionPublic})))
					return
				}
				respondUnauthorized(w, proto.ErrUnauthorized.WithCause(err))
				return
			}
			if token == nil {
				if r.Header.Get("Authorization") != "" {
					respondUnauthorized(w, proto.ErrUnauthorized.WithCausef("invalid authorization header"))
					return
				}
				next.ServeHTTP(w, r.WithContext(WithSession(r.Context(), Session{Type: SessionPublic})))
				return
			}

			sub, _ := claims["sub"].(string)
			email, _ := claims["email"].(string)
			role, _ := claims["role"].(string)

			var sessionType SessionType
			switch role {
			case "user":
				sessionType = SessionUser
			case "admin":
				sessionType = SessionAdmin
			default:
				respondUnauthorized(w, proto.ErrUnauthorized.WithCausef("unknown role %q", role))
				return
			}
			if sub == "" {
				respondUnauthorized(w, proto.ErrUnauthorized.WithCausef("missing subject claim"))
				return
			}

			// User store lookup: verify the account still exists and has not been banned.
			u, ok := state.LookupUser(sub)
			if !ok {
				respondUnauthorized(w, proto.ErrUnauthorized.WithCausef("unknown account %q", sub))
				return
			}
			if u.Banned {
				proto.RespondWithError(w, proto.ErrPermissionDenied.WithCausef("account %q is banned", sub))
				return
			}

			s := Session{
				Type:   sessionType,
				UserID: sub,
				Email:  email,
			}
			next.ServeHTTP(w, r.WithContext(WithSession(r.Context(), s)))
		})
	}
}

// MintToken signs a JWT with the given subject, email, role, and lifetime.
func MintToken(tokenAuth *jwtauth.JWTAuth, userID, email, role string, ttl time.Duration) (string, error) {
	now := time.Now().UTC()
	claims := map[string]any{
		"sub":   userID,
		"email": email,
		"role":  role,
		"iat":   now.Unix(),
		"exp":   now.Add(ttl).Unix(),
	}
	_, tokenString, err := tokenAuth.Encode(claims)
	if err != nil {
		return "", fmt.Errorf("mint token: %w", err)
	}
	return tokenString, nil
}
