package brand

import (
	"context"
	"errors"
	"net"
	"net/http"
	"slices"
	"sync"
	"time"

	"go.uber.org/zap"

	"github.com/PaulRychkov/motivation-bot/internal/agent/openrouter"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

type Chatter interface {
	Chat(ctx context.Context, in openrouter.ChatRequest) (openrouter.Message, error)
}

type Store interface {
	BrandFood(ctx context.Context, key string) (models.BrandFood, bool, error)
	SaveBrandFood(ctx context.Context, in models.BrandFood) error
}

type Found struct {
	Food models.BrandFood
	OK   bool
	Err  error
}

type Finder struct {
	LLM     Chatter
	Model   string
	Weigher string
	Core    Store
	HTTP    *http.Client
	Detour  *http.Client
	Generic func(word string) bool
	Now     func() time.Time
	Log     *zap.Logger

	SearchTimeout time.Duration
	PageTimeout   time.Duration
	HeadStart     time.Duration
	MissingTTL    time.Duration
	FoundTTL      time.Duration

	Resolve      func(ctx context.Context, host string) ([]net.IP, error)
	AllowAddress func(ip net.IP) bool

	routesOnce sync.Once
	routes     []*http.Client

	mu      sync.Mutex
	flights map[string]*flight
	makers  map[string]*makerSite
}

const (
	defaultSearchTimeout = 45 * time.Second
	defaultPageTimeout   = 12 * time.Second
	defaultHeadStart     = 2 * time.Second
	defaultMissingTTL    = 7 * 24 * time.Hour
	defaultFoundTTL      = 180 * 24 * time.Hour
	searchesInParallel   = 6
	pagesInParallel      = 4
	searchAttempts       = 2
	storeMargin          = 10 * time.Second
)

var (
	errUnfinished       = errors.New("поиск не завершён")
	errPagesUnreachable = errors.New("страницы продукта не открылись")
)

type flight struct {
	once   sync.Once
	done   chan struct{}
	result Found
}

type job struct {
	key    string
	query  Query
	flight *flight
	maker  []claim
	seen   []candidate
	heard  bool
	kept   *models.BrandFood
}

func (f *Finder) searchTimeout() time.Duration {
	return durationOr(f.SearchTimeout, defaultSearchTimeout)
}

func (f *Finder) pageTimeout() time.Duration {
	return durationOr(f.PageTimeout, defaultPageTimeout)
}

func (f *Finder) routeHeadStart() time.Duration {
	return durationOr(f.HeadStart, defaultHeadStart)
}

func (f *Finder) missingTTL() time.Duration {
	return durationOr(f.MissingTTL, defaultMissingTTL)
}

func (f *Finder) foundTTL() time.Duration {
	return durationOr(f.FoundTTL, defaultFoundTTL)
}

func durationOr(set, fallback time.Duration) time.Duration {
	if set > 0 {
		return set
	}
	return fallback
}

func (f *Finder) now() time.Time {
	if f.Now != nil {
		return f.Now()
	}
	return time.Now()
}

func (f *Finder) logger() *zap.Logger {
	if f.Log != nil {
		return f.Log
	}
	return zap.NewNop()
}

func (f *Finder) workTimeout() time.Duration {
	return searchAttempts*(f.searchTimeout()+f.pageTimeout()) + storeMargin
}

func (f *Finder) Find(ctx context.Context, q Query) (models.BrandFood, bool, error) {
	found := f.FindAll(ctx, []Query{q})[0]
	return found.Food, found.OK, found.Err
}

func (f *Finder) FindAll(ctx context.Context, queries []Query) []Found {
	out := make([]Found, len(queries))
	waits := make([]*flight, len(queries))
	shared := map[string]*flight{}
	var owned []job
	fresh := map[string]bool{}
	for _, q := range queries {
		if q.Fresh {
			fresh[q.Key()] = true
		}
	}
	for i, q := range queries {
		if err := f.Allowed(q); err != nil {
			out[i].Err = err
			continue
		}
		key := q.Key()
		current, known := shared[key]
		if !known {
			var mine bool
			current, mine = f.enter(key)
			shared[key] = current
			if mine {
				q.Fresh = fresh[key]
				owned = append(owned, job{key: key, query: q, flight: current})
			}
		}
		waits[i] = current
	}
	if len(owned) > 0 {
		go f.resolve(context.WithoutCancel(ctx), owned)
	}
	for i, current := range waits {
		if current != nil {
			out[i] = current.wait(ctx)
			if out[i].OK {
				out[i].Food = servedAs(out[i].Food, queries[i])
			}
		}
	}
	f.addPieces(ctx, queries, out)
	return out
}

func (f *Finder) enter(key string) (*flight, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if existing, ok := f.flights[key]; ok {
		return existing, false
	}
	if f.flights == nil {
		f.flights = map[string]*flight{}
	}
	created := &flight{done: make(chan struct{})}
	f.flights[key] = created
	return created, true
}

func (fl *flight) wait(ctx context.Context) Found {
	select {
	case <-fl.done:
		return fl.result
	case <-ctx.Done():
		return Found{Err: ctx.Err()}
	}
}

func (f *Finder) finish(j job, food models.BrandFood, ok bool, err error) {
	if !ok && j.kept != nil {
		food, ok, err = *j.kept, true, nil
	}
	j.flight.once.Do(func() {
		j.flight.result = Found{Food: food, OK: ok, Err: err}
		f.mu.Lock()
		delete(f.flights, j.key)
		f.mu.Unlock()
		close(j.flight.done)
	})
}

func (f *Finder) resolve(ctx context.Context, jobs []job) {
	ctx, cancel := context.WithTimeout(ctx, f.workTimeout())
	defer cancel()
	defer func() {
		for _, j := range jobs {
			f.finish(j, models.BrandFood{}, false, errUnfinished)
		}
	}()
	slots := make(chan struct{}, searchesInParallel)
	var wg sync.WaitGroup
	for _, j := range f.answerFromCache(ctx, jobs) {
		wg.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			f.discover(ctx, j)
		})
	}
	wg.Wait()
}

func (f *Finder) answerFromCache(ctx context.Context, jobs []job) []job {
	var misses []job
	for _, j := range jobs {
		if f.Core == nil {
			misses = append(misses, j)
			continue
		}
		row, stored, err := f.Core.BrandFood(ctx, j.key)
		switch {
		case err != nil:
			f.finish(j, models.BrandFood{}, false, err)
		case stored && !j.query.Fresh && f.fresh(row):
			f.finish(j, row, !row.Missing, nil)
		default:
			if stored && !row.Missing {
				j.kept = &row
			}
			misses = append(misses, j)
		}
	}
	return misses
}

func (f *Finder) fresh(row models.BrandFood) bool {
	ttl := f.foundTTL()
	if row.Missing {
		ttl = f.missingTTL()
	}
	return f.now().Sub(row.FoundAt) < ttl
}

func (f *Finder) discover(ctx context.Context, j job) {
	ctx, cancel := context.WithTimeout(ctx, f.searchTimeout()+f.pageTimeout())
	defer cancel()
	var printed []claim
	var wg sync.WaitGroup
	wg.Go(func() { printed = f.makerClaims(ctx, j.query) })
	answer, err := f.ask(ctx, j.query)
	wg.Wait()
	j.maker, j.heard = printed, len(printed) > 0
	for left := searchAttempts - 1; !f.attempt(ctx, &j, answer, err, left == 0 || ctx.Err() != nil); left-- {
		answer, err = f.ask(ctx, j.query)
	}
}

func (f *Finder) attempt(ctx context.Context, j *job, answer []claim, err error, last bool) bool {
	if err != nil {
		f.logger().Warn("поиск продукта бренда не удался", zap.String("key", j.key), zap.Error(err))
		if !last && worthRepeating(err) {
			return false
		}
		if j.heard {
			return f.conclude(ctx, j, nil, err, true)
		}
		f.finish(*j, models.BrandFood{}, false, err)
		return true
	}
	j.heard = true
	return f.conclude(ctx, j, answer, nil, last)
}

func worthRepeating(err error) bool {
	return errors.Is(err, errUnreadable) || errors.Is(err, errEmptyAnswer)
}

func turnedAway(err error) bool {
	var refused *openrouter.HTTPError
	return errors.As(err, &refused)
}

func gathered(seen, fresh []candidate) []candidate {
	out := slices.Clone(seen)
	for _, c := range fresh {
		if !slices.ContainsFunc(out, func(known candidate) bool { return known.URL == c.URL }) {
			out = append(out, c)
		}
	}
	return out
}

func (f *Finder) conclude(ctx context.Context, j *job, claims []claim, unasked error, last bool) bool {
	j.seen = gathered(gathered(j.seen, screenAll(j.maker)), screenAll(claims))
	f.confirm(ctx, j.query, j.seen)
	unreachable := slices.ContainsFunc(j.seen, func(c candidate) bool { return c.Unreachable })
	food, ok, contested := settle(j.key, j.query, j.seen, f.now())
	fetched := len(group(j.seen).fetched())
	f.logger().Info("продукт бренда",
		zap.String("key", j.key), zap.Int("claimed", len(claims)), zap.Int("checked", len(j.seen)), zap.Int("fetched", fetched),
		zap.Bool("found", ok), zap.Bool("contested", contested))
	if !ok && !last {
		return false
	}
	if !ok && turnedAway(unasked) {
		f.finish(*j, models.BrandFood{}, false, unasked)
		return true
	}
	if !ok && (unreachable || j.kept != nil) {
		f.finish(*j, models.BrandFood{}, false, errPagesUnreachable)
		return true
	}
	f.remember(ctx, food)
	f.finish(*j, food, ok, nil)
	return true
}

func (f *Finder) remember(ctx context.Context, food models.BrandFood) {
	if f.Core == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), storeMargin)
	defer cancel()
	if err := f.Core.SaveBrandFood(ctx, food); err != nil {
		f.logger().Warn("не удалось запомнить продукт бренда", zap.String("key", food.Key), zap.Error(err))
	}
}

func (f *Finder) confirm(ctx context.Context, q Query, candidates []candidate) {
	slots := make(chan struct{}, pagesInParallel)
	var wg sync.WaitGroup
	for i := range candidates {
		if candidates[i].Checked {
			continue
		}
		wg.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			f.check(ctx, q, &candidates[i])
		})
	}
	wg.Wait()
}

func (f *Finder) check(ctx context.Context, q Query, c *candidate) {
	c.Checked = true
	found, err := f.fetchPage(ctx, c.URL)
	if err != nil {
		f.logger().Debug("страница не подтверждена", zap.String("url", c.URL), zap.Error(err))
		c.Unreachable = transientFetch(err)
		return
	}
	c.Fetched = true
	numbers := numbersIn(found.text)
	c.Named = found.about(q, c.URL)
	if whole, ok := hundredColumn(numbers, c.Printed); ok {
		c.Printed, c.Per100 = whole, whole.nutrition()
	}
	c.Confirmed = c.Named && printedTogether(numbers, c.Printed)
	c.PackGrams, c.PieceGrams, c.Pieces = printedWeights(*c, numbers)
	if c.Pieces > 1 && !countsPieces(c.Quote+" "+found.text, c.Pieces) {
		c.Pieces = 0
	}
	c.PieceGrams, c.Pieces = boundWeights(c.weighingText(found.text, numbers), c.PackGrams, c.PieceGrams, c.Pieces)
	if c.onePiece() == 0 {
		c.PieceGrams = pieceOfBoxes(found.text)
	}
}

func (c candidate) weighingText(pageText string, pageNumbers []foundNumber) string {
	printed := func(grams float64) bool { return grams > 0 && hasNumber(pageNumbers, grams) }
	if printed(c.PackGrams) || printed(c.PieceGrams) {
		return pageText
	}
	return c.Quote
}

func printedWeights(c candidate, pageNumbers []foundNumber) (pack, piece, pieces float64) {
	printed := append(numbersIn(c.Quote), pageNumbers...)
	keep := func(claimed float64) float64 {
		if claimed > 0 && hasNumber(printed, claimed) {
			return claimed
		}
		return 0
	}
	return keep(c.PackGrams), keep(c.PieceGrams), keep(c.Pieces)
}
