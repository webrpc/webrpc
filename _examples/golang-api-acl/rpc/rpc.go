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
	state           *State
	rateLimitMax    int
	rateLimitWindow time.Duration
	handler         http.Handler
}

// Default limit: 60 requests per minute per client. Override with WithRateLimit.
const (
	defaultRateLimit  = 60
	defaultRateWindow = time.Minute
)

func New(jwtSecret string, state *State, opts ...Option) (*RPC, error) {
	if state == nil {
		return nil, errors.New("rpc: state is required")
	}
	if err := rpcMethodACL.Verify(proto.WebRPCServices); err != nil {
		return nil, err
	}

	s := &RPC{state: state}
	for _, opt := range opts {
		opt(s)
	}
	s.handler = s.routes(AuthOptions{JWTSecret: jwtSecret, UserStore: state})
	return s, nil
}

// routes mounts the services. Rate limiting is outermost; the auth middlewares reject on their own
// and OnRequest enforces the ACL, so OnError and reject decorate every error body the same way.
func (s *RPC) routes(authOpts AuthOptions) http.Handler {
	if s.rateLimitMax == 0 {
		s.rateLimitMax, s.rateLimitWindow = defaultRateLimit, defaultRateWindow
	}
	authOpts.Reject = s.reject
	hooks := &proto.Options{OnError: s.decorate, OnRequest: s.onRequest}

	r := chi.NewRouter()
	r.Use(middleware.RequestID)
	r.Use(middleware.Logger)
	r.Use(middleware.Recoverer)
	r.Use(s.rateLimit(newTokenAuth(authOpts.JWTSecret)))

	r.Group(func(r chi.Router) {
		r.Use(VerifyToken(authOpts))
		r.Use(Session(authOpts))

		r.Handle("/v1/Store/*", proto.NewStoreServer(s, hooks))
		r.Handle("/v1/Admin/*", proto.NewAdminServer(s, hooks))
	})
	return r
}

func (s *RPC) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.handler.ServeHTTP(w, r)
}

// decorate sets the global error fields; Options.OnError and reject share it.
func (s *RPC) decorate(r *http.Request, rpcErr *proto.WebrpcError) {
	rpcErr.RequestID = middleware.GetReqID(r.Context())
	rpcErr.RateLimit = rateLimitFrom(r.Context())
	if rpcErr.HTTPStatus >= http.StatusInternalServerError {
		log.Printf("rpc error %s %s: %v", r.Method, r.URL.Path, rpcErr)
	}
}

// reject answers requests that never reach the generated server, so no OnError runs for them.
func (s *RPC) reject(w http.ResponseWriter, r *http.Request, rpcErr proto.WebrpcError) {
	s.decorate(r, &rpcErr)
	setBearerChallenge(w, rpcErr)
	proto.RespondWithError(w, rpcErr)
}

// onRequest enforces the per-method ACL. OnError has no ResponseWriter, so the Bearer challenge is set here.
func (s *RPC) onRequest(w http.ResponseWriter, r *http.Request) error {
	err := AccessControl(rpcMethodACL, r)
	var rpcErr proto.WebrpcError
	if errors.As(err, &rpcErr) {
		setBearerChallenge(w, rpcErr)
	}
	return err
}
