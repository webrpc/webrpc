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

// SessionMiddleware turns the JWT verified by jwtauth.Verifier into a Session
// stored on the request context.
//
// A missing token becomes SessionPublic. A token that is present but invalid
// or expired is rejected with 401 Unauthorized rather than downgraded to public.
func SessionMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token, claims, err := jwtauth.FromContext(r.Context())
		if err != nil {
			if errors.Is(err, jwtauth.ErrNoTokenFound) {
				next.ServeHTTP(w, r.WithContext(WithSession(r.Context(), Session{Type: SessionPublic})))
				return
			}
			proto.RespondWithError(w, proto.ErrUnauthorized.WithCause(err))
			return
		}
		if token == nil {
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
			proto.RespondWithError(w, proto.ErrUnauthorized.WithCausef("unknown role %q", role))
			return
		}
		if sub == "" {
			proto.RespondWithError(w, proto.ErrUnauthorized.WithCausef("missing subject claim"))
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
