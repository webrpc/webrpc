package rpc

import (
	"math"
	"net"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/httprate"
	"github.com/go-chi/jwtauth/v5"

	"github.com/webrpc/webrpc/_examples/golang-api-acl/proto"
)

// rateLimit is the outermost middleware, so every request counts, including rejected tokens and unknown routes.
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
			details := rewriteRateLimitHeaders(w.Header())
			w.Header().Set("Retry-After", strconv.Itoa(details.RetryAfter))
			s.reject(w, r, proto.ErrRateLimited.WithDetails(&details))
		}),
	)
	return func(next http.Handler) http.Handler {
		allowed := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			rewriteRateLimitHeaders(w.Header())
			next.ServeHTTP(w, r)
		})
		return limiter.Handler(allowed)
	}
}

// rewriteRateLimitHeaders makes Reset seconds from now, as the IETF draft defines it.
func rewriteRateLimitHeaders(h http.Header) proto.RateLimitedDetails {
	limit, _ := strconv.Atoi(h.Get("RateLimit-Limit"))
	remaining, _ := strconv.Atoi(h.Get("RateLimit-Remaining"))
	reset, _ := strconv.ParseInt(h.Get("RateLimit-Reset"), 10, 64)

	remaining = max(remaining, 0)
	secondsLeft := max(int(math.Ceil(time.Until(time.Unix(reset, 0)).Seconds())), 0)
	h.Set("RateLimit-Remaining", strconv.Itoa(remaining))
	h.Set("RateLimit-Reset", strconv.Itoa(secondsLeft))
	return proto.RateLimitedDetails{Limit: limit, Remaining: remaining, Reset: reset, RetryAfter: secondsLeft}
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
