package api

import (
	"errors"
	"net/http/httptest"
	"testing"
)

func TestPingLiveness(t *testing.T) {
	h := NewHandler(&stubService{err: errors.New("storage unavailable")})
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/ping", nil))
	if w.Code != 200 || w.Body.String() != "pong" || w.Header().Get("Content-Type") != "text/plain; charset=utf-8" {
		t.Fatal(w.Code, w.Body.String(), w.Header())
	}
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("POST", "/ping", nil))
	if w.Code != 405 || w.Header().Get("Allow") != "GET" {
		t.Fatal(w.Code, w.Header())
	}
}
