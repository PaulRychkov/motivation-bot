package brand

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/url"
	"slices"
	"time"

	"golang.org/x/net/proxy"
)

var proxyProbe = &url.URL{Scheme: "https", Host: "example.com"}

type loaded struct {
	page page
	err  error
}

func (f *Finder) pageRoutes() []*http.Client {
	f.routesOnce.Do(func() {
		if f.HTTP != nil {
			f.routes = append(f.routes, pageClient(f.HTTP))
		} else {
			f.routes = append(f.routes, pageClient(f.guardedClient()))
		}
		detour := f.Detour
		if detour == nil && f.HTTP == nil {
			detour = f.proxiedClient()
		}
		if detour != nil {
			f.routes = append(f.routes, pageClient(detour))
		}
	})
	return f.routes
}

func pageClient(base *http.Client) *http.Client {
	client := *base
	client.Jar = nil
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &client
}

func (f *Finder) proxiedClient() *http.Client {
	address, err := http.ProxyFromEnvironment(&http.Request{URL: proxyProbe})
	if err != nil || address == nil {
		return nil
	}
	dialer, err := proxy.FromURL(address, &net.Dialer{Timeout: dialTimeout})
	if err != nil {
		return nil
	}
	through, ok := dialer.(proxy.ContextDialer)
	if !ok {
		return nil
	}
	return &http.Client{Transport: &http.Transport{
		DialContext: func(ctx context.Context, network, target string) (net.Conn, error) {
			return f.dialChecked(ctx, through, network, target)
		},
		TLSHandshakeTimeout: handshakeTimeout,
		MaxIdleConnsPerHost: 2,
		IdleConnTimeout:     30 * time.Second,
	}}
}

func (f *Finder) dialChecked(ctx context.Context, through proxy.ContextDialer, network, target string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(target)
	if err != nil {
		return nil, ErrPrivateAddress
	}
	addresses, err := f.checkedAddresses(ctx, host)
	if err != nil {
		return nil, err
	}
	slices.SortStableFunc(addresses, func(a, b net.IP) int { return len(b.To4()) - len(a.To4()) })
	var failures []error
	for _, ip := range addresses {
		conn, err := through.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
		if err == nil {
			return conn, nil
		}
		failures = append(failures, err)
	}
	return nil, errors.Join(failures...)
}

func overRoutes(routes []*http.Client, headStart time.Duration, load func(*http.Client) (page, error)) (page, error) {
	results := make(chan loaded, len(routes))
	started, finished := 0, 0
	start := func() {
		client := routes[started]
		started++
		go func() {
			p, err := load(client)
			results <- loaded{page: p, err: err}
		}()
	}
	start()
	late := time.NewTimer(headStart)
	defer late.Stop()
	var failure error
	var failures []error
	for finished < len(routes) {
		select {
		case got := <-results:
			if got.err == nil {
				return got.page, nil
			}
			finished++
			failures = append(failures, got.err)
			if failure == nil || transientFetch(failure) {
				failure = got.err
			}
		case <-late.C:
		}
		if started < len(routes) {
			start()
		}
	}
	return page{}, bothRoutes{deciding: failure, all: failures}
}

type bothRoutes struct {
	deciding error
	all      []error
}

func (r bothRoutes) Error() string { return errors.Join(r.all...).Error() }

func (r bothRoutes) Unwrap() error { return r.deciding }
