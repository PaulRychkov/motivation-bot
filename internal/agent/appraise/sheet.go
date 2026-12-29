package appraise

import (
	"fmt"
	"strings"

	"github.com/PaulRychkov/motivation-bot/internal/core/models"
	"github.com/PaulRychkov/motivation-bot/internal/portion"
)

type Direction string

const (
	Lower  Direction = "lower"
	Higher Direction = "higher"
)

var directionWords = map[Direction]string{Lower: "должно стать меньше", Higher: "должно стать больше"}

type Told struct {
	Grams   float64
	ML      float64
	Poured  float64
	Kcal    float64
	Kcal100 float64
	Named   []portion.StatedNutrient
	From    string
	Partial bool
	Phrase  string
}

func (t Told) silent() bool {
	return t.Grams == 0 && t.ML == 0 && t.Poured == 0 && t.Kcal == 0 && t.Kcal100 == 0 && len(t.Named) == 0 && t.From == ""
}

func (t Told) Weight() float64 {
	if t.Grams > 0 {
		return t.Grams
	}
	return t.Poured
}

type Before struct {
	Grams float64
	Kcal  float64
	Why   string
}

type Row struct {
	Name   string
	Said   string
	Brand  string
	Flags  []string
	Facts  []string
	Told   Told
	Packed bool
	Most   float64
	Low    float64
	High   float64
	Web    bool
	Was    *Before
	Want   Direction

	Recipe *models.Appraisal
	Part   *Part
}

func (r Row) Recalled(known models.Appraisal, sameWords bool) (models.Appraisal, bool) {
	if r.Low > 0 || r.Told.Kcal > 0 || r.Told.Kcal100 > 0 {
		return known, false
	}
	if r.Told.silent() || r.Told.Partial {
		return known, sameWords
	}
	p := r.Told.kept(Portion{Appraisal: known}, r.weighedByNutrient())
	return p.Appraisal, p.Weighed || r.weighedByNutrient() && len(r.Told.Named) > 0 && p.of(r.Told.Named[0].Key) > 0
}

func (r Row) weighedByNutrient() bool { return r.Was == nil && !r.Packed }

type Sheet struct {
	Earlier string
	Said    string
	Photos  string
	Rows    []Row
	Want    Direction
}

type Portion struct {
	models.Appraisal
	Plain string
	Eaten float64
}

func (p Portion) total() float64 { return p.Grams * p.Kcal / 100 }

func (s Sheet) judged() bool {
	for _, r := range s.Rows {
		if r.Was != nil {
			return true
		}
	}
	return false
}

func (s Sheet) before() float64 {
	sum := 0.0
	for _, r := range s.Rows {
		if r.Was != nil {
			sum += r.Was.Kcal
		}
	}
	return sum
}

func (s Sheet) searched() []int {
	var out []int
	for i, r := range s.Rows {
		if r.Web {
			out = append(out, i)
		}
	}
	return out
}

func (s Sheet) text() string {
	var b strings.Builder
	if earlier := strings.TrimSpace(s.Earlier); earlier != "" {
		b.WriteString("## Что он писал раньше\n" + earlier + "\n\n")
	}
	if s.judged() {
		b.WriteString("## Что он ответил, увидев запись\n")
	} else {
		b.WriteString("## Что он написал сейчас\n")
	}
	b.WriteString(strings.TrimSpace(s.Said) + "\n\n")
	if photos := strings.TrimSpace(s.Photos); photos != "" {
		b.WriteString("## Что видно на его фото\n" + photos + "\n\n")
	}
	b.WriteString("## Строки\n")
	for i, r := range s.Rows {
		fmt.Fprintf(&b, "%d. %s\n", i+1, r.text())
	}
	if word, known := directionWords[s.Want]; known {
		fmt.Fprintf(&b, "\nВся запись (было %.0f ккал) %s.\n", s.before(), word)
	}
	return b.String()
}

func (t Told) text() []string {
	var out []string
	switch {
	case t.Grams > 0 && t.From != "":
		out = append(out, fmt.Sprintf("вес известен (%s): %.0f г", t.From, t.Grams))
	case t.Grams > 0:
		out = append(out, fmt.Sprintf("он назвал вес: %.0f г", t.Grams))
	case t.ML > 0:
		out = append(out, fmt.Sprintf("он назвал объём: %.0f мл, это %.0f г", t.ML, t.Poured))
	}
	if t.Partial && len(out) > 0 {
		out[0] += "; всё ли это съедено, реши по его словам и поставь съеденную долю в eaten"
	}
	if t.Phrase != "" {
		out = append(out, "этот вес он назвал так: «"+t.Phrase+"»")
	}
	for _, n := range t.Named {
		out = append(out, fmt.Sprintf("он назвал %.0f г %s", n.Grams, n.Word))
	}
	return out
}

func (r Row) text() string {
	var b strings.Builder
	b.WriteString(r.Name)
	if r.Brand != "" && !strings.Contains(strings.ToLower(r.Name), strings.ToLower(r.Brand)) {
		b.WriteString(" (" + r.Brand + ")")
	}
	if len(r.Flags) > 0 {
		b.WriteString(", " + strings.Join(r.Flags, ", "))
	}
	if r.Said != "" {
		b.WriteString(" — «" + r.Said + "»")
		if r.Told.ML > 0 && r.Told.Grams == 0 {
			fmt.Fprintf(&b, ", то есть %.0f мл", r.Told.ML)
		}
	}
	if r.Low > 0 && r.High > 0 {
		fmt.Fprintf(&b, "\n   факт: по фото вес от %.0f до %.0f г", r.Low, r.High)
	}
	for _, fact := range append(r.Told.text(), r.Facts...) {
		b.WriteString("\n   факт: " + fact)
	}
	if r.Was != nil && r.Was.Kcal > 0 {
		fmt.Fprintf(&b, "\n   было: %.0f г, %.0f ккал", r.Was.Grams, r.Was.Kcal)
		if r.Was.Why != "" {
			b.WriteString("; " + r.Was.Why)
		}
		if word, known := directionWords[r.Want]; known {
			b.WriteString("\n   он сказал: " + word)
		}
	}
	if r.Part != nil {
		b.WriteString(r.Part.text())
	}
	if r.Recipe != nil {
		fmt.Fprintf(&b, "\n   факт: состав известен, %.0f ккал на 100 г: оцени только порцию", r.Recipe.Kcal)
	}
	return b.String()
}
