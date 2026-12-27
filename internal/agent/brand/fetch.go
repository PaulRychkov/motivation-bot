package brand

import (
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

var (
	errPageRefused      = errors.New("страница не отдана")
	errTooManyRedirects = errors.New("слишком много перенаправлений")
	errNotHTML          = errors.New("страница не текстовая")
	errBadScheme        = errors.New("разрешены только http и https")
)

const (
	pageBytesAtMost   = 2 << 20
	pdfBytesAtMost    = 12 << 20
	redirectsAtMost   = 5
	charsetProbeBytes = 4096
	pageUserAgent     = "nutrition-check/1.0"
	pageAccept        = "text/html,application/xhtml+xml,application/pdf;q=0.9,text/plain;q=0.9"
	pageLanguages     = "ru,en;q=0.8"
)

var metaCharset = regexp.MustCompile(`(?i)<meta[^>]+charset\s*=\s*["']?([\w-]+)`)

func (f *Finder) fetchPage(ctx context.Context, address string) (page, error) {
	ctx, cancel := context.WithTimeout(ctx, f.pageTimeout())
	defer cancel()
	return overRoutes(f.pageRoutes(), f.routeHeadStart(), func(client *http.Client) (page, error) {
		return f.fetchOver(ctx, client, address)
	})
}

func (f *Finder) fetchOver(ctx context.Context, client *http.Client, address string) (page, error) {
	current, err := url.Parse(address)
	if err != nil {
		return page{}, err
	}
	for hop := 0; hop <= redirectsAtMost; hop++ {
		resp, err := f.get(ctx, client, current)
		if err != nil {
			return page{}, err
		}
		if next, redirected := redirectTarget(resp, current); redirected {
			_ = resp.Body.Close()
			current = next
			continue
		}
		return readPage(resp)
	}
	return page{}, errTooManyRedirects
}

func (f *Finder) get(ctx context.Context, client *http.Client, target *url.URL) (*http.Response, error) {
	if target.Scheme != "http" && target.Scheme != "https" {
		return nil, errBadScheme
	}
	if _, err := f.checkedAddresses(ctx, target.Hostname()); err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", pageUserAgent)
	req.Header.Set("Accept", pageAccept)
	req.Header.Set("Accept-Language", pageLanguages)
	return client.Do(req)
}

func redirectTarget(resp *http.Response, from *url.URL) (*url.URL, bool) {
	switch resp.StatusCode {
	case http.StatusMovedPermanently, http.StatusFound, http.StatusSeeOther, http.StatusTemporaryRedirect, http.StatusPermanentRedirect:
	default:
		return nil, false
	}
	location := resp.Header.Get("Location")
	if location == "" {
		return nil, false
	}
	next, err := from.Parse(location)
	if err != nil {
		return nil, false
	}
	return next, true
}

type pageStatusError struct{ code int }

func (e pageStatusError) Error() string { return fmt.Sprintf("%v: %d", errPageRefused, e.code) }

func (e pageStatusError) Unwrap() error { return errPageRefused }

func transientStatus(code int) bool {
	switch code {
	case http.StatusAccepted, http.StatusRequestTimeout, http.StatusTooEarly, http.StatusTooManyRequests:
		return true
	}
	return code >= http.StatusInternalServerError
}

var definiteFailures = []error{ErrPrivateAddress, errBadScheme, errNotHTML, errTooManyRedirects}

func transientFetch(err error) bool {
	var refused pageStatusError
	if errors.As(err, &refused) {
		return transientStatus(refused.code)
	}
	if slices.ContainsFunc(definiteFailures, func(definite error) bool { return errors.Is(err, definite) }) {
		return false
	}
	var missing *net.DNSError
	return !errors.As(err, &missing) || !missing.IsNotFound
}

func readPage(resp *http.Response) (page, error) {
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return page{}, pageStatusError{code: resp.StatusCode}
	}
	contentType := resp.Header.Get("Content-Type")
	if portable(contentType, resp.Request) {
		text, err := readPDF(resp.Body)
		return page{text: text}, err
	}
	if !textual(contentType) {
		return page{}, errNotHTML
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, pageBytesAtMost))
	if err != nil {
		return page{}, err
	}
	markup := decodePage(body, contentType)
	return page{name: pageName(markup), text: visibleText(markup)}, nil
}

func portable(contentType string, asked *http.Request) bool {
	kind, _, err := mime.ParseMediaType(contentType)
	if err == nil && kind == "application/pdf" {
		return true
	}
	return (err != nil || kind == "application/octet-stream") && asked != nil && strings.HasSuffix(strings.ToLower(asked.URL.Path), ".pdf")
}

func textual(contentType string) bool {
	if contentType == "" {
		return true
	}
	kind, _, err := mime.ParseMediaType(contentType)
	return err == nil && (strings.HasPrefix(kind, "text/") || kind == "application/xhtml+xml")
}

func decodePage(body []byte, contentType string) string {
	if charsetOf(body, contentType) == "windows-1251" {
		return decodeWindows1251(body)
	}
	return strings.ToValidUTF8(string(body), " ")
}

func charsetOf(body []byte, contentType string) string {
	declared := ""
	if _, params, err := mime.ParseMediaType(contentType); err == nil {
		declared = params["charset"]
	}
	if declared == "" {
		probe := body[:min(len(body), charsetProbeBytes)]
		if found := metaCharset.FindSubmatch(probe); found != nil {
			declared = string(found[1])
		}
	}
	switch strings.ToLower(declared) {
	case "windows-1251", "cp1251", "win-1251", "x-cp1251":
		return "windows-1251"
	}
	return ""
}

const (
	cyrillicCapitalA   = 0x410
	windows1251Capital = 0xC0
	windows1251Yo      = 0xA8
	windows1251YoSmall = 0xB8
	cyrillicYo         = 0x401
	cyrillicYoSmall    = 0x451
)

func decodeWindows1251(body []byte) string {
	var b strings.Builder
	b.Grow(len(body) * 2)
	for _, c := range body {
		switch {
		case c < utf8.RuneSelf:
			b.WriteByte(c)
		case c >= windows1251Capital:
			b.WriteRune(rune(cyrillicCapitalA + int(c) - windows1251Capital))
		case c == windows1251Yo:
			b.WriteRune(cyrillicYo)
		case c == windows1251YoSmall:
			b.WriteRune(cyrillicYoSmall)
		default:
			b.WriteByte(' ')
		}
	}
	return b.String()
}

func (f *Finder) Page(ctx context.Context, address string) (title, text string, err error) {
	got, err := f.fetchPage(ctx, address)
	return got.name, got.text, err
}
