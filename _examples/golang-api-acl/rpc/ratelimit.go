package rpc

import (
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5/middleware"
	"github.com/go-chi/httprate"

	"github.com/webrpc/webrpc/_examples/golang-api-acl/proto"
)

// Option configures New.
type Option func(*RPC)

// WithRateLimit sets how many requests each client may make per window.
func WithRateLimit(limit int, window time.Duration) Option {
	return func(s *RPC) { s.setRateLimit(limit, window) }
}

func (s *RPC) setRateLimit(limit int, window time.Duration) {
	s.rateLimit = httprate.NewRateLimiter(limit, window,
		httprate.WithKeyFuncs(func(r *http.Request) (string, error) {
			// Canonicalize so an IPv6 client can't rotate addresses within its /64.
			return httprate.CanonicalizeIP(middleware.GetClientIP(r.Context())), nil
		}),
		httprate.WithErrorHandler(func(w http.ResponseWriter, r *http.Request, err error) {
			s.onError(r, w, proto.ErrWebrpcInternalError.WithCausef("%w", err))
		}),
		httprate.WithLimitHandler(func(w http.ResponseWriter, r *http.Request) {
			// Reuse the headers httprate already set so details match them.
			h := w.Header()
			remaining, _ := strconv.Atoi(h.Get("X-RateLimit-Remaining"))
			reset, _ := strconv.ParseInt(h.Get("X-RateLimit-Reset"), 10, 64)
			retryAfter, _ := strconv.Atoi(h.Get("Retry-After"))
			details := proto.RateLimitedDetails{Limit: limit, Remaining: max(remaining, 0), Reset: reset, RetryAfter: retryAfter}
			s.onError(r, w, proto.ErrRateLimited.WithDetails(details))
		}),
	).Handler
}
