package api

import (
	"net/http"
	"net/netip"
	"time"
)

// proxyHeaders are the headers with which a reverse proxy says who the real visitor is. Go writes "X-Real-IP" as "X-Real-Ip".
var proxyHeaders = []string{"Forwarded", "X-Forwarded-For", "X-Forwarded-Proto", "X-Forwarded-Host", "X-Real-Ip"}

// proxyAllowed refuses requests through a reverse proxy that the owner did not name. All visitors behind it would look like one,
// and anybody can write these headers. A request without them is fine from everywhere.
func (s *Server) proxyAllowed(r *http.Request) bool {
	if !hasProxyHeader(r.Header) {
		return true
	}

	// RemoteAddr is "172.18.0.5:41234", the computer on the other end of the line. Nobody can invent it, unlike a header.
	// An address that cannot be read gives the zero value, which is in no range.
	peer, _ := netip.ParseAddrPort(r.RemoteAddr)
	// "::ffff:172.18.0.5" is an IPv4 address in the clothes of IPv6. Unmap gives "172.18.0.5".
	// In "fe80::1%eth0", the zone "eth0" is a network card. Contains is always false with a zone.
	address := peer.Addr().Unmap().WithZone("")

	for _, proxy := range s.options.TrustedProxies {
		if proxy.Contains(address) {
			return true
		}
	}

	s.warnProxy(address)

	return false
}

func hasProxyHeader(headers http.Header) bool {
	for _, name := range proxyHeaders {
		// Get gives "" for a header that is missing and for one that is empty. Asking the map can tell them apart.
		if _, found := headers[name]; found {
			return true
		}
	}

	return false
}

// warnProxy tells the owner which address to write in the settings, at most once a minute, so that a stranger cannot fill the log.
func (s *Server) warnProxy(address netip.Addr) {
	s.proxyWarnMu.Lock()
	defer s.proxyWarnMu.Unlock()

	if time.Since(s.lastProxyWarn) < time.Minute {
		return
	}

	s.lastProxyWarn = time.Now()
	s.options.Logger.Warn("a proxy is not in server.trusted_proxies", "address", address.String())
}
