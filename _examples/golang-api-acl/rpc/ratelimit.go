package rpc

import (
	"context"
	"math"
	"net"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/go-chi/jwtauth/v5"

	"github.com/webrpc/webrpc/_examples/golang-api-acl/proto"
)

// RateLimiter is an in-memory fixed-window counter keyed by client.
// It is per process: run one instance, or move the counters to shared storage.
type RateLimiter struct {
	mu      sync.Mutex
	limit   int
	window  time.Duration
	windows map[string]*fixedWindow
	swept   time.Time
}

type fixedWindow struct {
	reset time.Time
	count int
}

func NewRateLimiter(limit int, window time.Duration) *RateLimiter {
	return &RateLimiter{limit: limit, window: window, windows: map[string]*fixedWindow{}}
}

// Take counts one request for key and returns the window state after it.
// RetryAfter is set only when the request exceeds the limit.
func (l *RateLimiter) Take(key string) proto.RateLimit {
	l.mu.Lock()
	defer l.mu.Unlock()

	now := time.Now()
	l.sweep(now)

	w := l.windows[key]
	if w == nil || !now.Before(w.reset) {
		w = &fixedWindow{reset: now.Add(l.window)}
		l.windows[key] = w
	}
	w.count++

	st := proto.RateLimit{
		Limit:     l.limit,
		Remaining: max(l.limit-w.count, 0),
		Reset:     w.reset.Unix(),
	}
	if w.count > l.limit {
		retryAfter := int(math.Ceil(w.reset.Sub(now).Seconds()))
		st.RetryAfter = &retryAfter
	}
	return st
}

// sweep drops expired windows once per window so idle client keys do not accumulate.
func (l *RateLimiter) sweep(now time.Time) {
	if now.Sub(l.swept) < l.window {
		return
	}
	l.swept = now
	for key, w := range l.windows {
		if !now.Before(w.reset) {
			delete(l.windows, key)
		}
	}
}

type rateLimitCtxKey struct{}

// rateLimitFrom returns the limiter state the rateLimit middleware stored for the request.
func rateLimitFrom(ctx context.Context) *proto.RateLimit {
	st, _ := ctx.Value(rateLimitCtxKey{}).(*proto.RateLimit)
	return st
}

// rateLimit is the outermost middleware, so every request counts: rejected tokens,
// unknown routes and bad content types too. The error body carries the state.
func (s *RPC) rateLimit(tokenAuth *jwtauth.JWTAuth) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			st := s.limiter.Take(rateLimitKey(tokenAuth, r))
			setRateLimitHeaders(w.Header(), st)
			r = r.WithContext(context.WithValue(r.Context(), rateLimitCtxKey{}, &st))
			if st.RetryAfter != nil {
				s.reject(w, r, proto.ErrRateLimited)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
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

// setRateLimitHeaders writes the IETF draft RateLimit-* headers; Reset is seconds from now.
func setRateLimitHeaders(h http.Header, st proto.RateLimit) {
	h.Set("RateLimit-Limit", strconv.Itoa(st.Limit))
	h.Set("RateLimit-Remaining", strconv.Itoa(st.Remaining))
	h.Set("RateLimit-Reset", strconv.FormatInt(st.Reset-time.Now().Unix(), 10))
	if st.RetryAfter != nil {
		h.Set("Retry-After", strconv.Itoa(*st.RetryAfter))
	}
}

// Option configures New.
type Option func(*RPC)

// WithRateLimit sets how many requests each client may make per window.
func WithRateLimit(limit int, window time.Duration) Option {
	return func(s *RPC) { s.limiter = NewRateLimiter(limit, window) }
}
