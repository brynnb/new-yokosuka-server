// Package ippolicy holds manual and automatic exact-address access rules.
package ippolicy

import (
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"sort"
	"sync"
)

type Level int

const (
	Allow Level = iota
	SilentChat
	DenyConnect
)

type Policy struct {
	mu             sync.RWMutex
	entries        map[netip.Addr]Level
	silentAccounts map[int64]bool
	automatic      map[netip.Addr]bool
	stateFile      string
}
type Config struct {
	DenyConnect    []string `json:"denyConnect"`
	SilentChat     []string `json:"silentChat"`
	SilentAccounts []int64  `json:"silentAccounts,omitempty"`
}

func New(config Config) (*Policy, error) {
	p := &Policy{entries: make(map[netip.Addr]Level), automatic: make(map[netip.Addr]bool), silentAccounts: make(map[int64]bool)}
	for _, id := range config.SilentAccounts {
		if id <= 0 {
			return nil, fmt.Errorf("silent account ID must be positive")
		}
		p.silentAccounts[id] = true
	}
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
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.entries[addr.Unmap()]
}

// Account rules follow every character and connection, including IP changes.
func (p *Policy) SilentAccount(id int64) bool {
	if p == nil || id <= 0 {
		return false
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.silentAccounts[id]
}

// LoadState extends the same policy with its writable runtime state. Manual
// connection-deny rules still win; the read-only operator file is never edited.
func (p *Policy) LoadState(path string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.stateFile = path
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	body, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	var ips []string
	if err == nil {
		if err = json.Unmarshal(body, &ips); err != nil {
			return err
		}
	}
	for _, ip := range ips {
		addr, err := netip.ParseAddr(ip)
		if err != nil || addr.Zone() != "" {
			return fmt.Errorf("invalid automatic IP policy address")
		}
		addr = addr.Unmap()
		p.automatic[addr] = true
		if p.entries[addr] != DenyConnect {
			p.entries[addr] = SilentChat
		}
	}
	return p.saveLocked()
}

// AddSilent takes effect even if durable storage fails; callers must log that
// operator error without showing a notice to the sender or retaining chat text.
func (p *Policy) AddSilent(ip string) error {
	addr, err := netip.ParseAddr(ip)
	if err != nil || addr.Zone() != "" {
		return fmt.Errorf("invalid IP for automatic policy")
	}
	addr = addr.Unmap()
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.entries[addr] == DenyConnect {
		return nil
	}
	p.entries[addr] = SilentChat
	p.automatic[addr] = true
	return p.saveLocked()
}

func (p *Policy) saveLocked() error {
	if p.stateFile == "" {
		return nil
	}
	ips := make([]string, 0, len(p.automatic))
	for ip := range p.automatic {
		ips = append(ips, ip.String())
	}
	sort.Strings(ips)
	body, err := json.Marshal(ips)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(p.stateFile), ".ip-policy-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if _, err = f.Write(body); err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if err = os.Rename(tmp, p.stateFile); err != nil {
		return err
	}
	dir, err := os.Open(filepath.Dir(p.stateFile))
	if err != nil {
		return err
	}
	defer dir.Close()
	return dir.Sync()
}

// Forwarded addresses are trusted only from the local reverse proxy. Caddy
// must overwrite untrusted client forwarding headers; never expose the backend.
func RemoteIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	peer, err := netip.ParseAddr(host)
	if err == nil && peer.Unmap().IsLoopback() {
		if forwarded, ok := singleHeaderIP(r, "X-Forwarded-For"); ok {
			return forwarded.String()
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
