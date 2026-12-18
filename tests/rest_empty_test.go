package tests

//go:generate webrpc-gen -schema=./schema/rest_empty.ridl -target=golang -pkg=restempty -client -server -out=./restempty/restempty.gen.go

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/webrpc/webrpc/tests/restempty"
)

type restEmptyImpl struct{}

func (restEmptyImpl) Reset(ctx context.Context, id uint64) (*restempty.Empty, error) {
	return &restempty.Empty{}, nil
}

func (restEmptyImpl) Maybe(ctx context.Context, id uint64) (*restempty.Empty, error) {
	return nil, nil
}

func (restEmptyImpl) Touch(ctx context.Context, id uint64) error { return nil }

// The server writes no body on any success code of an empty-response route that
// declares 204 or 205, 200 included. The client decodes that as the zero response.
func TestRESTEmptyResponseWithoutBody(t *testing.T) {
	srv := httptest.NewServer(restempty.NewRestEmptyServer(restEmptyImpl{}))
	defer srv.Close()
	api := restempty.NewRestEmptyClient(srv.URL, srv.Client())

	e, err := api.Reset(context.Background(), 1)
	require.NoError(t, err)
	assert.Equal(t, &restempty.Empty{}, e)
	require.NoError(t, api.Touch(context.Background(), 1))
}

// A 200 without a body is the zero response too.
func TestRESTEmptyResponse200WithoutBody(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	api := restempty.NewRestEmptyClient(srv.URL, srv.Client())

	e, err := api.Reset(context.Background(), 1)
	require.NoError(t, err)
	assert.Equal(t, &restempty.Empty{}, e)
	require.NoError(t, api.Touch(context.Background(), 1))
}

// An optional empty output stays nil on a bodyless success.
func TestRESTEmptyOptionalOutputStaysNil(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusResetContent)
	}))
	defer srv.Close()
	api := restempty.NewRestEmptyClient(srv.URL, srv.Client())

	e, err := api.Maybe(context.Background(), 1)
	require.NoError(t, err)
	assert.Nil(t, e)
}
