package brand

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/PaulRychkov/motivation-bot/internal/agent/coreclient"
	"github.com/PaulRychkov/motivation-bot/internal/agent/openrouter"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

var (
	_ Chatter = (*openrouter.Client)(nil)
	_ Store   = (*coreclient.Client)(nil)
)

const (
	publicAddressForTests = "93.184.216.34"
	siteA                 = "shop-a.test"
	siteB                 = "shop-b.test"
	siteC                 = "shop-c.test"
)

var genericStems = []string{"кур", "ножк", "каш", "сок", "гречк", "салат", "огурц", "хлеб", "яблок", "съел", "суп"}

func genericForTests(word string) bool {
	for _, stem := range genericStems {
		if strings.HasPrefix(word, stem) {
			return true
		}
	}
	return false
}

type clock struct {
	mu  sync.Mutex
	now time.Time
}

func newClock() *clock {
	return &clock{now: time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)}
}

func (c *clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *clock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

type fakeLLM struct {
	mu       sync.Mutex
	requests []openrouter.ChatRequest
	answer   func(req openrouter.ChatRequest, call int) (string, error)
	delay    time.Duration
}

func (l *fakeLLM) Chat(ctx context.Context, req openrouter.ChatRequest) (openrouter.Message, error) {
	l.mu.Lock()
	l.requests = append(l.requests, req)
	call := len(l.requests)
	l.mu.Unlock()
	if l.delay > 0 {
		select {
		case <-time.After(l.delay):
		case <-ctx.Done():
			return openrouter.Message{}, ctx.Err()
		}
	}
	text, err := l.answer(req, call)
	if err != nil {
		return openrouter.Message{}, err
	}
	return openrouter.Message{Role: "assistant", Content: text}, nil
}

func (l *fakeLLM) calls() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.requests)
}

func (l *fakeLLM) request(i int) openrouter.ChatRequest {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.requests[i]
}

func answering(text string) *fakeLLM {
	return &fakeLLM{answer: func(openrouter.ChatRequest, int) (string, error) { return text, nil }}
}

func failing(err error) *fakeLLM {
	return &fakeLLM{answer: func(openrouter.ChatRequest, int) (string, error) { return "", err }}
}

type fakeStore struct {
	mu      sync.Mutex
	rows    map[string]models.BrandFood
	reads   int
	saves   int
	readErr error
	saveErr error
}

func newFakeStore() *fakeStore {
	return &fakeStore{rows: map[string]models.BrandFood{}}
}

func (s *fakeStore) BrandFood(_ context.Context, key string) (models.BrandFood, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reads++
	if s.readErr != nil {
		return models.BrandFood{}, false, s.readErr
	}
	row, ok := s.rows[key]
	return row, ok, nil
}

func (s *fakeStore) SaveBrandFood(_ context.Context, in models.BrandFood) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.saves++
	if s.saveErr != nil {
		return s.saveErr
	}
	s.rows[in.Key] = in
	return nil
}

func (s *fakeStore) row(key string) (models.BrandFood, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	row, ok := s.rows[key]
	return row, ok
}

func (s *fakeStore) touched() (reads, saves int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.reads, s.saves
}

type sitePage struct {
	status      int
	contentType string
	body        string
	raw         []byte
	location    string
}

type siteServer struct {
	*httptest.Server
	mu      sync.Mutex
	pages   map[string]sitePage
	hits    map[string]int
	headers http.Header
}

func newSiteServer(t *testing.T) *siteServer {
	t.Helper()
	s := &siteServer{pages: map[string]sitePage{}, hits: map[string]int{}}
	s.Server = httptest.NewServer(http.HandlerFunc(s.serve))
	t.Cleanup(s.Close)
	return s
}

func (s *siteServer) serve(w http.ResponseWriter, r *http.Request) {
	key := r.Host + r.URL.Path
	s.mu.Lock()
	s.hits[key]++
	s.headers = r.Header.Clone()
	page, ok := s.pages[key]
	s.mu.Unlock()
	if !ok {
		http.NotFound(w, r)
		return
	}
	if page.contentType == "" {
		page.contentType = "text/html; charset=utf-8"
	}
	w.Header().Set("Content-Type", page.contentType)
	if page.location != "" {
		w.Header().Set("Location", page.location)
	}
	if page.status == 0 {
		page.status = http.StatusOK
	}
	w.WriteHeader(page.status)
	if page.raw != nil {
		_, _ = w.Write(page.raw)
		return
	}
	_, _ = w.Write([]byte(page.body))
}

func (s *siteServer) serveHTML(hostAndPath, body string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pages[hostAndPath] = sitePage{body: body}
}

func (s *siteServer) serveStatus(hostAndPath string, status int, body string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pages[hostAndPath] = sitePage{status: status, body: body}
}

func (s *siteServer) serveRaw(hostAndPath string, page sitePage) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pages[hostAndPath] = page
}

func (s *siteServer) hitsOn(hostAndPath string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.hits[hostAndPath]
}

func (s *siteServer) totalHits() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	total := 0
	for _, n := range s.hits {
		total += n
	}
	return total
}

func (s *siteServer) client() *http.Client {
	address := s.Listener.Addr().String()
	dialer := &net.Dialer{}
	return &http.Client{Transport: &http.Transport{
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return dialer.DialContext(ctx, network, address)
		},
	}}
}

type world struct {
	llm    *fakeLLM
	store  *fakeStore
	site   *siteServer
	clock  *clock
	finder *Finder
}

func newWorld(t *testing.T, llm *fakeLLM) *world {
	t.Helper()
	w := &world{llm: llm, store: newFakeStore(), site: newSiteServer(t), clock: newClock()}
	w.finder = &Finder{
		LLM:     llm,
		Model:   "test/search-model",
		Core:    w.store,
		HTTP:    w.site.client(),
		Generic: genericForTests,
		Now:     w.clock.Now,
		Resolve: func(_ context.Context, host string) ([]net.IP, error) {
			return []net.IP{net.ParseIP(publicAddressForTests)}, nil
		},
	}
	return w
}

func zorvexQuery() Query {
	return Query{Brand: "Zorvex", Said: "зорвекс", Product: "сухарики лосось сыр", Message: "съел сухарики зорвекс лосось сыр"}
}

type pageClaim map[string]any

func goodClaim(address string) pageClaim {
	return pageClaim{
		"url":          address,
		"title":        "Zorvex сухарики лосось и сыр",
		"same_product": true,
		"variant":      false,
		"kcal":         452,
		"protein":      12.5,
		"fat":          20,
		"carbs":        55,
		"fiber":        3,
		"per_g":        100,
		"quote":        "Пищевая ценность на 100 г: белки 12,5 г, жиры 20 г, углеводы 55 г, энергетическая ценность 452 ккал",
	}
}

func (c pageClaim) with(field string, value any) pageClaim {
	out := pageClaim{}
	for k, v := range c {
		out[k] = v
	}
	out[field] = value
	return out
}

func nutritionHTML(base, kcal, protein, fat, carbs string) string {
	return `<html><head><title>Zorvex</title><script>var counter = 1;</script></head><body><h1>Zorvex сухарики лосось и сыр</h1>` +
		`<p>Пищевая ценность на ` + base + ` г</p><table><tr><td>Белки</td><td>` + protein + ` г</td></tr>` +
		`<tr><td>Жиры</td><td>` + fat + ` г</td></tr><tr><td>Углеводы</td><td>` + carbs + ` г</td></tr>` +
		`<tr><td>Энергетическая ценность</td><td>` + kcal + ` ккал</td></tr></table></body></html>`
}

func zorvexPage() string {
	return nutritionHTML("100", "452", "12,5", "20", "55")
}

func replyWith(products ...[]pageClaim) string {
	type entry struct {
		N     int         `json:"n"`
		Pages []pageClaim `json:"pages"`
	}
	entries := make([]entry, len(products))
	for i, pages := range products {
		if pages == nil {
			pages = []pageClaim{}
		}
		entries[i] = entry{N: i + 1, Pages: pages}
	}
	raw, err := json.Marshal(map[string]any{"products": entries})
	if err != nil {
		panic(err)
	}
	return string(raw)
}

var numberedLine = regexp.MustCompile(`(?m)^\d+\. как написал пользователь:`)

func productCount(req openrouter.ChatRequest) int {
	return len(numberedLine.FindAllString(req.Messages[len(req.Messages)-1].Content, -1))
}

func emptyForEveryProduct(req openrouter.ChatRequest, _ int) (string, error) {
	return replyWith(make([][]pageClaim, productCount(req))...), nil
}

var errGatewayDown = errors.New("gateway is down")

func (s *siteServer) lastHeaders() http.Header {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.headers
}

func modelsBrandFound(key string, kcal float64, c *clock) models.BrandFood {
	return models.BrandFood{Key: key, Brand: "Mellowa", Kcal: kcal, Source: "http://example.test/cached", FoundAt: c.Now()}
}
