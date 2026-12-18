package rpc

import (
	"errors"
	"log"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"github.com/webrpc/webrpc/_examples/golang-api-acl/proto"
)

// RPC wires the Store and Admin webrpc services behind chi, JWT verification,
// session resolution, and per-method ACL middleware.
type RPC struct {
	state     *State
	rateLimit func(http.Handler) http.Handler
	handler   http.Handler
}

// Options configures New; zero values use the defaults.
type Options struct {
	JWTSecret       string        // required
	State           *State        // required
	RateLimit       int           // requests per window per client; default 60
	RateLimitWindow time.Duration // default 1 minute
}

// New builds the server; Options sets the per-client rate limit.
func New(opts Options) (*RPC, error) {
	if opts.State == nil {
		return nil, errors.New("rpc: state is required")
	}
	if opts.JWTSecret == "" {
		return nil, errors.New("rpc: jwt secret is required")
	}
	if err := rpcMethodACL.Verify(proto.WebRPCServices); err != nil {
		return nil, err
	}
	if opts.RateLimit == 0 {
		opts.RateLimit = 60
	}
	if opts.RateLimitWindow == 0 {
		opts.RateLimitWindow = time.Minute
	}

	s := &RPC{state: opts.State}
	s.setRateLimit(opts.RateLimit, opts.RateLimitWindow)

	authOpts := AuthOptions{
		JWTSecret: opts.JWTSecret,
		UserStore: opts.State,
		OnError:   s.onError,
	}

	hooks := &proto.Options{OnError: func(r *http.Request, err *proto.WebrpcError) {
		err.RequestID = middleware.GetReqID(r.Context())
	}}

	r := chi.NewRouter()
	r.Use(middleware.RequestID)
	// Behind a proxy, use middleware.ClientIPFromXFFTrustedProxies(n) instead.
	r.Use(middleware.ClientIPFromRemoteAddr)
	r.Use(middleware.Logger)
	r.Use(middleware.Recoverer)
	r.Use(s.rateLimit)

	r.Group(func(r chi.Router) {
		r.Use(VerifyToken(authOpts))
		r.Use(Session(authOpts))

		r.Use(AccessControl(rpcMethodACL, authOpts))

		r.Handle("/v1/Store/*", proto.NewStoreServer(s, hooks))
		r.Handle("/v1/Admin/*", proto.NewAdminServer(s, hooks))
	})

	s.handler = r
	return s, nil
}

func (s *RPC) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.handler.ServeHTTP(w, r)
}

func (s *RPC) onError(w http.ResponseWriter, r *http.Request, err error) {
	var rpcErr proto.WebRPCError
	if !errors.As(err, &rpcErr) || rpcErr.HTTPStatus >= http.StatusInternalServerError {
		log.Printf("rpc error %s %s: %v", r.Method, r.URL.Path, err)
	}
	// A details error already carries its requestId; copying only WebrpcError would drop Details.
	if errors.As(err, &rpcErr) && rpcErr.RequestID == "" {
		rpcErr.RequestID = middleware.GetReqID(r.Context())
		err = rpcErr
	}
	defaultErrHandler(w, r, err)
}
