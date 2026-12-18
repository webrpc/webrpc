package rpc

import (
	"math"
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
			return middleware.GetClientIP(r.Context()), nil
		}),
		httprate.WithLimitHandler(func(w http.ResponseWriter, r *http.Request) {
			// httprate's Reset header is a unix timestamp.
			reset, _ := strconv.ParseInt(w.Header().Get("X-RateLimit-Reset"), 10, 64)
			retryAfter := max(int(math.Ceil(time.Until(time.Unix(reset, 0)).Seconds())), 0)
			details := proto.RateLimitedDetails{Limit: limit, Remaining: 0, Reset: reset, RetryAfter: retryAfter}
			s.onError(r, w, proto.ErrRateLimited.WithDetails(&details))
		}),
	).Handler
}
