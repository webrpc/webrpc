package rpc

import (
	"errors"
	"log"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"github.com/webrpc/webrpc/_examples/golang-api-acl/proto"
)

// RPC wires the Store and Admin webrpc services behind chi, JWT verification,
// session resolution, and a per-method ACL check in the server's OnRequest hook.
type RPC struct {
	state   *State
	handler http.Handler
}

func New(jwtSecret string, state *State) (*RPC, error) {
	if state == nil {
		return nil, errors.New("rpc: state is required")
	}
	if err := rpcMethodACL.Verify(proto.WebRPCServices); err != nil {
		return nil, err
	}

	s := &RPC{state: state}

	authOpts := AuthOptions{
		JWTSecret: jwtSecret,
		UserStore: state,
		OnError:   s.onError,
	}

	r := chi.NewRouter()
	r.Use(middleware.RequestID)
	r.Use(middleware.Logger)
	r.Use(middleware.Recoverer)

	r.Group(func(r chi.Router) {
		r.Use(VerifyToken(authOpts))
		r.Use(Session(authOpts))

		// Runs only for real methods, after the Content-Type check.
		serverOpts := &proto.Options{OnRequest: func(w http.ResponseWriter, r *http.Request) error {
			err := AccessControl(rpcMethodACL, r)
			if errors.Is(err, proto.ErrUnauthorized) {
				// The generated server's OnError hook has no ResponseWriter.
				w.Header().Set("WWW-Authenticate", "Bearer")
			}
			return err
		}}

		r.Handle("/v1/Store/*", proto.NewStoreServer(s, serverOpts))
		r.Handle("/v1/Admin/*", proto.NewAdminServer(s, serverOpts))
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
	defaultErrHandler(w, r, err)
}
