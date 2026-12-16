package brand

import (
	"context"
	"net"
	"strings"
	"testing"
)

func TestPublicAddressPolicy(t *testing.T) {
	for address, want := range map[string]bool{
		"93.184.216.34":        true,
		"8.8.8.8":              true,
		"2606:4700:4700::1111": true,
		"127.0.0.1":            false,
		"10.1.2.3":             false,
		"172.16.5.5":           false,
		"192.168.1.20":         false,
		"169.254.169.254":      false,
		"100.64.0.1":           false,
		"0.0.0.0":              false,
		"224.0.0.1":            false,
		"198.18.0.7":           false,
		"::1":                  false,
		"fd00::1":              false,
		"fe80::1":              false,
		"::ffff:10.0.0.1":      false,
		"64:ff9b::a00:1":       false,
	} {
		if got := publicAddress(net.ParseIP(address)); got != want {
			t.Errorf("%s: public=%v, want %v", address, got, want)
		}
	}
}

func TestPrivateAddressBehindAHostnameIsNeverFetched(t *testing.T) {
	w := newWorld(t, answering(replyWith([]pageClaim{goodClaim("http://intranet.test/p")})))
	w.site.serveHTML("intranet.test/p", zorvexPage())
	w.finder.Resolve = func(_ context.Context, host string) ([]net.IP, error) {
		return []net.IP{net.ParseIP("10.0.0.5")}, nil
	}
	if food, ok, err := w.finder.Find(context.Background(), zorvexQuery()); ok || err != nil || !food.Missing {
		t.Fatalf("food=%+v ok=%v err=%v", food, ok, err)
	}
	if w.site.totalHits() != 0 {
		t.Fatal("a private address was requested")
	}
}

func TestOneHostnameWithAPrivateAndAPublicAddressIsRefused(t *testing.T) {
	w := newWorld(t, answering(replyWith([]pageClaim{goodClaim("http://" + siteA + "/p")})))
	w.site.serveHTML(siteA+"/p", zorvexPage())
	w.finder.Resolve = func(_ context.Context, host string) ([]net.IP, error) {
		return []net.IP{net.ParseIP(publicAddressForTests), net.ParseIP("192.168.0.9")}, nil
	}
	if _, ok, err := w.finder.Find(context.Background(), zorvexQuery()); ok || err != nil || w.site.totalHits() != 0 {
		t.Fatalf("ok=%v err=%v hits=%d", ok, err, w.site.totalHits())
	}
}

func TestLoopbackAddressIsRefusedByDefault(t *testing.T) {
	w := newWorld(t, nil)
	loopback := w.site.URL + "/p"
	w.finder.LLM = answering(replyWith([]pageClaim{goodClaim(loopback)}))
	w.site.serveHTML(strings.TrimPrefix(loopback, "http://"), zorvexPage())
	if _, ok, err := w.finder.Find(context.Background(), zorvexQuery()); ok || err != nil || w.site.totalHits() != 0 {
		t.Fatalf("ok=%v err=%v hits=%d", ok, err, w.site.totalHits())
	}
}

func TestLoopbackAddressIsFetchedWhenTheTestOptionAllowsIt(t *testing.T) {
	w := newWorld(t, nil)
	loopback := w.site.URL + "/p"
	w.finder.LLM = answering(replyWith([]pageClaim{goodClaim(loopback)}))
	w.site.serveHTML(strings.TrimPrefix(loopback, "http://"), zorvexPage())
	w.finder.AllowAddress = func(net.IP) bool { return true }
	food, ok, err := w.finder.Find(context.Background(), zorvexQuery())
	if err != nil || !ok || food.Source != loopback {
		t.Fatalf("food=%+v ok=%v err=%v", food, ok, err)
	}
}

func TestRedirectToAPrivateAddressIsRefused(t *testing.T) {
	w := newWorld(t, answering(replyWith([]pageClaim{goodClaim("http://" + siteA + "/old")})))
	w.site.serveRaw(siteA+"/old", sitePage{status: 302, location: "http://intranet.test/secret"})
	w.site.serveHTML("intranet.test/secret", zorvexPage())
	public := w.finder.Resolve
	w.finder.Resolve = func(ctx context.Context, host string) ([]net.IP, error) {
		if host == "intranet.test" {
			return []net.IP{net.ParseIP("10.0.0.5")}, nil
		}
		return public(ctx, host)
	}
	if _, ok, err := w.finder.Find(context.Background(), zorvexQuery()); ok || err != nil {
		t.Fatalf("ok=%v err=%v", ok, err)
	}
	if w.site.hitsOn(siteA+"/old") != 1 || w.site.hitsOn("intranet.test/secret") != 0 {
		t.Fatalf("old=%d secret=%d", w.site.hitsOn(siteA+"/old"), w.site.hitsOn("intranet.test/secret"))
	}
}

func TestRedirectToAnotherSchemeIsRefused(t *testing.T) {
	w := newWorld(t, answering(replyWith([]pageClaim{goodClaim("http://" + siteA + "/old")})))
	w.site.serveRaw(siteA+"/old", sitePage{status: 302, location: "file:///etc/passwd"})
	if _, ok, err := w.finder.Find(context.Background(), zorvexQuery()); ok || err != nil {
		t.Fatalf("ok=%v err=%v", ok, err)
	}
}

func TestPageRequestsCarryNoCookiesAndNoBrowserIdentity(t *testing.T) {
	w := newWorld(t, answering(replyWith([]pageClaim{goodClaim("http://" + siteA + "/p")})))
	w.site.serveHTML(siteA+"/p", zorvexPage())
	if _, ok, err := w.finder.Find(context.Background(), zorvexQuery()); !ok || err != nil {
		t.Fatalf("ok=%v err=%v", ok, err)
	}
	seen := w.site.lastHeaders()
	if seen.Get("Cookie") != "" || strings.Contains(seen.Get("User-Agent"), "Mozilla") || seen.Get("User-Agent") == "" {
		t.Fatalf("headers: %v", seen)
	}
}
