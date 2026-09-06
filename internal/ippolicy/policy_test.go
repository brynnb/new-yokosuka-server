package ippolicy

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestExactIPLevelsAndTrustedProxy(t *testing.T) {
	p, err := New(Config{SilentChat: []string{"192.0.2.1", "::ffff:192.0.2.2"}, DenyConnect: []string{"192.0.2.2"}})
	if err != nil {
		t.Fatal(err)
	}
	if p.Match("192.0.2.1") != SilentChat || p.Match("::ffff:192.0.2.2") != DenyConnect || p.Match("192.0.2.3") != Allow {
		t.Fatal("incorrect policy")
	}
	if _, err := New(Config{SilentChat: []string{"192.0.2.0/24"}}); err == nil {
		t.Fatal("broad network rule accepted")
	}
	r := httptest.NewRequest("GET", "/ws", nil)
	r.RemoteAddr = "198.51.100.2:1234"
	r.Header.Set("X-Forwarded-For", "192.0.2.1")
	if RemoteIP(r) != "198.51.100.2" {
		t.Fatal("untrusted forwarded IP accepted")
	}
	r.RemoteAddr = "127.0.0.1:1234"
	if RemoteIP(r) != "192.0.2.1" {
		t.Fatal("proxy address lost")
	}
	called := false
	handler := p.Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { called = true; w.WriteHeader(204) }))
	r.Header.Set("X-Forwarded-For", "192.0.2.2")
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, r)
	if w.Code != 403 || called {
		t.Fatal("hard-blocked IP reached application")
	}
	r.Header.Set("X-Forwarded-For", "192.0.2.1")
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, r)
	if w.Code != 204 || !called {
		t.Fatal("silent IP cannot connect")
	}
}
