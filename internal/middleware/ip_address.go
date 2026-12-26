package middleware

import (
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"strings"

	"github.com/go-chi/httprate"
	"github.com/tkahng/playground/internal/contextstore"
	"github.com/tkahng/playground/internal/tools/logger"
)

// cloudflareRanges are the addresses Cloudflare sends requests from, as listed on
// https://www.cloudflare.com/ips/ on 2026-12-26.
var cloudflareRanges = []netip.Prefix{
	netip.MustParsePrefix("173.245.48.0/20"),
	netip.MustParsePrefix("103.21.244.0/22"),
	netip.MustParsePrefix("103.22.200.0/22"),
	netip.MustParsePrefix("103.31.4.0/22"),
	netip.MustParsePrefix("141.101.64.0/18"),
	netip.MustParsePrefix("108.162.192.0/18"),
	netip.MustParsePrefix("190.93.240.0/20"),
	netip.MustParsePrefix("188.114.96.0/20"),
	netip.MustParsePrefix("197.234.240.0/22"),
	netip.MustParsePrefix("198.41.128.0/17"),
	netip.MustParsePrefix("162.158.0.0/15"),
	netip.MustParsePrefix("104.16.0.0/13"),
	netip.MustParsePrefix("104.24.0.0/14"),
	netip.MustParsePrefix("172.64.0.0/13"),
	netip.MustParsePrefix("131.0.72.0/22"),
	netip.MustParsePrefix("2400:cb00::/32"),
	netip.MustParsePrefix("2606:4700::/32"),
	netip.MustParsePrefix("2803:f800::/32"),
	netip.MustParsePrefix("2405:b500::/32"),
	netip.MustParsePrefix("2405:8100::/32"),
	netip.MustParsePrefix("2a06:98c0::/29"),
	netip.MustParsePrefix("2c0f:f248::/32"),
}

// ClientIP returns the address of the visitor who sent r, or "" if it can't be read.
//
// In production a request comes through Cloudflare and then our proxy, which replaces
// X-Forwarded-For with the address that connected to it. A visitor can send any header, so
// each one is used only when the hop that sets it is known: X-Forwarded-For from a private
// address, and CF-Connecting-IP from Cloudflare.
func ClientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	peer, ok := parseIP(host)
	if !ok {
		return ""
	}
	if !peer.IsPrivate() && !peer.IsLoopback() {
		return peer.String()
	}
	forwarded := r.Header.Values("X-Forwarded-For")
	if len(forwarded) == 0 {
		return peer.String()
	}
	last := forwarded[len(forwarded)-1]
	edge, ok := parseIP(last[strings.LastIndex(last, ",")+1:])
	if !ok {
		return peer.String()
	}
	if !isCloudflare(edge) {
		return edge.String()
	}
	if visitor, ok := parseIP(r.Header.Get("CF-Connecting-IP")); ok {
		return visitor.String()
	}
	return edge.String()
}

func parseIP(s string) (netip.Addr, bool) {
	ip, err := netip.ParseAddr(strings.TrimSpace(s))
	return ip.Unmap().WithZone(""), err == nil
}

func isCloudflare(ip netip.Addr) bool {
	for _, prefix := range cloudflareRanges {
		if prefix.Contains(ip) {
			return true
		}
	}
	return false
}

// KeyByClientIP makes a request limit count each visitor's address.
func KeyByClientIP(r *http.Request) (string, error) {
	return httprate.CanonicalizeIP(ClientIP(r)), nil
}

// IpAddressMiddleware saves the visitor's address in the context. Private addresses, as in
// local development, are left out because they have no location.
func IpAddressMiddleware() HTTPMiddlewareFunc {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ip, ok := parseIP(ClientIP(r))
			if !ok || ip.IsPrivate() || ip.IsLoopback() {
				next.ServeHTTP(w, r)
				return
			}
			ctx := r.Context()
			logger.SetAttrs(ctx, slog.String("ip", ip.String()))
			next.ServeHTTP(w, r.WithContext(contextstore.SetContextIPAddress(ctx, ip.String())))
		})
	}
}
