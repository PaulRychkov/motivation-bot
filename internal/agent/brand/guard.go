package brand

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"syscall"
	"time"
)

var ErrPrivateAddress = errors.New("адрес страницы ведёт во внутреннюю сеть")

const (
	dialTimeout      = 10 * time.Second
	handshakeTimeout = 10 * time.Second
)

var reservedPrefixes = parsePrefixes(
	"0.0.0.0/8", "100.64.0.0/10", "192.0.0.0/24", "198.18.0.0/15", "240.0.0.0/4",
	"64:ff9b::/96", "2002::/16", "fec0::/10",
)

func parsePrefixes(cidrs ...string) []netip.Prefix {
	out := make([]netip.Prefix, 0, len(cidrs))
	for _, cidr := range cidrs {
		out = append(out, netip.MustParsePrefix(cidr))
	}
	return out
}

func publicAddress(ip net.IP) bool {
	addr, ok := netip.AddrFromSlice(ip)
	if !ok {
		return false
	}
	addr = addr.Unmap()
	if addr.IsLoopback() || addr.IsPrivate() || addr.IsUnspecified() || addr.IsMulticast() || addr.IsLinkLocalUnicast() {
		return false
	}
	for _, prefix := range reservedPrefixes {
		if prefix.Contains(addr) {
			return false
		}
	}
	return true
}

func (f *Finder) addressPolicy() func(net.IP) bool {
	if f.AllowAddress != nil {
		return f.AllowAddress
	}
	return publicAddress
}

func (f *Finder) addressesOf(ctx context.Context, host string) ([]net.IP, error) {
	if ip := net.ParseIP(host); ip != nil {
		return []net.IP{ip}, nil
	}
	if f.Resolve != nil {
		return f.Resolve(ctx, host)
	}
	found, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil {
		return nil, err
	}
	out := make([]net.IP, 0, len(found))
	for _, addr := range found {
		out = append(out, addr.IP)
	}
	return out, nil
}

func (f *Finder) checkedAddresses(ctx context.Context, host string) ([]net.IP, error) {
	addresses, err := f.addressesOf(ctx, host)
	if err != nil {
		return nil, err
	}
	allowed := f.addressPolicy()
	if len(addresses) == 0 || slices.ContainsFunc(addresses, func(ip net.IP) bool { return !allowed(ip) }) {
		return nil, ErrPrivateAddress
	}
	return addresses, nil
}

func (f *Finder) guardedClient() *http.Client {
	allowed := f.addressPolicy()
	dialer := &net.Dialer{
		Timeout: dialTimeout,
		Control: func(_, address string, _ syscall.RawConn) error {
			host, _, err := net.SplitHostPort(address)
			if err != nil {
				return ErrPrivateAddress
			}
			if ip := net.ParseIP(host); ip == nil || !allowed(ip) {
				return ErrPrivateAddress
			}
			return nil
		},
	}
	return &http.Client{Transport: &http.Transport{
		DialContext:         dialer.DialContext,
		TLSHandshakeTimeout: handshakeTimeout,
		MaxIdleConnsPerHost: 2,
		IdleConnTimeout:     30 * time.Second,
	}}
}
