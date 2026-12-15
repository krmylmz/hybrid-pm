package httpapi

import (
	"net/http/httptest"
	"testing"
)

func TestClientIP(t *testing.T) {
	cases := []struct {
		name, remote, header string
		values               []string
		want                 string
	}{
		{"direct v4", "203.0.113.7:5555", "", nil, "203.0.113.7"},
		{"direct v6 cut to /64", "[2001:db8:1:2:3:4:5:6]:443", "", nil, "2001:db8:1:2::/64"},
		{"v4-mapped v6", "[::ffff:198.51.100.1]:80", "", nil, "198.51.100.1"},
		{"header ignored when not configured", "10.0.0.1:1", "", []string{"1.2.3.4"}, "10.0.0.1"},
		{"xff rightmost wins", "10.0.0.1:1", "X-Forwarded-For", []string{"6.6.6.6, 198.51.100.9"}, "198.51.100.9"},
		{"xff last header line", "10.0.0.1:1", "X-Forwarded-For", []string{"6.6.6.6", "198.51.100.9"}, "198.51.100.9"},
		{"configured header missing", "10.0.0.1:1", "X-Real-IP", nil, "10.0.0.1"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := httptest.NewRequest("POST", "/", nil)
			r.RemoteAddr = c.remote
			h := c.header
			if h == "" {
				h = "X-Forwarded-For"
			}
			for _, v := range c.values {
				r.Header.Add(h, v)
			}
			if got := clientIP(r, c.header); got != c.want {
				t.Fatalf("got %q, want %q", got, c.want)
			}
		})
	}
}
