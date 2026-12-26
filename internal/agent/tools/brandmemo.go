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
		if was.query.Product == q.Product || portion.SameProduct(was.query.Product, q.Product, q.Brand+" "+q.Said) {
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

var (
	figureAfterName  = regexp.MustCompile(`^(.*\p{L}.*?)[\s,]+(\d+(?:[.,]\d+)?\s*(?:г|гр|мл|л|шт)?\.?)$`)
	figureBeforeName = regexp.MustCompile(`^(\d+(?:[.,]\d+)?\s*(?:г|гр|мл|л|шт)\.?|\d+[.,]\d+)\s+(.*\p{L}.*)$`)
)

func figureOutOfName(name, amount, brandWords string) (string, string) {
	name = strings.TrimSpace(name)
	if strings.Contains(strings.ToLower(brandWords), strings.ToLower(name)) {
		return name, amount
	}
	bare, figure := name, ""
	if found := figureAfterName.FindStringSubmatch(name); found != nil {
		bare, figure = found[1], found[2]
	} else if found := figureBeforeName.FindStringSubmatch(name); found != nil {
		bare, figure = found[2], found[1]
	}
	if strings.TrimSpace(amount) == "" {
		amount = figure
	}
	return strings.TrimSpace(bare), amount
}
