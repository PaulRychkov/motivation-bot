package tools

import (
	"context"
	"regexp"
	"strings"

	"github.com/PaulRychkov/motivation-bot/internal/agent/brand"
	"github.com/PaulRychkov/motivation-bot/internal/portion"
)

type searched struct {
	said    string
	product string
	found   brand.Found
}

func (d *Desk) recall(q brand.Query) (brand.Found, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, was := range d.brands {
		if was.said != brandSaid(q) {
			continue
		}
		if _, same := portion.Named([]string{was.product}, q.Product); same || was.product == q.Product {
			return was.found, true
		}
	}
	return brand.Found{}, false
}

func brandSaid(q brand.Query) string { return strings.ToLower(strings.TrimSpace(q.Said)) }

func (d *Desk) lookup(ctx context.Context, brands Brands, queries []brand.Query) []brand.Found {
	out := make([]brand.Found, len(queries))
	var fresh []brand.Query
	var at []int
	for i, q := range queries {
		if found, known := d.recall(q); known {
			out[i] = found
			continue
		}
		fresh, at = append(fresh, q), append(at, i)
	}
	if len(fresh) == 0 {
		return out
	}
	for k, found := range brands.FindAll(ctx, fresh) {
		out[at[k]] = found
		d.mu.Lock()
		d.brands = append(d.brands, searched{said: brandSaid(fresh[k]), product: fresh[k].Product, found: found})
		d.mu.Unlock()
	}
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
