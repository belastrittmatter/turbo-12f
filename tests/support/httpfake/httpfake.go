// Package httpfake answers HTTP calls from a handler inside the test process, with no
// socket, so the unit tier can run an adapter against a fake forge. The integration tier
// runs the same handlers behind httptest.NewServer.
package httpfake

import (
	"context"
	"net/http"
	"net/http/httptest"
)

type transport struct{ handler http.Handler }

// Client is an *http.Client whose every request is served by handler. A request whose
// context ends (a timeout) before the handler answers fails with the context's error, as
// a real connection would.
func Client(handler http.Handler) *http.Client {
	return &http.Client{Transport: transport{handler}}
}

func (t transport) RoundTrip(req *http.Request) (*http.Response, error) {
	done := make(chan *http.Response, 1)
	go func() {
		rec := httptest.NewRecorder()
		t.handler.ServeHTTP(rec, req)
		done <- rec.Result()
	}()
	select {
	case resp := <-done:
		resp.Request = req
		return resp, nil
	case <-req.Context().Done():
		return nil, context.Cause(req.Context())
	}
}
