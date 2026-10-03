package ippolicy

import (
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"strings"
)

// CloudflareProxy resolves the two-hop Cloudflare -> local Caddy -> server
// chain. Caddy must retain its default behavior: overwrite X-Forwarded-For
// with the immediate peer, without trusting incoming forwarding headers.
// This keeps shared Caddy configuration and other games' WebSockets untouched.
type CloudflareProxy struct {
	ranges []netip.Prefix
}

func NewCloudflareProxy(cidrs string) (*CloudflareProxy, error) {
	p := &CloudflareProxy{}
	if strings.TrimSpace(cidrs) == "" {
		return p, nil
	}
	for _, value := range strings.Split(cidrs, ",") {
		prefix, err := netip.ParsePrefix(strings.TrimSpace(value))
		if err != nil || prefix.Bits() == 0 || prefix.Addr().Is4In6() {
			return nil, fmt.Errorf("invalid Cloudflare proxy CIDR %q", value)
		}
		p.ranges = append(p.ranges, prefix.Masked())
	}
	return p, nil
}

func singleHeaderIP(r *http.Request, name string) (netip.Addr, bool) {
	values := r.Header.Values(name)
	if len(values) != 1 {
		return netip.Addr{}, false
	}
	ip, err := netip.ParseAddr(strings.TrimSpace(values[0]))
	return ip.Unmap(), err == nil && ip.Zone() == ""
}

func loopbackPeer(r *http.Request) bool {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	peer, err := netip.ParseAddr(host)
	return err == nil && peer.Unmap().IsLoopback()
}

// Handler must wrap the IP policy and all consumers, including authentication
// throttling and WebSocket activity/chat logging. Never trust CF-Connecting-IP
// just because it exists: a direct-origin visitor can supply that header too.
func (p *CloudflareProxy) Handler(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if loopbackPeer(r) {
			forwarded, ok := singleHeaderIP(r, "X-Forwarded-For")
			if len(p.ranges) > 0 && len(r.Header.Values("X-Forwarded-For")) > 0 && !ok {
				http.Error(w, "invalid proxy forwarding address", http.StatusBadRequest)
				return
			}
			if ok {
				for _, prefix := range p.ranges {
					if !prefix.Contains(forwarded) {
						continue
					}
					client, ok := singleHeaderIP(r, "CF-Connecting-IP")
					if !ok {
						// Do not silently attribute malformed Cloudflare requests to
						// a shared edge address that could then be auto-shadow-banned.
						http.Error(w, "invalid proxy client address", http.StatusBadRequest)
						return
					}
					// With Pseudo IPv4 overwrite mode, recover the original IPv6
					// only for the synthetic Class E address Cloudflare documents.
					if client.Is4() && client.As4()[0] >= 240 {
						v6, valid := singleHeaderIP(r, "CF-Connecting-IPv6")
						if !valid || !v6.Is6() {
							http.Error(w, "invalid proxy client address", http.StatusBadRequest)
							return
						}
						client = v6
					}
					r = r.Clone(r.Context())
					r.Header.Set("X-Forwarded-For", client.String())
					break
				}
			}
		}
		next.ServeHTTP(w, r)
	})
}
