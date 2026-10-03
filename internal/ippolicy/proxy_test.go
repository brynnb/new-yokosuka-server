package ippolicy

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestCloudflareProxyTrustBoundary(t *testing.T) {
	proxy, err := NewCloudflareProxy("172.64.0.0/13,2606:4700::/32")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, peer, forwarded, client, v6, want string
		status                                  int
	}{
		{"IPv4 via Caddy", "127.0.0.1:1234", "172.64.192.1", "192.0.2.1", "", "192.0.2.1", 204},
		{"IPv6 visitor and edge", "[::1]:1234", "2606:4700::1", "2001:db8::1", "", "2001:db8::1", 204},
		{"mapped IPv4", "[::ffff:127.0.0.1]:1234", "::ffff:172.64.192.1", "::ffff:192.0.2.1", "", "192.0.2.1", 204},
		{"Pseudo IPv4 overwrite", "127.0.0.1:1234", "172.64.192.1", "240.1.2.3", "2001:db8::1", "2001:db8::1", 204},
		{"ignore IPv6 header without pseudo address", "127.0.0.1:1234", "172.64.192.1", "192.0.2.1", "2001:db8::2", "192.0.2.1", 204},
		{"direct origin spoof", "127.0.0.1:1234", "198.51.100.1", "192.0.2.1", "", "198.51.100.1", 204},
		{"direct backend spoof", "198.51.100.2:1234", "172.64.192.1", "192.0.2.1", "", "198.51.100.2", 204},
		{"direct Cloudflare peer is not local Caddy", "172.64.192.1:1234", "", "192.0.2.1", "", "172.64.192.1", 204},
		{"loopback without forwarding", "127.0.0.1:1234", "", "192.0.2.1", "", "127.0.0.1", 204},
		{"ambiguous forwarding chain", "127.0.0.1:1234", "192.0.2.2, 172.64.192.1", "192.0.2.1", "", "", 400},
		{"missing visitor", "127.0.0.1:1234", "172.64.192.1", "", "", "", 400},
		{"invalid visitor", "127.0.0.1:1234", "172.64.192.1", "not-an-IP", "", "", 400},
		{"visitor list", "127.0.0.1:1234", "172.64.192.1", "192.0.2.1, 192.0.2.2", "", "", 400},
		{"scoped IPv6 visitor", "127.0.0.1:1234", "172.64.192.1", "fe80::1%eth0", "", "", 400},
		{"pseudo without original IPv6", "127.0.0.1:1234", "172.64.192.1", "240.1.2.3", "", "", 400},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest("GET", "/ws", nil)
			r.RemoteAddr = tc.peer
			for header, value := range map[string]string{"X-Forwarded-For": tc.forwarded, "CF-Connecting-IP": tc.client, "CF-Connecting-IPv6": tc.v6} {
				if value != "" {
					r.Header.Set(header, value)
				}
			}
			called := false
			w := httptest.NewRecorder()
			proxy.Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				called = true
				if got := RemoteIP(r); got != tc.want {
					t.Fatalf("IP = %q, want %q", got, tc.want)
				}
				w.WriteHeader(204)
			})).ServeHTTP(w, r)
			if w.Code != tc.status || called != (tc.status == 204) {
				t.Fatalf("status %d, called %v; want %d", w.Code, called, tc.status)
			}
		})
	}
}

func TestCloudflareProxyConfigurationAndDuplicateHeaders(t *testing.T) {
	for _, cidrs := range []string{"bad", "0.0.0.0/0", "::/0", "172.64.0.0/13,", "::ffff:172.64.0.0/109"} {
		if _, err := NewCloudflareProxy(cidrs); err == nil {
			t.Fatalf("accepted invalid configuration %q", cidrs)
		}
	}
	r := httptest.NewRequest("GET", "/ws", nil)
	r.RemoteAddr = "127.0.0.1:1234"
	r.Header.Set("X-Forwarded-For", "172.64.192.1")
	r.Header.Set("CF-Connecting-IP", "192.0.2.1")
	disabled, _ := NewCloudflareProxy("")
	disabled.Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if RemoteIP(r) != "172.64.192.1" {
			t.Fatal("Cloudflare header trusted without configuration")
		}
	})).ServeHTTP(httptest.NewRecorder(), r)
	proxy, _ := NewCloudflareProxy("172.64.0.0/13")
	for _, header := range []string{"X-Forwarded-For", "CF-Connecting-IP"} {
		duplicate := r.Clone(r.Context())
		duplicate.Header.Add(header, "192.0.2.2")
		w := httptest.NewRecorder()
		proxy.Handler(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
			t.Fatal("duplicate forwarding header reached application")
		})).ServeHTTP(w, duplicate)
		if w.Code != 400 {
			t.Fatalf("status = %d", w.Code)
		}
	}
}

func TestCloudflareIPReachesConnectionPolicy(t *testing.T) {
	proxy, _ := NewCloudflareProxy("172.64.0.0/13")
	policy, _ := New(Config{DenyConnect: []string{"192.0.2.1"}})
	handler := proxy.Handler(policy.Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(204)
	})))
	for _, client := range []string{"192.0.2.1", "192.0.2.2"} {
		r := httptest.NewRequest("GET", "/ws", nil)
		r.RemoteAddr = "127.0.0.1:1234"
		r.Header.Set("X-Forwarded-For", "172.64.192.1")
		r.Header.Set("CF-Connecting-IP", client)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		want := 204
		if client == "192.0.2.1" {
			want = 403
		}
		if w.Code != want {
			t.Fatalf("client %s: status %d, want %d", client, w.Code, want)
		}
	}
}
