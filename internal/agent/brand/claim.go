package brand

import (
	"encoding/json"
	"math"
	"net"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

type number struct {
	Value float64
	Set   bool
}

var firstNumberPattern = regexp.MustCompile(`\d+(?:[.,]\d+)?`)

func (n *number) UnmarshalJSON(raw []byte) error {
	*n = number{}
	var decoded any
	if json.Unmarshal(raw, &decoded) != nil {
		return nil
	}
	switch value := decoded.(type) {
	case float64:
		n.Value, n.Set = value, !math.IsNaN(value) && !math.IsInf(value, 0)
	case string:
		n.Value, n.Set = firstNumber(value)
	}
	return nil
}

func firstNumber(text string) (float64, bool) {
	found := firstNumberPattern.FindString(text)
	if found == "" {
		return 0, false
	}
	value, err := strconv.ParseFloat(strings.Replace(found, ",", ".", 1), 64)
	return value, err == nil
}

type looseBool bool

var truthyWords = []string{"true", "yes", "да", "1"}

func (f *looseBool) UnmarshalJSON(raw []byte) error {
	*f = false
	var decoded any
	if json.Unmarshal(raw, &decoded) != nil {
		return nil
	}
	switch value := decoded.(type) {
	case bool:
		*f = looseBool(value)
	case string:
		*f = looseBool(slices.Contains(truthyWords, strings.ToLower(strings.TrimSpace(value))))
	case float64:
		*f = value == 1
	}
	return nil
}

type looseText string

func (t *looseText) UnmarshalJSON(raw []byte) error {
	*t = ""
	var decoded any
	if json.Unmarshal(raw, &decoded) != nil {
		return nil
	}
	switch value := decoded.(type) {
	case string:
		*t = looseText(value)
	case []any:
		var parts []string
		for _, item := range value {
			if s, ok := item.(string); ok {
				parts = append(parts, s)
			}
		}
		*t = looseText(strings.Join(parts, " … "))
	}
	return nil
}

type claim struct {
	URL         looseText `json:"url"`
	Title       looseText `json:"title"`
	SameProduct looseBool `json:"same_product"`
	Variant     looseBool `json:"variant"`
	Maker       looseBool `json:"maker"`
	Local       looseBool `json:"local"`
	Kcal        number    `json:"kcal"`
	Protein     number    `json:"protein"`
	Fat         number    `json:"fat"`
	Carbs       number    `json:"carbs"`
	Fiber       number    `json:"fiber"`
	Strength    number    `json:"strength"`
	PerGrams    number    `json:"per_g"`
	PackGrams   number    `json:"pack_g"`
	PieceGrams  number    `json:"piece_g"`
	Pieces      number    `json:"pieces"`
	Quote       looseText `json:"quote"`
}

type nutrition struct {
	Kcal, Protein, Fat, Carbs, Fiber, Alcohol float64
}

type printedFigures struct {
	Kcal, Protein, Fat, Carbs, Base, Alcohol float64
}

type candidate struct {
	URL         string
	Site        string
	Title       string
	Variant     bool
	Maker       bool
	Local       bool
	Quote       string
	Printed     printedFigures
	Per100      nutrition
	PackGrams   float64
	PieceGrams  float64
	Pieces      float64
	Named       bool
	Confirmed   bool
	Fetched     bool
	Unreachable bool
	Checked     bool
}

const (
	pagesAtMost         = 4
	baseGramsDefault    = 100
	baseGramsAtMost     = 1000
	kcalPer100AtMost    = 900
	gramsPer100AtMost   = 100
	macroSumPer100      = 105
	energyDisagreement  = 0.2
	energyAllowanceKcal = 10
	packGramsAtMost     = 5000
	pieceGramsAtMost    = 2000
	piecesAtMost        = 500
	roundingScale       = 10
	alcoholPerStrength  = 0.789
	kcalPerAlcohol      = 7
)

func screenAll(claims []claim) []candidate {
	var out []candidate
	seen := map[string]bool{}
	for _, c := range claims {
		kept, ok := screen(c)
		if !ok || seen[kept.URL] {
			continue
		}
		seen[kept.URL] = true
		out = append(out, kept)
		if len(out) == pagesAtMost {
			break
		}
	}
	return out
}

func screen(c claim) (candidate, bool) {
	address, ok := pageAddress(string(c.URL))
	if !ok {
		return candidate{}, false
	}
	exact, variant := bool(c.SameProduct) && !bool(c.Variant), bool(c.Variant)
	if !exact && !variant {
		return candidate{}, false
	}
	if !c.Kcal.Set || !c.Protein.Set || !c.Fat.Set || !c.Carbs.Set || !namesBase(c) {
		return candidate{}, false
	}
	base := float64(baseGramsDefault)
	if c.PerGrams.Set {
		base = c.PerGrams.Value
	}
	if base <= 0 || base > baseGramsAtMost {
		return candidate{}, false
	}
	kept := candidate{
		URL:     address.String(),
		Site:    siteOf(address.Hostname()),
		Title:   strings.TrimSpace(string(c.Title)),
		Variant: variant,
		Maker:   bool(c.Maker),
		Local:   bool(c.Local),
		Quote:   string(c.Quote),
		Printed: printedFigures{Kcal: c.Kcal.Value, Protein: c.Protein.Value, Fat: c.Fat.Value, Carbs: c.Carbs.Value, Base: base, Alcohol: per100(c, base).Alcohol},
		Per100:  per100(c, base),
	}
	if !plausible(kept.Per100) || !quoteSupports(kept) {
		return candidate{}, false
	}
	kept.PackGrams = withinRange(c.PackGrams, packGramsAtMost)
	kept.PieceGrams = withinRange(c.PieceGrams, pieceGramsAtMost)
	kept.Pieces = math.Round(withinRange(c.Pieces, piecesAtMost))
	return kept, true
}

func pageAddress(raw string) (*url.URL, bool) {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || parsed.Hostname() == "" {
		return nil, false
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return nil, false
	}
	parsed.Fragment = ""
	return parsed, true
}

func per100(c claim, base float64) nutrition {
	scale := baseGramsDefault / base
	return nutrition{
		Kcal:    rounded(c.Kcal.Value * scale),
		Protein: rounded(c.Protein.Value * scale),
		Fat:     rounded(c.Fat.Value * scale),
		Carbs:   rounded(c.Carbs.Value * scale),
		Fiber:   rounded(c.Fiber.Value * scale),
		Alcohol: rounded(c.Strength.Value * alcoholPerStrength),
	}
}

func rounded(value float64) float64 {
	return math.Round(value*roundingScale) / roundingScale
}

func plausible(n nutrition) bool {
	for _, grams := range []float64{n.Protein, n.Fat, n.Carbs, n.Fiber, n.Alcohol} {
		if grams < 0 || grams > gramsPer100AtMost {
			return false
		}
	}
	if n.Kcal < 0 || n.Kcal > kcalPer100AtMost || n.Protein+n.Fat+n.Carbs+n.Alcohol > macroSumPer100 {
		return false
	}
	return energyAgrees(n)
}

func energyAgrees(n nutrition) bool {
	fromMacros := 4*n.Protein + 9*n.Fat + 4*n.Carbs + kcalPerAlcohol*n.Alcohol
	allowance := max(energyDisagreement*n.Kcal, energyAllowanceKcal)
	return math.Abs(n.Kcal-fromMacros) <= allowance || math.Abs(n.Kcal-(fromMacros+2*n.Fiber)) <= allowance
}

func withinRange(n number, atMost float64) float64 {
	if !n.Set || n.Value <= 0 || n.Value > atMost {
		return 0
	}
	return n.Value
}

var secondLevelLabels = []string{"co", "com", "org", "net", "gov", "edu", "ac"}

func siteOf(host string) string {
	host = strings.TrimPrefix(strings.ToLower(host), "www.")
	if net.ParseIP(host) != nil {
		return host
	}
	labels := strings.Split(host, ".")
	keep := 2
	if len(labels) >= 3 && len(labels[len(labels)-1]) == 2 && slices.Contains(secondLevelLabels, labels[len(labels)-2]) {
		keep = 3
	}
	if len(labels) <= keep {
		return host
	}
	return strings.Join(labels[len(labels)-keep:], ".")
}
