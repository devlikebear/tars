package serverauth

import (
	"net"
	"net/http"
	"strconv"
	"strings"
)

// proxyHeaders are what a proxy in front of the server adds; a browser or
// the desktop shell talking to it directly sends none of them. Tailscale
// serve always sends X-Forwarded-*, but Tailscale-User-Login only for a
// person's device and not for a tagged one, so the identity header alone
// does not tell a forwarded request (isTrustedLoopbackRequest looks only at
// that one).
var (
	proxyHeaders        = []string{"Forwarded", "Via", "X-Real-Ip", "X-Client-Ip", "True-Client-Ip", "Client-Ip"}
	proxyHeaderPrefixes = []string{"X-Forwarded-", "Tailscale-", "Cf-"}
)

// IsDeskRequest reports whether r came straight from this computer, for the
// few actions that only make sense in front of it (opening a window on its
// screen). It is stricter than a loopback peer address, and anything it
// cannot read counts as not from the desk:
//
//   - both ends of the connection are loopback addresses;
//   - Host is a fixed loopback name with the port the connection came in on,
//     which a rebound DNS name or a proxy's public name never is;
//   - no header a proxy adds is present, not even an empty one.
//
// A tunnel that copies bytes without speaking HTTP (ssh -L) looks the same
// as a local program here; setting one up already needs an account on this
// computer.
func IsDeskRequest(r *http.Request) bool {
	if r == nil || r.TLS != nil || !isLoopbackRemoteAddr(r.RemoteAddr) {
		return false
	}
	local, ok := r.Context().Value(http.LocalAddrContextKey).(*net.TCPAddr)
	if !ok || local == nil || !local.IP.IsLoopback() {
		return false
	}
	return isDeskHost(r.Host, local.Port) && !hasProxyHeader(r.Header)
}

func isDeskHost(hostport string, port int) bool {
	host, rawPort, err := net.SplitHostPort(hostport)
	if err != nil {
		// Only http's default port may be left out.
		host, rawPort = strings.Trim(hostport, "[]"), "80"
	}
	if rawPort != strconv.Itoa(port) {
		return false
	}
	switch strings.ToLower(host) {
	case "127.0.0.1", "localhost", "::1":
		return true
	default:
		return false
	}
}

func hasProxyHeader(header http.Header) bool {
	for _, name := range proxyHeaders {
		if _, ok := header[name]; ok {
			return true
		}
	}
	for name := range header {
		for _, prefix := range proxyHeaderPrefixes {
			if strings.HasPrefix(name, prefix) {
				return true
			}
		}
	}
	return false
}

// IsSameOriginRequest reports whether a page the server itself served sent
// r, for a request another page in the same browser must not be able to
// make. Origin must be there and match exactly, port included (a browser
// sends it with every POST, and a page cannot set it), so another site, an
// app running on another port of this computer and a program that sends no
// Origin are all refused. Sec-Fetch-Site, when the browser sends it, must
// agree. It says nothing about where Host points: IsDeskRequest does.
func IsSameOriginRequest(r *http.Request) bool {
	if r == nil || r.Host == "" {
		return false
	}
	if origins := r.Header.Values("Origin"); len(origins) != 1 || origins[0] != "http://"+r.Host {
		return false
	}
	sites := r.Header.Values("Sec-Fetch-Site")
	return len(sites) == 0 || (len(sites) == 1 && sites[0] == "same-origin")
}
