package http

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestHealthAndProtectedRoutes(t *testing.T) {
	router := NewRouter(func(context.Context) error { return errors.New("internal detail") })
	for _, test := range []struct {
		method, path string
		status       int
	}{
		{http.MethodGet, "/health/live", 200},
		{http.MethodGet, "/health/ready", 503},
		{http.MethodPost, "/v1/organizations", 404},
		{http.MethodPost, "/v1/organizations/test/invitations/test/accept", 404},
	} {
		reply := httptest.NewRecorder()
		router.ServeHTTP(reply, httptest.NewRequest(test.method, test.path, nil))
		if reply.Code != test.status {
			t.Errorf("%s %s got %d, want %d", test.method, test.path, reply.Code, test.status)
		}
	}
}
