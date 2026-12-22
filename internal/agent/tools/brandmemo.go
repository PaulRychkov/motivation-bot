package tools

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"time"

	"github.com/PaulRychkov/motivation-bot/internal/agent/brand"
	"github.com/PaulRychkov/motivation-bot/internal/portion"
)

const lateLookup = 15 * time.Second

type searched struct {
	query brand.Query
	found brand.Found
}

func (w searched) late() bool { return errors.Is(w.found.Err, context.DeadlineExceeded) }

func (d *Desk) recall(q brand.Query) (searched, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for i := len(d.brands) - 1; i >= 0; i-- {
		was := d.brands[i]
		if brandSaid(was.query) != brandSaid(q) {
			continue
		}
		if _, same := portion.Named([]string{was.query.Product}, q.Product); same || was.query.Product == q.Product {
			return was, true
		}
	}
	return searched{}, false
}

func brandSaid(q brand.Query) string { return strings.ToLower(strings.TrimSpace(q.Said)) }

func (d *Desk) lookup(ctx context.Context, brands Brands, queries []brand.Query) []brand.Found {
	out := make([]brand.Found, len(queries))
	var fresh, late []brand.Query
	var freshAt, lateAt []int
	for i, q := range queries {
		was, known := d.recall(q)
		switch {
		case !known:
			fresh, freshAt = append(fresh, q), append(freshAt, i)
		case was.late():
			late, lateAt = append(late, was.query), append(lateAt, i)
		default:
			out[i] = was.found
		}
	}
	ask := func(ctx context.Context, asked []brand.Query, at []int) {
		if len(asked) == 0 {
			return
		}
		for k, found := range brands.FindAll(ctx, asked) {
			out[at[k]] = found
			d.mu.Lock()
			d.brands = append(d.brands, searched{query: asked[k], found: found})
			d.mu.Unlock()
		}
	}
	ask(ctx, fresh, freshAt)
	soon, cancel := context.WithTimeout(ctx, lateLookup)
	defer cancel()
	ask(soon, late, lateAt)
	return out
}

var figureInName = regexp.MustCompile(`^(.*\p{L}.*?)[\s,]+(\d+(?:[.,]\d+)?\s*(?:г|гр|мл|л|шт)?\.?)$`)

func figureOutOfName(name, amount, brandWords string) (string, string) {
	name = strings.TrimSpace(name)
	found := figureInName.FindStringSubmatch(name)
	if found == nil || strings.Contains(strings.ToLower(brandWords), strings.ToLower(name)) {
		return name, amount
	}
	if strings.TrimSpace(amount) == "" {
		amount = found[2]
	}
	return strings.TrimSpace(found[1]), amount
}
