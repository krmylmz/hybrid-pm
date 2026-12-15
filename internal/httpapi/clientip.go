package httpapi

import (
	"net"
	"net/http"
	"net/netip"
	"strings"
)

// clientIP returns the caller's address for rate limiting.
//
// header names a header set by a trusted reverse proxy (e.g. X-Forwarded-For
// or X-Real-IP). Empty means the server is reached directly and the TCP peer
// address is used. For X-Forwarded-For the rightmost entry is taken: that is
// the one our own proxy appended, while entries to its left come from the
// client and can be forged. This assumes exactly one proxy in front.
//
// IPv6 addresses are cut to their /64, because one host usually owns a whole
// /64 and could otherwise rotate addresses to dodge the limit.
func clientIP(r *http.Request, header string) string {
	raw := ""
	if header != "" {
		v := r.Header.Values(header)
		if len(v) > 0 {
			last := v[len(v)-1]
			if i := strings.LastIndexByte(last, ','); i >= 0 {
				last = last[i+1:]
			}
			raw = strings.TrimSpace(last)
		}
	}
	if raw == "" {
		raw = r.RemoteAddr
		if host, _, err := net.SplitHostPort(raw); err == nil {
			raw = host
		}
	}
	addr, err := netip.ParseAddr(raw)
	if err != nil {
		return raw
	}
	addr = addr.Unmap()
	if addr.Is6() {
		p, _ := addr.Prefix(64)
		return p.String()
	}
	return addr.String()
}
