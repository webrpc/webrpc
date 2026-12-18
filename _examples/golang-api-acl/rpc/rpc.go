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

// New builds the server; WithRateLimit overrides the default of 60 requests per minute per client.
func New(jwtSecret string, state *State, opts ...Option) (*RPC, error) {
	if state == nil {
		return nil, errors.New("rpc: state is required")
	}
	if err := rpcMethodACL.Verify(proto.WebRPCServices); err != nil {
		return nil, err
	}

	s := &RPC{state: state}
	s.setRateLimit(60, time.Minute)
	for _, opt := range opts {
		opt(s)
	}

	authOpts := AuthOptions{
		JWTSecret: jwtSecret,
		UserStore: state,
		OnError:   s.onError,
	}

	hooks := &proto.Options{OnError: setRequestID}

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
	if errors.As(err, &rpcErr) {
		setRequestID(r, &rpcErr)
		err = rpcErr
	}
	defaultErrHandler(w, r, err)
}

// setRequestID fills the global requestId error field on every error body.
func setRequestID(r *http.Request, rpcErr *proto.WebrpcError) {
	rpcErr.RequestID = middleware.GetReqID(r.Context())
}
