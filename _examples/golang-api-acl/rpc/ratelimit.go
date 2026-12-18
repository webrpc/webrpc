package rpc

import (
	"context"
	"math"
	"net"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/httprate"
	"github.com/go-chi/jwtauth/v5"

	"github.com/webrpc/webrpc/_examples/golang-api-acl/proto"
)

type rateLimitCtxKey struct{}

// rateLimitFrom returns the limiter state stored for the request.
func rateLimitFrom(ctx context.Context) *proto.RateLimit {
	st, _ := ctx.Value(rateLimitCtxKey{}).(*proto.RateLimit)
	return st
}

// rateLimit is the outermost middleware, so every request counts: rejected tokens,
// unknown routes and bad content types too. The error body carries the state.
func (s *RPC) rateLimit(tokenAuth *jwtauth.JWTAuth) func(http.Handler) http.Handler {
	limiter := httprate.NewRateLimiter(s.rateLimitMax, s.rateLimitWindow,
		httprate.WithKeyFuncs(func(r *http.Request) (string, error) { return rateLimitKey(tokenAuth, r), nil }),
		httprate.WithResponseHeaders(httprate.ResponseHeaders{
			Limit:      "RateLimit-Limit",
			Remaining:  "RateLimit-Remaining",
			Reset:      "RateLimit-Reset",
			RetryAfter: "Retry-After",
		}),
		httprate.WithLimitHandler(func(w http.ResponseWriter, r *http.Request) {
			s.reject(w, trackRateLimit(w, r, true), proto.ErrRateLimited)
		}),
	)
	return func(next http.Handler) http.Handler {
		allowed := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			next.ServeHTTP(w, trackRateLimit(w, r, false))
		})
		return limiter.Handler(allowed)
	}
}

// trackRateLimit reads the state httprate wrote to the headers, stores it on the request,
// and rewrites Reset and Retry-After as seconds from now, as the IETF draft defines them.
func trackRateLimit(w http.ResponseWriter, r *http.Request, limited bool) *http.Request {
	h := w.Header()
	limit, _ := strconv.Atoi(h.Get("RateLimit-Limit"))
	remaining, _ := strconv.Atoi(h.Get("RateLimit-Remaining"))
	reset, _ := strconv.ParseInt(h.Get("RateLimit-Reset"), 10, 64)

	st := proto.RateLimit{Limit: limit, Remaining: max(remaining, 0), Reset: reset}
	secondsLeft := max(int(math.Ceil(time.Until(time.Unix(reset, 0)).Seconds())), 0)
	h.Set("RateLimit-Remaining", strconv.Itoa(st.Remaining))
	h.Set("RateLimit-Reset", strconv.Itoa(secondsLeft))
	if limited {
		st.RetryAfter = &secondsLeft
		h.Set("Retry-After", strconv.Itoa(secondsLeft))
	}
	return r.WithContext(context.WithValue(r.Context(), rateLimitCtxKey{}, &st))
}

// rateLimitKey keys callers with a valid token by subject and everyone else by remote IP.
func rateLimitKey(tokenAuth *jwtauth.JWTAuth, r *http.Request) string {
	if token, err := jwtauth.VerifyRequest(tokenAuth, r, jwtauth.TokenFromHeader); err == nil && token != nil {
		if sub, _ := token.Subject(); sub != "" {
			return "user:" + sub
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	return "ip:" + host
}

// Option configures New.
type Option func(*RPC)

// WithRateLimit sets how many requests each client may make per window.
func WithRateLimit(limit int, window time.Duration) Option {
	return func(s *RPC) { s.rateLimitMax, s.rateLimitWindow = limit, window }
}
