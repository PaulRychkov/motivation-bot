package forms

import (
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
)

const (
	screenPick = "pick"
	screenMain = "main"
	screenItem = "item"
	screenGone = "gone"

	dishesShown = 8
	leastGrams  = 1
	mostGrams   = 5000

	VerdictLower  = "lower"
	VerdictHigher = "higher"
	VerdictRight  = "right"
	approxSign    = "≈"
)

type MealKind struct {
	Key   string
	Title string
}

var MealKinds = []MealKind{{"breakfast", "Завтрак"}, {"lunch", "Обед"}, {"dinner", "Ужин"}, {"snack", "Перекус"}}

type Item struct {
	Name      string             `json:"name"`
	Grams     float64            `json:"grams"`
	FoodID    string             `json:"food_id,omitempty"`
	Basis     string             `json:"basis,omitempty"`
	Estimated bool               `json:"estimated,omitempty"`
	Approx    bool               `json:"approx,omitempty"`
	Nutrients map[string]float64 `json:"nutrients"`
}

var shownNutrients = []string{"kcal", "protein", "fat", "carbs", "fiber"}

func WholeNutrients(nutrients map[string]float64) map[string]float64 {
	out := maps.Clone(nutrients)
	for _, key := range shownNutrients {
		if v, known := out[key]; known {
			out[key] = math.Round(v)
		}
	}
	return out
}

func (i *Item) weigh(grams float64) {
	grams = math.Round(min(mostGrams, max(leastGrams, grams)))
	i.Estimated = false
	if i.Grams > 0 {
		scaled := make(map[string]float64, len(i.Nutrients))
		for key, v := range i.Nutrients {
			scaled[key] = math.Round(v*grams/i.Grams*1000) / 1000
		}
		i.Nutrients = scaled
	}
	i.Grams = grams
}

type Dish struct {
	Title string  `json:"title"`
	Kcal  float64 `json:"kcal"`
	Items []Item  `json:"items"`
	Photo string  `json:"photo,omitempty"`
}

type Meal struct {
	Record   string   `json:"record,omitempty"`
	Run      string   `json:"run,omitempty"`
	Token    string   `json:"token,omitempty"`
	Date     string   `json:"date"`
	At       string   `json:"at,omitempty"`
	Clock    string   `json:"clock,omitempty"`
	WholeDay bool     `json:"whole_day,omitempty"`
	Kind     string   `json:"kind"`
	Title    string   `json:"title"`
	Items    []Item   `json:"items"`
	Photo    string   `json:"photo,omitempty"`
	Source   string   `json:"source,omitempty"`
	Note     string   `json:"note,omitempty"`
	Remarks  []string `json:"remarks,omitempty"`
	Day      string   `json:"day,omitempty"`
	Dishes   []Dish   `json:"dishes,omitempty"`
	All      bool     `json:"all,omitempty"`
	Screen   string   `json:"screen"`
	ItemAt   int      `json:"item_at"`
	Share    float64  `json:"share,omitempty"`

	Confirmed bool   `json:"confirmed,omitempty"`
	Verdict   string `json:"-"`
}

func (m *Meal) AllDay() bool {
	return m.WholeDay || m.Kind == "" && !strings.Contains(m.Clock, ":")
}

func (m *Meal) Answer() string {
	if len(m.Items) == 0 {
		return ""
	}
	sum := m.total()
	return fmt.Sprintf("%s ккал · Б %s · Ж %s · У %s", number(sum["kcal"]), number(sum["protein"]), number(sum["fat"]), number(sum["carbs"]))
}

func (m *Meal) total() map[string]float64 {
	sum := map[string]float64{}
	for _, it := range m.Items {
		for key, v := range WholeNutrients(it.Nutrients) {
			sum[key] += v
		}
	}
	return sum
}

func (m *Meal) Offer(dishes []Dish) { m.Dishes, m.Screen = dishes, screenPick }

func (m *Meal) Show() { m.Screen = screenDone }

func (m *Meal) Shown() bool { return m.Screen == screenDone }

func (m *Meal) Open() { m.Screen = screenMain }

func (m *Meal) Gone() bool { return m.Screen == screenGone }

func (m *Meal) Drop() { m.Screen = screenGone }

func (m *Meal) Press(act string) (Event, error) {
	switch {
	case act == "edit" && m.Screen == screenDone:
		m.Screen = screenMain
		return EventNone, nil
	case m.Screen == screenDone && (act == VerdictLower || act == VerdictHigher || act == VerdictRight):
		m.Verdict = act
		return EventRevise, nil
	case act == "back" && m.Screen == screenGone:
		m.Screen = screenMain
		return EventSave, nil
	case m.Screen == screenPick:
		return m.pressPick(act)
	case m.Screen == screenMain:
		return m.pressMain(act)
	case m.Screen == screenItem:
		return m.pressItem(act)
	}
	return EventNone, ErrUnknownAct
}

func (m *Meal) pressPick(act string) (Event, error) {
	if act == "page" {
		m.All = !m.All
		return EventNone, nil
	}
	i, ok := indexed(act, "d", len(m.Dishes))
	if !ok {
		return EventNone, ErrUnknownAct
	}
	d := m.Dishes[i]
	m.Title, m.Items, m.Photo, m.Dishes, m.Screen = d.Title, d.Items, d.Photo, nil, screenMain
	return EventSave, nil
}

func (m *Meal) pressMain(act string) (Event, error) {
	switch act {
	case "ok":
		m.Screen = screenDone
		return EventNone, nil
	case "del":
		m.Screen = screenGone
		return EventSave, nil
	}
	if i, ok := indexed(act, "i", len(m.Items)); ok {
		m.ItemAt, m.Screen = i, screenItem
		return EventNone, nil
	}
	if i, ok := indexed(act, "k", len(MealKinds)); ok {
		m.Kind = MealKinds[i].Key
		return EventSave, nil
	}
	if raw, ok := strings.CutPrefix(act, "x"); ok {
		share, err := strconv.ParseFloat(raw, 64)
		if err != nil || share <= 0 {
			return EventNone, ErrUnknownAct
		}
		was := m.Share
		if was == 0 {
			was = 1
		}
		for i := range m.Items {
			m.Items[i].weigh(m.Items[i].Grams * share / was)
		}
		m.Share = share
		return EventSave, nil
	}
	return EventNone, ErrUnknownAct
}

func (m *Meal) pressItem(act string) (Event, error) {
	if m.ItemAt >= len(m.Items) {
		m.Screen = screenMain
		return EventNone, nil
	}
	switch act {
	case "ok":
		m.Screen = screenMain
		return EventNone, nil
	case "del":
		m.Screen = screenMain
		if len(m.Items) == 1 {
			m.Screen = screenGone
			return EventSave, nil
		}
		m.Items = append(m.Items[:m.ItemAt], m.Items[m.ItemAt+1:]...)
		return EventSave, nil
	}
	raw, ok := strings.CutPrefix(act, "w")
	if !ok {
		return EventNone, ErrUnknownAct
	}
	delta, err := strconv.ParseFloat(raw, 64)
	if err != nil {
		return EventNone, ErrUnknownAct
	}
	m.Items[m.ItemAt].weigh(m.Items[m.ItemAt].Grams + delta)
	return EventSave, nil
}

func (m *Meal) table() *Table {
	t := &Table{Head: []string{"", "г", "ккал", "Б", "Ж", "У", "Кл"}}
	total := Item{Nutrients: m.total()}
	for _, it := range m.Items {
		t.Rows = append(t.Rows, it.cells(it.Name))
		total.Grams += it.Grams
	}
	if len(m.Items) > 1 {
		t.Total = total.cells("Итого")
	}
	return t
}

func (i Item) cells(name string) []string {
	grams := number(math.Round(i.Grams))
	if i.Estimated {
		grams = approxSign + grams
	}
	out := []string{name, grams}
	for _, key := range shownNutrients {
		v, known := i.Nutrients[key]
		if !known {
			out = append(out, "?")
			continue
		}
		out = append(out, number(math.Round(v)))
	}
	return out
}

func MealTitle(kind, title string) string {
	for _, k := range MealKinds {
		if k.Key == kind && !strings.HasPrefix(strings.ToLower(title), strings.ToLower(k.Title)) {
			return k.Title + ": " + title
		}
	}
	return title
}

func (m *Meal) heading() string {
	title := MealTitle(m.Kind, m.Title)
	marks := slices.DeleteFunc(strings.Fields(m.Clock), func(mark string) bool { return strings.Contains(title, mark) })
	return strings.Join(append(marks, title), " ")
}

func (m *Meal) View() View {
	v := View{Kind: KindMeal, Title: m.heading()}
	switch m.Screen {
	case screenPick:
		v.Title = "Что съел?"
		limit := len(m.Dishes)
		if !m.All {
			limit = min(limit, dishesShown)
		}
		buttons := []Button{}
		for i, d := range m.Dishes[:limit] {
			buttons = append(buttons, Button{Text: fmt.Sprintf("%s · %s", d.Title, number(math.Round(d.Kcal))), Act: "d" + strconv.Itoa(i)})
		}
		for _, b := range buttons {
			v.Rows = append(v.Rows, []Button{b})
		}
		if len(m.Dishes) > dishesShown {
			text := "Ещё блюда"
			if m.All {
				text = "Свернуть список"
			}
			v.Rows = append(v.Rows, []Button{{Text: text, Act: "page"}})
		}
		if len(m.Dishes) == 0 {
			v.Text = "Частых блюд пока нет. Напиши, что съел, или пришли фото."
		}
	case screenGone:
		v.Text = "Запись удалена."
		v.Rows = [][]Button{{{Text: "Вернуть", Act: "back"}}}
	case screenItem:
		m.viewItem(&v)
	case screenDone:
		v.Table = m.table()
		v.Note = m.note()
		v.Rows = [][]Button{
			{{Text: "Меньше", Act: VerdictLower}, {Text: "Больше", Act: VerdictHigher}, {Text: "Верно", Act: VerdictRight}},
			{{Text: "Исправить", Act: "edit"}},
		}
	default:
		m.viewMain(&v)
	}
	return v
}

func (m *Meal) note() string {
	out := "Записано."
	if m.Day != "" {
		out += " " + m.Day
	}
	for _, line := range append([]string{m.Note}, m.Remarks...) {
		if line != "" {
			out += "\n" + line
		}
	}
	return out
}

func (m *Meal) viewMain(v *View) {
	v.Table = m.table()
	v.Note = m.note() + "\nНажми на продукт, чтобы поправить граммы."
	items := []Button{}
	for i, it := range m.Items {
		items = append(items, Button{Text: fmt.Sprintf("%s · %s г", it.Name, number(it.Grams)), Act: "i" + strconv.Itoa(i)})
	}
	for _, b := range items {
		v.Rows = append(v.Rows, []Button{b})
	}
	shares := []Button{}
	for _, s := range []float64{0.5, 0.75, 1, 1.5, 2} {
		on := s == m.Share || (m.Share == 0 && s == 1)
		shares = append(shares, Button{Text: "×" + number(s), Act: "x" + strconv.FormatFloat(s, 'f', -1, 64), On: check(on)})
	}
	kinds := []Button{}
	for i, k := range MealKinds {
		kinds = append(kinds, Button{Text: k.Title, Act: "k" + strconv.Itoa(i), On: check(k.Key == m.Kind)})
	}
	v.Rows = append(v.Rows, shares)
	v.Rows = append(v.Rows, pairs(kinds)...)
	v.Rows = append(v.Rows, []Button{{Text: "Удалить", Act: "del"}, {Text: "Готово", Act: "ok", Main: true}})
}

func (m *Meal) viewItem(v *View) {
	if m.ItemAt >= len(m.Items) {
		return
	}
	it := m.Items[m.ItemAt]
	v.Title = it.Name
	v.Table = &Table{Head: m.table().Head, Rows: [][]string{it.cells(it.Name)}}
	if it.Basis != "" {
		v.Note = "Основание: " + it.Basis
	}
	v.Rows = [][]Button{
		{{Text: "−100", Act: "w-100"}, {Text: "−10", Act: "w-10"}, {Text: "−1", Act: "w-1"}, {Text: "+1", Act: "w1"}, {Text: "+10", Act: "w10"}, {Text: "+100", Act: "w100"}},
		{{Text: "Убрать", Act: "del"}, {Text: "Готово", Act: "ok", Main: true}},
	}
}
