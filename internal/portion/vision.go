package portion

import (
	"bytes"
	"encoding/json"
	"math"
	"regexp"
	"strconv"
	"strings"
)

type Number float64

var numberTextRe = regexp.MustCompile(`\d+(?:[.,]\d+)?`)

type Index int

func (i *Index) UnmarshalJSON(b []byte) error {
	var n Number
	_ = n.UnmarshalJSON(b)
	*i = Index(math.Round(float64(n)))
	return nil
}

func (n *Number) UnmarshalJSON(b []byte) error {
	text := strings.TrimSpace(string(b))
	if text == "null" || text == "" {
		*n = 0
		return nil
	}
	var f float64
	if err := json.Unmarshal(b, &f); err == nil {
		*n = Number(finite(f))
		return nil
	}
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		*n = 0
		return nil
	}
	*n = Number(firstNumber(s))
	return nil
}

func firstNumber(text string) float64 {
	m := numberTextRe.FindString(text)
	if m == "" {
		return 0
	}
	v, err := strconv.ParseFloat(strings.ReplaceAll(m, ",", "."), 64)
	if err != nil {
		return 0
	}
	return finite(v)
}

func finite(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return v
}

type Range struct {
	Low    float64 `json:"low"`
	Likely float64 `json:"likely"`
	High   float64 `json:"high"`
}

func (r *Range) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	switch {
	case len(b) == 0 || string(b) == "null":
		*r = Range{}
	case b[0] == '{':
		var raw map[string]Number
		if err := json.Unmarshal(b, &raw); err != nil {
			*r = Range{}
			return nil
		}
		*r = Range{Low: pick(raw, "low", "min", "from"), Likely: pick(raw, "likely", "mid", "mean", "value", "grams", "typical"), High: pick(raw, "high", "max", "to")}
	case b[0] == '[':
		var raw []Number
		if err := json.Unmarshal(b, &raw); err != nil {
			*r = Range{}
			return nil
		}
		*r = fromList(raw)
	case b[0] == '"':
		var s string
		_ = json.Unmarshal(b, &s)
		*r = fromList(allNumbers(s))
	default:
		var n Number
		_ = json.Unmarshal(b, &n)
		*r = Range{Likely: float64(n)}
	}
	return nil
}

func pick(raw map[string]Number, keys ...string) float64 {
	for _, k := range keys {
		if v, ok := raw[k]; ok && v != 0 {
			return float64(v)
		}
	}
	return 0
}

func allNumbers(text string) []Number {
	var out []Number
	for _, m := range numberTextRe.FindAllString(text, -1) {
		if v, err := strconv.ParseFloat(strings.ReplaceAll(m, ",", "."), 64); err == nil {
			out = append(out, Number(finite(v)))
		}
	}
	return out
}

func fromList(list []Number) Range {
	switch len(list) {
	case 0:
		return Range{}
	case 1:
		return Range{Likely: float64(list[0])}
	case 2:
		return Range{Low: float64(list[0]), High: float64(list[1])}
	}
	return Range{Low: float64(list[0]), Likely: float64(list[1]), High: float64(list[2])}
}

func (r Range) Known() bool { return r.Likely > 0 || r.Low > 0 || r.High > 0 }

func (r Range) Scale(k float64) Range {
	return Range{Low: r.Low * k, Likely: r.Likely * k, High: r.High * k}
}

func (r Range) Plus(o Range) Range {
	return Range{Low: r.Low + o.Low, Likely: r.Likely + o.Likely, High: r.High + o.High}
}

func (r Range) Width() float64 { return r.High - r.Low }

type Dims struct {
	A Number `json:"a"`
	B Number `json:"b"`
	H Number `json:"h"`
}

func (d *Dims) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	*d = Dims{}
	if len(b) == 0 {
		return nil
	}
	switch b[0] {
	case '{':
		var raw map[string]Number
		if json.Unmarshal(b, &raw) != nil {
			return nil
		}
		*d = Dims{
			A: Number(pick(raw, "a", "length", "l", "diameter", "d")),
			B: Number(pick(raw, "b", "width", "w", "depth")),
			H: Number(pick(raw, "h", "height", "thickness")),
		}
		if d.A == 0 && d.B > 0 {
			d.A, d.B = d.B, 0
		}
	case '[':
		var raw []Number
		if json.Unmarshal(b, &raw) != nil {
			return nil
		}
		*d = dimsFromList(raw)
	case '"':
		var s string
		_ = json.Unmarshal(b, &s)
		*d = dimsFromList(allNumbers(s))
	}
	return nil
}

func dimsFromList(list []Number) Dims {
	switch len(list) {
	case 0:
		return Dims{}
	case 1:
		return Dims{A: list[0]}
	case 2:
		return Dims{A: list[0], B: list[1]}
	}
	return Dims{A: list[0], B: list[1], H: list[2]}
}

func (d Dims) Known() bool { return d.A > 0 }

type PhotoNote struct {
	Index Index  `json:"i"`
	Role  string `json:"role"`
	View  string `json:"view"`
	Meal  Index  `json:"meal"`
}

type Scene struct {
	Kind  string `json:"kind"`
	Text  string `json:"text"`
	Light string `json:"light"`
	Place string `json:"place"`
}

type Reference struct {
	Kind        string `json:"kind"`
	What        string `json:"what"`
	SizeCM      Number `json:"size_cm"`
	SizeFrom    string `json:"size_from"`
	Photo       Index  `json:"photo"`
	FracOfFrame Number `json:"frac_of_frame"`
	Confidence  Number `json:"conf"`
}

type Vessel struct {
	ID         string `json:"id"`
	Kind       string `json:"kind"`
	DiameterCM Number `json:"diameter_cm"`
	DepthCM    Number `json:"depth_cm"`
	CapacityML Number `json:"capacity_ml"`
	FillFrac   Number `json:"fill_frac"`
	Photo      Index  `json:"photo"`
}

type PackNutrition struct {
	Kcal    Number `json:"kcal"`
	Protein Number `json:"protein"`
	Fat     Number `json:"fat"`
	Carbs   Number `json:"carbs"`
	Fiber   Number `json:"fiber"`
}

func (p *PackNutrition) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	*p = PackNutrition{}
	if len(b) == 0 || b[0] != '{' {
		return nil
	}
	type plain PackNutrition
	var raw plain
	if json.Unmarshal(b, &raw) == nil {
		*p = PackNutrition(raw)
	}
	return nil
}

type Pack struct {
	Text     string        `json:"text"`
	NetGrams Number        `json:"net_g"`
	Per100   PackNutrition `json:"per100"`
	ServingG Number        `json:"serving_g"`
}

func (p *Pack) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	*p = Pack{}
	if len(b) == 0 || b[0] != '{' {
		return nil
	}
	type plain Pack
	var raw plain
	if json.Unmarshal(b, &raw) == nil {
		*p = Pack(raw)
	}
	return nil
}

func (p Pack) HasNutrition() bool { return p.Per100.Kcal > 0 }

func (p *Pack) Empty() bool {
	return p == nil || (p.NetGrams <= 0 && p.ServingG <= 0 && !p.HasNutrition() && strings.TrimSpace(p.Text) == "")
}

type SeenItem struct {
	ID          string `json:"id"`
	NameRU      string `json:"name_ru"`
	NameEN      string `json:"name_en"`
	Group       string `json:"group"`
	State       string `json:"state"`
	Processing  Number `json:"nova"`
	Count       Number `json:"count"`
	CountUnit   string `json:"count_unit"`
	Photo       Index  `json:"photo"`
	Vessel      string `json:"vessel"`
	Shape       string `json:"shape"`
	DimsCM      Dims   `json:"dims_cm"`
	Fill        Number `json:"fill"`
	Occluded    Number `json:"occluded_frac"`
	Grams       Range  `json:"grams"`
	VisibleFat  string `json:"visible_fat"`
	Sauce       string `json:"sauce"`
	HowMeasured string `json:"how_measured"`
	Confidence  Number `json:"conf"`
	Doubt       string `json:"doubt"`
	Pack        *Pack  `json:"pack"`
}

type HiddenLine struct {
	What     string `json:"what"`
	NameEN   string `json:"name_en"`
	For      string `json:"for"`
	Topic    string `json:"topic"`
	Group    string `json:"group"`
	Grams    Range  `json:"grams"`
	Presence Number `json:"p_present"`
}

type Vision struct {
	Photos     []PhotoNote  `json:"photos"`
	Scene      Scene        `json:"scene"`
	References []Reference  `json:"references"`
	Vessels    []Vessel     `json:"vessels"`
	Items      []SeenItem   `json:"items"`
	Hidden     []HiddenLine `json:"hidden"`

	Problems []string `json:"-"`
}
