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
	Core    Store
	HTTP    *http.Client
	Generic func(word string) bool
	Now     func() time.Time
	Log     *zap.Logger

	SearchTimeout time.Duration
	PageTimeout   time.Duration
	MissingTTL    time.Duration
	FoundTTL      time.Duration

	Resolve      func(ctx context.Context, host string) ([]net.IP, error)
	AllowAddress func(ip net.IP) bool

	clientOnce sync.Once
	client     *http.Client

	mu      sync.Mutex
	flights map[string]*flight
}

const (
	defaultSearchTimeout = 110 * time.Second
	defaultPageTimeout   = 10 * time.Second
	defaultMissingTTL    = 24 * time.Hour
	defaultFoundTTL      = 180 * 24 * time.Hour
	productsPerRequest   = 3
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
	key     string
	query   Query
	flight  *flight
	seen    []candidate
	retried bool
}

func (f *Finder) searchTimeout() time.Duration {
	return durationOr(f.SearchTimeout, defaultSearchTimeout)
}

func (f *Finder) pageTimeout() time.Duration {
	return durationOr(f.PageTimeout, defaultPageTimeout)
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
	var wg sync.WaitGroup
	misses := f.answerFromCache(ctx, jobs)
	for start := 0; start < len(misses); start += productsPerRequest {
		batch := misses[start:min(start+productsPerRequest, len(misses))]
		wg.Go(func() { f.discover(ctx, batch) })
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
		case stored && f.fresh(row):
			f.finish(j, row, !row.Missing, nil)
		default:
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

func (f *Finder) discover(ctx context.Context, batch []job) {
	if missed := f.attempt(ctx, batch, len(batch) > 1); len(missed) > 0 {
		f.attempt(ctx, missed, false)
	}
}

func (f *Finder) attempt(ctx context.Context, batch []job, again bool) []job {
	queries := make([]Query, len(batch))
	for i, j := range batch {
		queries[i] = j.query
	}
	answers, err := f.ask(ctx, queries)
	if err != nil {
		f.logger().Warn("поиск продуктов бренда не удался", zap.Int("products", len(batch)), zap.Error(err))
		if again && ctx.Err() == nil {
			return batch
		}
		for _, j := range batch {
			f.finish(j, models.BrandFood{}, false, err)
		}
		return nil
	}
	done := make([]bool, len(batch))
	var wg sync.WaitGroup
	for i := range batch {
		wg.Go(func() { done[i] = f.conclude(ctx, &batch[i], answers[i], again) })
	}
	wg.Wait()
	var missed []job
	for i, j := range batch {
		if !done[i] {
			missed = append(missed, j)
		}
	}
	return missed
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

func (f *Finder) conclude(ctx context.Context, j *job, answer productPages, again bool) bool {
	if !answer.Answered {
		if !again {
			f.finish(*j, models.BrandFood{}, false, ErrNoAnswer)
		}
		return !again
	}
	j.seen = gathered(j.seen, screenAll(answer.Claims))
	f.confirm(ctx, j.query, j.seen)
	unreachable := slices.ContainsFunc(j.seen, func(c candidate) bool { return c.Unreachable })
	food, ok, contested := settle(j.key, j.query, j.seen, f.now())
	fetched := len(group(j.seen).fetched())
	f.logger().Info("продукт бренда",
		zap.String("key", j.key), zap.Int("claimed", len(answer.Claims)), zap.Int("checked", len(j.seen)), zap.Int("fetched", fetched),
		zap.Bool("found", ok), zap.Bool("contested", contested))
	if !ok && (again || contested && !j.retried) {
		j.retried = true
		return false
	}
	if !ok && unreachable {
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
	text, err := f.fetchText(ctx, c.URL)
	if err != nil {
		f.logger().Debug("страница не подтверждена", zap.String("url", c.URL), zap.Error(err))
		c.Unreachable = transientFetch(err)
		return
	}
	c.Fetched = true
	numbers := numbersIn(text)
	c.Confirmed = mentionsBrand(text, q) && printedTogether(numbers, c.Printed)
	c.PackGrams, c.PieceGrams, c.Pieces = printedWeights(*c, numbers)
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
