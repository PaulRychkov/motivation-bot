package foodphoto

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/PaulRychkov/motivation-bot/internal/core/models"
	"github.com/PaulRychkov/motivation-bot/internal/portion"
)

const (
	shelfLimit = 64
	shelfTTL   = time.Hour
)

type Block struct {
	Number int
	Photos []int
	Eaten  bool
	Items  []models.MealItem
}

func (b Block) clone() Block {
	out := b
	out.Photos = append([]int(nil), b.Photos...)
	out.Items = make([]models.MealItem, len(b.Items))
	for i, it := range b.Items {
		out.Items[i] = cloneItem(it)
	}
	return out
}

func cloneItem(it models.MealItem) models.MealItem {
	it.Flags = append([]string(nil), it.Flags...)
	if it.Per100 != nil {
		per100 := make(map[string]float64, len(it.Per100))
		for k, v := range it.Per100 {
			per100[k] = v
		}
		it.Per100 = per100
	}
	return it
}

func (b Block) Merge(extra []models.MealItem) []models.MealItem {
	out := b.clone().Items
	for _, e := range extra {
		at := -1
		for i := range out {
			if portion.SameName(out[i].Name, e.Name) {
				at = i
				break
			}
		}
		if at < 0 {
			out = append(out, cloneItem(e))
			continue
		}
		out[at] = correct(out[at], e)
	}
	return out
}

func correct(item, said models.MealItem) models.MealItem {
	switch {
	case said.Grams > 0:
		item.Grams, item.Amount = said.Grams, ""
		item.Guess, item.GuessLow, item.GuessHigh = 0, 0, 0
	case strings.TrimSpace(said.Amount) != "":
		item.Grams, item.Amount = 0, strings.TrimSpace(said.Amount)
		item.Guess, item.GuessLow, item.GuessHigh = 0, 0, 0
	}
	for _, f := range said.Flags {
		known := false
		for _, g := range item.Flags {
			known = known || strings.EqualFold(f, g)
		}
		if !known && strings.TrimSpace(f) != "" {
			item.Flags = append(item.Flags, f)
		}
	}
	return item
}

type shelved struct {
	blocks []Block
	at     time.Time
}

type Shelf struct {
	mu      sync.Mutex
	entries map[string]shelved
	Limit   int
	TTL     time.Duration
	Now     func() time.Time
}

var Photos = &Shelf{}

func (s *Shelf) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s *Shelf) limit() int {
	if s.Limit > 0 {
		return s.Limit
	}
	return shelfLimit
}

func (s *Shelf) ttl() time.Duration {
	if s.TTL > 0 {
		return s.TTL
	}
	return shelfTTL
}

func (s *Shelf) sweep(now time.Time) {
	for key, e := range s.entries {
		if now.Sub(e.at) > s.ttl() {
			delete(s.entries, key)
		}
	}
}

func (s *Shelf) Put(key string, blocks []Block) {
	if key == "" || len(blocks) == 0 {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.entries == nil {
		s.entries = map[string]shelved{}
	}
	now := s.now()
	s.sweep(now)
	kept := make([]Block, len(blocks))
	for i, b := range blocks {
		kept[i] = b.clone()
	}
	s.entries[key] = shelved{blocks: kept, at: now}
	for len(s.entries) > s.limit() {
		oldest, first := "", true
		var at time.Time
		for k, e := range s.entries {
			if first || e.at.Before(at) {
				oldest, at, first = k, e.at, false
			}
		}
		delete(s.entries, oldest)
	}
}

func (s *Shelf) Find(key string, number int) (Block, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sweep(s.now())
	entry, ok := s.entries[key]
	if !ok || len(entry.blocks) == 0 {
		return Block{}, fmt.Errorf("блока фото %d нет: в этом сообщении фото не разбиралось. Запиши еду по словам Павла без photo", number)
	}
	numbers := make([]int, 0, len(entry.blocks))
	for _, b := range entry.blocks {
		if b.Number == number {
			return b.clone(), nil
		}
		numbers = append(numbers, b.Number)
	}
	sort.Ints(numbers)
	list := make([]string, len(numbers))
	for i, n := range numbers {
		list[i] = strconv.Itoa(n)
	}
	return Block{}, fmt.Errorf("блока фото %d нет, есть блоки: %s", number, strings.Join(list, ", "))
}
