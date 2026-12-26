package brand

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func routeTo(t *testing.T, handler http.HandlerFunc) (*http.Client, *atomic.Int32) {
	t.Helper()
	hits := &atomic.Int32{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		handler(w, r)
	}))
	t.Cleanup(server.Close)
	return (&siteServer{Server: server}).client(), hits
}

func fullPage(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write([]byte(zorvexPage()))
}

func cutPage(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write([]byte("<html><body>" + strings.Repeat("x", 16000)))
	w.(http.Flusher).Flush()
	<-r.Context().Done()
}

func refusedPage(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusForbidden) }

func twoRoutes(t *testing.T, direct, detour *http.Client) *Finder {
	t.Helper()
	w := newWorld(t, nil)
	w.finder.HTTP, w.finder.Detour, w.finder.HeadStart, w.finder.PageTimeout = direct, detour, 50*time.Millisecond, 3*time.Second
	return w.finder
}

func TestAPageCutOffOnTheWayIsReadByTheOtherRoute(t *testing.T) {
	direct, _ := routeTo(t, cutPage)
	detour, _ := routeTo(t, fullPage)
	began := time.Now()
	got, err := twoRoutes(t, direct, detour).fetchPage(context.Background(), "http://"+siteA+"/p")
	if err != nil || !strings.Contains(got.text, "452") {
		t.Fatalf("err=%v text=%q", err, got.text)
	}
	if spent := time.Since(began); spent > 2*time.Second {
		t.Fatalf("the cut page held the answer for %v", spent)
	}
}

func TestAPageRefusedToOneRouteIsReadByTheOther(t *testing.T) {
	direct, _ := routeTo(t, refusedPage)
	detour, _ := routeTo(t, fullPage)
	if got, err := twoRoutes(t, direct, detour).fetchPage(context.Background(), "http://"+siteA+"/p"); err != nil || !strings.Contains(got.text, "452") {
		t.Fatalf("err=%v text=%q", err, got.text)
	}
}

func TestAPageThatOpensAtOnceIsNotAskedTwice(t *testing.T) {
	direct, _ := routeTo(t, fullPage)
	detour, hits := routeTo(t, fullPage)
	finder := twoRoutes(t, direct, detour)
	finder.HeadStart = time.Second
	if _, err := finder.fetchPage(context.Background(), "http://"+siteA+"/p"); err != nil || hits.Load() != 0 {
		t.Fatalf("err=%v detour hits=%d", err, hits.Load())
	}
}

func TestAPageRefusedToBothRoutesKeepsTheAnswerOfTheSite(t *testing.T) {
	direct, _ := routeTo(t, refusedPage)
	detour, _ := routeTo(t, cutPage)
	finder := twoRoutes(t, direct, detour)
	finder.PageTimeout = 300 * time.Millisecond
	if _, err := finder.fetchPage(context.Background(), "http://"+siteA+"/p"); !errors.Is(err, errPageRefused) {
		t.Fatalf("err=%v", err)
	}
}

type recordingDialer struct{ asked []string }

func (d *recordingDialer) DialContext(_ context.Context, _, address string) (net.Conn, error) {
	d.asked = append(d.asked, address)
	return nil, errors.New("no network in tests")
}

func TestTheProxyIsGivenOnlyCheckedAddresses(t *testing.T) {
	for host, want := range map[string]string{
		"open.test":     publicAddressForTests + ":443,[2606:4700:4700::1111]:443",
		"intranet.test": "",
	} {
		finder := &Finder{Resolve: func(_ context.Context, host string) ([]net.IP, error) {
			if host == "intranet.test" {
				return []net.IP{net.ParseIP("172.17.0.1")}, nil
			}
			return []net.IP{net.ParseIP("2606:4700:4700::1111"), net.ParseIP(publicAddressForTests)}, nil
		}}
		dialer := &recordingDialer{}
		if _, err := finder.dialChecked(context.Background(), dialer, "tcp", host+":443"); err == nil {
			t.Fatalf("%s: no error", host)
		}
		if got := strings.Join(dialer.asked, ","); got != want {
			t.Errorf("%s: dialled %q, want %q", host, got, want)
		}
	}
}
