package portion

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
)

const (
	dimsMillimetreAbove = 100.0
	dimsLargest         = 100.0
	gramsLargest        = 20000.0
)

var ErrNoJSON = errors.New("в ответе нет JSON")

var textKeys = map[string]bool{
	"id": true, "name_ru": true, "name_en": true, "group": true, "state": true, "count_unit": true, "vessel": true,
	"shape": true, "visible_fat": true, "sauce": true, "how_measured": true, "doubt": true, "kind": true, "what": true,
	"size_from": true, "text": true, "light": true, "place": true, "role": true, "view": true, "for": true, "topic": true,
}

const (
	roleBefore   = "before"
	roleAfter    = "after"
	roleCloseup  = "closeup"
	roleLabel    = "label"
	roleOverview = "overview"
)

var foodKinds = map[string]bool{"food": true, "meal": true, "drink": true, "еда": true, "dish": true}

func ParseVision(text string) (Vision, error) {
	start := strings.IndexByte(text, '{')
	if start < 0 {
		return Vision{}, ErrNoJSON
	}
	repaired, _ := repairJSON(text[start:])
	var generic any
	if err := json.Unmarshal([]byte(repaired), &generic); err != nil {
		return Vision{}, fmt.Errorf("%w: %v", ErrNoJSON, err)
	}
	object, ok := generic.(map[string]any)
	if !ok {
		return Vision{}, ErrNoJSON
	}
	coerceTexts(object)
	v := decodeVision(object)
	v.normalize()
	if len(v.Items) == 0 && strings.TrimSpace(v.Scene.Text) == "" && strings.TrimSpace(v.Scene.Kind) == "" {
		return v, fmt.Errorf("%w: нет ни предметов, ни описания", ErrNoJSON)
	}
	return v, nil
}

func coerceTexts(node any) {
	switch x := node.(type) {
	case map[string]any:
		for key, value := range x {
			if textKeys[key] {
				x[key] = textOf(value)
				continue
			}
			coerceTexts(value)
		}
	case []any:
		for _, value := range x {
			coerceTexts(value)
		}
	}
}

func textOf(value any) string {
	switch x := value.(type) {
	case string:
		return x
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(x)
	case []any:
		parts := make([]string, 0, len(x))
		for _, e := range x {
			if t := textOf(e); t != "" {
				parts = append(parts, t)
			}
		}
		return strings.Join(parts, ", ")
	}
	return ""
}

func decodeVision(object map[string]any) Vision {
	var v Vision
	raw, err := json.Marshal(object)
	if err == nil && json.Unmarshal(raw, &v) == nil {
		return v
	}
	v = Vision{}
	if part, ok := object["scene"]; ok {
		decodePart(part, &v.Scene, &v, "scene")
	}
	decodeList(object["photos"], &v.Photos, &v, "photos")
	decodeList(object["references"], &v.References, &v, "references")
	decodeList(object["vessels"], &v.Vessels, &v, "vessels")
	decodeList(object["items"], &v.Items, &v, "items")
	decodeList(object["hidden"], &v.Hidden, &v, "hidden")
	return v
}

func decodePart(part any, into any, v *Vision, name string) {
	raw, err := json.Marshal(part)
	if err != nil || json.Unmarshal(raw, into) != nil {
		v.Problems = append(v.Problems, name+": не читается")
	}
}

func decodeList[T any](part any, into *[]T, v *Vision, name string) {
	list, ok := part.([]any)
	if !ok {
		if part != nil {
			v.Problems = append(v.Problems, name+": не список")
		}
		return
	}
	for i, element := range list {
		var one T
		raw, err := json.Marshal(element)
		if err != nil || json.Unmarshal(raw, &one) != nil {
			v.Problems = append(v.Problems, fmt.Sprintf("%s[%d]: не читается", name, i))
			continue
		}
		*into = append(*into, one)
	}
}

func (v *Vision) normalize() {
	v.Scene.Kind = strings.ToLower(strings.TrimSpace(v.Scene.Kind))
	v.Scene.Text = strings.TrimSpace(v.Scene.Text)
	seen := map[string]bool{}
	kept := v.Items[:0]
	for _, it := range v.Items {
		it.NameRU, it.NameEN = strings.TrimSpace(it.NameRU), strings.TrimSpace(it.NameEN)
		if it.NameRU == "" && it.NameEN == "" && strings.TrimSpace(it.ID) == "" {
			v.Problems = append(v.Problems, "предмет без названия")
			continue
		}
		if it.NameRU == "" {
			it.NameRU = it.NameEN
		}
		it.ID = strings.TrimSpace(it.ID)
		if it.ID == "" || seen[it.ID] {
			it.ID = "i" + strconv.Itoa(len(kept)+1)
			for seen[it.ID] {
				it.ID += "x"
			}
		}
		seen[it.ID] = true
		if it.Photo <= 0 {
			it.Photo = 1
		}
		it.DimsCM = cleanDims(it.DimsCM)
		it.Grams = cleanRange(it.Grams)
		it.Count = Number(max(0, min(float64(it.Count), 1000)))
		it.Fill = Number(cleanShare(float64(it.Fill)))
		it.Occluded = Number(cleanShare(float64(it.Occluded)))
		it.Confidence = Number(cleanShare(float64(it.Confidence)))
		if it.Pack != nil {
			if it.Pack.Empty() {
				it.Pack = nil
			} else {
				it.Pack.NetGrams = Number(max(0, min(float64(it.Pack.NetGrams), gramsLargest)))
			}
		}
		kept = append(kept, it)
	}
	v.Items = kept
	v.normalizePhotos()
	for i := range v.Hidden {
		v.Hidden[i].Grams = cleanRange(v.Hidden[i].Grams)
		v.Hidden[i].Presence = Number(cleanShare(float64(v.Hidden[i].Presence)))
	}
}

func (v *Vision) normalizePhotos() {
	highest := Index(1)
	for _, it := range v.Items {
		highest = max(highest, it.Photo)
	}
	have := map[Index]bool{}
	for i := range v.Photos {
		n := &v.Photos[i]
		if n.Index <= 0 {
			n.Index = Index(i + 1)
		}
		n.Role, n.View = strings.ToLower(strings.TrimSpace(n.Role)), strings.ToLower(strings.TrimSpace(n.View))
		if n.Meal <= 0 {
			n.Meal = 1
		}
		have[n.Index] = true
		highest = max(highest, n.Index)
	}
	for i := Index(1); i <= highest; i++ {
		if !have[i] {
			v.Photos = append(v.Photos, PhotoNote{Index: i, Role: roleOverview, Meal: 1})
		}
	}
	sort.SliceStable(v.Photos, func(a, b int) bool { return v.Photos[a].Index < v.Photos[b].Index })
}

func cleanShare(x float64) float64 {
	if x > 1 && x <= 100 {
		x /= 100
	}
	return max(0, min(x, 1))
}

func cleanDims(d Dims) Dims {
	divisor := 1.0
	if max(float64(d.A), float64(d.B), float64(d.H)) > dimsMillimetreAbove {
		divisor = 10
	}
	fix := func(n Number) Number { return Number(max(0, min(float64(n)/divisor, dimsLargest))) }
	return Dims{A: fix(d.A), B: fix(d.B), H: fix(d.H)}
}

func cleanRange(r Range) Range {
	values := []float64{r.Low, r.Likely, r.High}
	for i, x := range values {
		values[i] = max(0, min(finite(x), gramsLargest))
	}
	r = Range{Low: values[0], Likely: values[1], High: values[2]}
	known := 0
	for _, x := range values {
		if x > 0 {
			known++
		}
	}
	switch {
	case known == 0:
		return Range{}
	case r.Likely == 0 && r.Low > 0 && r.High > 0:
		r.Likely = math.Sqrt(r.Low * r.High)
	case r.Likely == 0:
		r.Likely = max(r.Low, r.High)
	}
	if r.Low > 0 && r.High > 0 && r.Low > r.High {
		r.Low, r.High = r.High, r.Low
	}
	if r.Low > r.Likely && r.Low > 0 {
		r.Low = r.Likely
	}
	if r.High > 0 && r.High < r.Likely {
		r.High = r.Likely
	}
	return r
}

func (v Vision) IsFood() bool {
	kind := v.Scene.Kind
	if foodKinds[kind] {
		return true
	}
	return kind == "" && len(v.Items) > 0
}

func (v Vision) Note(photo Index) PhotoNote {
	for _, n := range v.Photos {
		if n.Index == photo {
			return n
		}
	}
	return PhotoNote{Index: photo, Role: roleOverview, Meal: 1}
}

type Gap struct {
	Item   string
	Name   string
	Fields []string
}

func (v Vision) Gaps() []Gap {
	var out []Gap
	for _, it := range v.Items {
		if it.NameRU == "" {
			continue
		}
		var fields []string
		switch {
		case it.Pack != nil && it.Pack.NetGrams > 0:
		case it.Grams.Known() || it.Count > 0:
		case it.Dims().Known() && ParseShape(it.Shape) == ShapeNone:
			fields = append(fields, "shape")
		case !it.Dims().Known():
			fields = append(fields, "grams", "shape", "dims_cm")
		}
		if len(fields) > 0 {
			out = append(out, Gap{Item: it.ID, Name: it.NameRU, Fields: fields})
		}
	}
	return out
}

func (it SeenItem) Dims() Dims { return it.DimsCM }

func (v Vision) Question(gaps []Gap) string {
	var b strings.Builder
	b.WriteString("В прошлом ответе у этих предметов не хватает данных:\n")
	for _, g := range gaps {
		fmt.Fprintf(&b, "- %s (%s): %s\n", g.Item, g.Name, strings.Join(g.Fields, ", "))
	}
	b.WriteString("Верни тот же JSON, но в items только эти предметы: у каждого id и недостающие поля. Остальное не повторяй.")
	return b.String()
}

func (v *Vision) Fill(patch Vision) int {
	filled := 0
	for _, p := range patch.Items {
		target := v.find(p)
		if target == nil {
			continue
		}
		if !target.Grams.Known() && p.Grams.Known() {
			target.Grams = p.Grams
			filled++
		}
		if !target.DimsCM.Known() && p.DimsCM.Known() {
			target.DimsCM = p.DimsCM
			filled++
		}
		if ParseShape(target.Shape) == ShapeNone && ParseShape(p.Shape) != ShapeNone {
			target.Shape = p.Shape
			filled++
		}
		if target.Fill == 0 && p.Fill > 0 {
			target.Fill = p.Fill
		}
		if target.Count == 0 && p.Count > 0 {
			target.Count, target.CountUnit = p.Count, p.CountUnit
		}
		if target.Pack.Empty() && !p.Pack.Empty() {
			target.Pack = p.Pack
			filled++
		}
	}
	return filled
}

func (v *Vision) find(p SeenItem) *SeenItem {
	for i := range v.Items {
		if v.Items[i].ID == p.ID {
			return &v.Items[i]
		}
	}
	if p.NameRU == "" {
		return nil
	}
	for i := range v.Items {
		if strings.EqualFold(v.Items[i].NameRU, p.NameRU) {
			return &v.Items[i]
		}
	}
	return nil
}
