// Package ippolicy holds operator-managed, exact-address access rules.
package ippolicy

import (
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"os"
	"strings"
)

type Level int

const (
	Allow Level = iota
	SilentChat
	DenyConnect
)

type Policy struct{ entries map[netip.Addr]Level }
type Config struct {
	DenyConnect []string `json:"denyConnect"`
	SilentChat  []string `json:"silentChat"`
}

func New(config Config) (*Policy, error) {
	p := &Policy{entries: make(map[netip.Addr]Level)}
	for _, group := range []struct {
		ips   []string
		level Level
	}{{config.SilentChat, SilentChat}, {config.DenyConnect, DenyConnect}} {
		for _, value := range group.ips {
			addr, err := netip.ParseAddr(value)
			if err != nil || addr.Zone() != "" {
				return nil, fmt.Errorf("IP policy contains an invalid address")
			}
			p.entries[addr.Unmap()] = group.level
		}
	}
	return p, nil
}
func Load(path string) (*Policy, error) {
	if path == "" {
		return New(Config{})
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	var config Config
	decoder := json.NewDecoder(file)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&config); err != nil {
		return nil, err
	}
	return New(config)
}
func (p *Policy) Match(ip string) Level {
	if p == nil {
		return Allow
	}
	addr, err := netip.ParseAddr(ip)
	if err != nil {
		return Allow
	}
	return p.entries[addr.Unmap()]
}

// Forwarded addresses are trusted only from the local reverse proxy. Caddy
// must overwrite untrusted client forwarding headers; never expose the backend.
func RemoteIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	peer, err := netip.ParseAddr(host)
	if err == nil && peer.IsLoopback() {
		first, _, _ := strings.Cut(r.Header.Get("X-Forwarded-For"), ",")
		if forwarded, err := netip.ParseAddr(strings.TrimSpace(first)); err == nil {
			return forwarded.Unmap().String()
		}
	}
	if err == nil {
		return peer.Unmap().String()
	}
	return host
}
func (p *Policy) Handler(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if p.Match(RemoteIP(r)) == DenyConnect {
			http.Error(w, "Forbidden", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}
