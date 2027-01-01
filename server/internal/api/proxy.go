package api

import (
	"net/http"
	"net/netip"
	"strings"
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

	address := peerAddress(r)

	if s.trustedProxy(address) {
		return true
	}

	s.warnProxy(address)

	return false
}

// peerAddress is the address on the other end of the line, for example "172.18.0.5".
func peerAddress(r *http.Request) netip.Addr {
	return readAddress(r.RemoteAddr)
}

// readAddress accepts an address with or without a port. IPv4 in IPv6 and zones are removed before any comparison.
func readAddress(text string) netip.Addr {
	address, err := netip.ParseAddr(text)

	if err != nil {
		peer, _ := netip.ParseAddrPort(text)
		address = peer.Addr()
	}

	return address.Unmap().WithZone("")
}

// trustedProxy says whether this is a proxy that the owner named.
func (s *Server) trustedProxy(address netip.Addr) bool {
	for _, proxy := range s.options.TrustedProxies {
		if proxy.Contains(address) {
			return true
		}
	}

	return false
}

// visitor gives the address of the person, also behind a proxy. A proxy adds the address it sees at the right end of X-Forwarded-For. With
// "203.0.113.7, 192.0.2.1, 172.18.0.9", 172.18.0.9 is our own second proxy, so 192.0.2.1 is the visitor. Everything further left was written by the visitor and can be a lie.
func (s *Server) visitor(r *http.Request) netip.Addr {
	address := peerAddress(r)

	if !s.trustedProxy(address) {
		return address
	}

	// A header can be there twice. Then the second line continues the first one.
	entries := strings.Split(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ",")

	for i := len(entries) - 1; i >= 0; i-- {
		next := readAddress(strings.TrimSpace(entries[i]))

		if !next.IsValid() {
			break
		}

		address = next

		if !s.trustedProxy(address) {
			break
		}
	}

	return address
}

// isHTTPS says whether the browser talks HTTPS, to us or to our proxy.
func (s *Server) isHTTPS(r *http.Request) bool {
	if r.TLS != nil {
		return true
	}

	first, _, _ := strings.Cut(r.Header.Get("X-Forwarded-Proto"), ",")
	return s.trustedProxy(peerAddress(r)) && strings.EqualFold(strings.TrimSpace(first), "https")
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

// isNear says whether the first account may be made from here. visitor gives the proxy itself when the proxy does not say who came. Then it could be
// anybody on the internet, so that is not near.
func (s *Server) isNear(r *http.Request) bool {
	address := s.visitor(r)

	return !s.trustedProxy(address) && nearAddress(address)
}

// nearAddress allows local networks and the shared IPv4 range used by VPNs such as Tailscale.
func nearAddress(address netip.Addr) bool {
	address = address.Unmap()

	return address.IsLoopback() || address.IsPrivate() || address.IsLinkLocalUnicast() ||
		netip.PrefixFrom(netip.AddrFrom4([4]byte{100, 64, 0, 0}), 10).Contains(address)
}
