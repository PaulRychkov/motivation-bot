package tools

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/PaulRychkov/motivation-bot/internal/agent/printed"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
	"github.com/PaulRychkov/motivation-bot/internal/portion"
)

const (
	weightWords   = "его слова"
	weightShot    = "упаковка на фото"
	weightPack    = "упаковка по странице продукта"
	weightCounted = "посчитано из его слов"
	weightPhoto   = "на глаз по фото"
	weightUsual   = "обычная порция"
	weightGuided  = "обычная порция с поправкой на его слова"
	weightPart    = "изменён по его словам о части «%s»"
	weightTotal   = "подогнан под названный им итог"
	weightByKcal  = "пересчитан под названные им калории"
	fromRecord    = "прежняя запись %s"
	foodPage      = "страница %s"
	foodShot      = "этикетка на фото"
	foodWords     = "его слова"
	foodTable     = "справочник, «%s»"
	foodNamed     = ", названные им числа — с его слов"
	foodShifted   = "изменён по его словам"
	sameFigure    = 0.05
)

func (s Scope) photos() string {
	if s.Recognized == nil {
		return ""
	}
	return s.Recognized()
}

func heardIn(text string, figure float64) bool {
	if figure <= 0 {
		return false
	}
	written := printed.Of(text)
	if written.Has(figure) || written.Has(figure/thousand) {
		return true
	}
	tables, err := portion.DefaultTables()
	return err == nil && slices.Contains(tables.Numbers(text), figure)
}

func nearly(a, b float64) bool { return b > 0 && math.Abs(a-b) <= sameFigure*b }

func portionsOf(grams, one float64) bool {
	if one <= 0 {
		return false
	}
	count := math.Round(grams / one)
	return count >= 1 && nearly(grams, count*one)
}

func (s Scope) attribute(rows []foodRow) {
	for i := range rows {
		r := &rows[i]
		if !r.judged || r.item.Appraisal == nil {
			continue
		}
		a := *r.item.Appraisal
		a.WeightFrom, a.FoodFrom = s.weightFrom(r, a), s.foodFrom(r, &a)
		a.WholeOne = wholeBefore(r.before, a)
		if len(a.Named) > 0 && !strings.HasSuffix(a.FoodFrom, foodNamed) {
			a.FoodFrom += foodNamed
		}
		r.item.Appraisal = &a
	}
}

func kcalIsHis(a models.Appraisal) bool { return slices.Contains(a.Named, portion.Kcal) }

func wholeBefore(before *models.Appraisal, a models.Appraisal) float64 {
	switch {
	case before == nil || !kcalIsHis(a):
		return 0
	case before.WeightFrom == weightPack:
		return before.Grams
	}
	return before.WholeOne
}

func (s Scope) weightFrom(r *foodRow, a models.Appraisal) string {
	if r.part != nil {
		return fmt.Sprintf(weightPart, r.part.Name)
	}
	if r.before != nil && r.before.WeightFrom != "" && math.Round(r.before.Grams) == math.Round(a.Grams) {
		return r.before.WeightFrom
	}
	figure, label := cmp.Or(r.told.Grams, r.told.ML), r.item.Label
	switch {
	case figure > 0 && r.derived:
		return weightCounted
	case figure > 0 && heardIn(s.hisWords(), figure):
		return weightWords
	case figure > 0 && heardIn(s.photos(), figure):
		return weightShot
	case figure > 0:
		return weightCounted
	case r.before != nil && kcalIsHis(a) && !a.Weighed:
		return weightByKcal
	case r.recalled != "":
		return fmt.Sprintf(fromRecord, dayWords(r.recalled))
	case label.Source != "" && (portionsOf(a.Grams, label.Pack) || portionsOf(a.Grams, label.Piece)):
		return weightPack
	case a.Weighed && heardIn(s.photos(), a.Grams):
		return weightShot
	case portion.Mentions(r.item.Name, portion.ContentWords(s.photos())):
		return weightPhoto
	case r.item.Amount != "":
		return weightGuided
	}
	return weightUsual
}

func (s Scope) foodFrom(r *foodRow, a *models.Appraisal) string {
	if r.before != nil && r.before.FoodFrom != "" && nearly(a.Kcal, r.before.Kcal) {
		a.Source = cmp.Or(a.Source, r.before.Source)
		return r.before.FoodFrom
	}
	page := func(address string) string {
		a.Source = address
		return fmt.Sprintf(foodPage, address)
	}
	switch {
	case r.recipe != nil && r.recipe.Source != "":
		return page(r.recipe.Source)
	case r.borrowed != "":
		return fmt.Sprintf(fromRecord, dayWords(r.borrowed))
	case r.recipe != nil && heardIn(s.photos(), r.recipe.Kcal):
		return foodShot
	case r.recipe != nil && heardIn(s.hisWords(), r.recipe.Kcal):
		return foodWords
	case r.recalled != "":
		return fmt.Sprintf(fromRecord, dayWords(r.recalled))
	case r.known != nil && r.known.Appraisal != nil && nearly(a.Kcal, r.known.Appraisal.Kcal):
		return fmt.Sprintf(fromRecord, dayWords(r.known.Date))
	case r.item.Label.Source != "" && nearly(a.Kcal, r.item.Per100[portion.Kcal]):
		return page(r.item.Label.Source)
	case r.want != "" && a.Source == r.item.Label.Source && a.Source != "":
		return foodShifted
	case a.Source != "":
		return page(a.Source)
	}
	if tables, err := portion.DefaultTables(); err == nil {
		if dish, found := tables.Reference(r.item.Name); found && nearly(a.Kcal, dish.Per100[portion.Kcal]) {
			return fmt.Sprintf(foodTable, dish.NameRU)
		}
	}
	return portion.FoodGuess
}
