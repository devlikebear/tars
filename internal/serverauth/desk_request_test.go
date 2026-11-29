package serverauth

import (
	"context"
	"crypto/tls"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
)

// deskRequest is what the console sends when it is open on this computer.
func deskRequest(method string) *http.Request {
	r := httptest.NewRequest(method, "http://127.0.0.1:43180/v1/x", nil)
	r.RemoteAddr = "127.0.0.1:50123"
	r.Header.Set("Origin", "http://127.0.0.1:43180")
	r.Header.Set("Sec-Fetch-Site", "same-origin")
	return withLocalAddr(r, &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 43180})
}

func withLocalAddr(r *http.Request, addr net.Addr) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), http.LocalAddrContextKey, addr))
}

func TestIsDeskRequest(t *testing.T) {
	header := func(name, value string) func(*http.Request) *http.Request {
		return func(r *http.Request) *http.Request {
			r.Header[http.CanonicalHeaderKey(name)] = []string{value}
			return r
		}
	}
	host := func(value string) func(*http.Request) *http.Request {
		return func(r *http.Request) *http.Request { r.Host = value; return r }
	}
	peer := func(value string) func(*http.Request) *http.Request {
		return func(r *http.Request) *http.Request { r.RemoteAddr = value; return r }
	}
	for _, tc := range []struct {
		name   string
		change func(*http.Request) *http.Request
		want   bool
	}{
		{"direct", func(r *http.Request) *http.Request { return r }, true},
		{"localhost name", host("localhost:43180"), true},
		{"localhost name, any case", host("LocalHost:43180"), true},
		{"IPv6", func(r *http.Request) *http.Request {
			r.Host, r.RemoteAddr = "[::1]:43180", "[::1]:50123"
			return withLocalAddr(r, &net.TCPAddr{IP: net.IPv6loopback, Port: 43180})
		}, true},
		{"default port left out", func(r *http.Request) *http.Request {
			r.Host = "127.0.0.1"
			return withLocalAddr(r, &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 80})
		}, true},

		{"remote peer", peer("100.64.0.7:50123"), false},
		{"LAN peer", peer("192.168.0.9:50123"), false},
		{"no peer", peer(""), false},
		{"unreadable peer", peer("somewhere"), false},
		{"reached on another of this computer's addresses", func(r *http.Request) *http.Request {
			return withLocalAddr(r, &net.TCPAddr{IP: net.IPv4(192, 168, 0, 2), Port: 43180})
		}, false},
		{"unknown listener", func(r *http.Request) *http.Request {
			return withLocalAddr(r, &net.UnixAddr{Name: "/tmp/x"})
		}, false},
		{"no listener address", func(r *http.Request) *http.Request {
			return withLocalAddr(r, nil)
		}, false},
		{"TLS (the server itself never speaks it)", func(r *http.Request) *http.Request {
			r.TLS = &tls.ConnectionState{}
			return r
		}, false},

		{"rebound name", host("evil.example:43180"), false},
		{"tailnet name", host("desk.tailnet.ts.net"), false},
		{"name ending in localhost", host("evil.localhost:43180"), false},
		{"another loopback address", host("127.0.0.2:43180"), false},
		{"another port", host("127.0.0.1:5173"), false},
		{"missing port", host("127.0.0.1"), false},
		{"empty host", host(""), false},
		{"malformed host", host("127.0.0.1:43180:1"), false},
		{"trailing dot", host("localhost.:43180"), false},

		{"Tailscale serve, a person", header("Tailscale-User-Login", "a@example.com"), false},
		{"Tailscale serve, a tagged device", header("X-Forwarded-For", "100.64.0.7"), false},
		{"Tailscale, any other header", header("Tailscale-Headers-Info", "x"), false},
		{"forwarded host", header("X-Forwarded-Host", "desk.ts.net"), false},
		{"forwarded proto", header("X-Forwarded-Proto", "https"), false},
		{"an empty forwarding header", header("X-Forwarded-For", ""), false},
		{"standard forwarded", header("Forwarded", "for=1.2.3.4"), false},
		{"via", header("Via", "1.1 proxy"), false},
		{"real ip", header("X-Real-Ip", "1.2.3.4"), false},
		{"client ip", header("True-Client-Ip", "1.2.3.4"), false},
		{"Cloudflare", header("Cf-Connecting-Ip", "1.2.3.4"), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := IsDeskRequest(tc.change(deskRequest(http.MethodPost))); got != tc.want {
				t.Fatalf("IsDeskRequest = %v, want %v", got, tc.want)
			}
		})
	}
	if IsDeskRequest(nil) || IsSameOriginRequest(nil) {
		t.Fatal("a nil request is neither")
	}
	if r := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:43180/", nil); IsDeskRequest(r) {
		t.Fatal("a request that names no listener is not from the desk")
	}
}

func TestIsSameOriginRequest(t *testing.T) {
	for _, tc := range []struct {
		name, host, origin, site string
		want                     bool
	}{
		{"the console", "127.0.0.1:43180", "http://127.0.0.1:43180", "same-origin", true},
		{"localhost", "localhost:43180", "http://localhost:43180", "same-origin", true},
		{"a web view without fetch metadata", "127.0.0.1:43180", "http://127.0.0.1:43180", "", true},

		{"no origin", "127.0.0.1:43180", "", "same-origin", false},
		{"opaque origin", "127.0.0.1:43180", "null", "same-origin", false},
		{"another site", "127.0.0.1:43180", "https://evil.example", "cross-site", false},
		{"another port on this computer", "127.0.0.1:43180", "http://127.0.0.1:5173", "same-site", false},
		{"the other name for this computer", "127.0.0.1:43180", "http://localhost:43180", "cross-site", false},
		{"https", "127.0.0.1:43180", "https://127.0.0.1:43180", "same-origin", false},
		{"the app's web view", "127.0.0.1:43180", "capacitor://localhost", "", false},
		{"a prefix of the host", "127.0.0.1:43180", "http://127.0.0.1:43180.evil.example", "", false},
		{"right origin, cross-site fetch", "127.0.0.1:43180", "http://127.0.0.1:43180", "cross-site", false},
		{"right origin, typed address", "127.0.0.1:43180", "http://127.0.0.1:43180", "none", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:43180/v1/x", nil)
			r.Host = tc.host
			if tc.origin != "" {
				r.Header.Set("Origin", tc.origin)
			}
			if tc.site != "" {
				r.Header.Set("Sec-Fetch-Site", tc.site)
			}
			if got := IsSameOriginRequest(r); got != tc.want {
				t.Fatalf("IsSameOriginRequest = %v, want %v", got, tc.want)
			}
		})
	}
	r := deskRequest(http.MethodPost)
	r.Header.Add("Origin", "https://evil.example")
	if IsSameOriginRequest(r) {
		t.Fatal("two origins are not one same origin")
	}
}
