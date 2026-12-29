package appraise

import (
	"fmt"

	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

const (
	partNote = "%s: было %.0f г, стало %.0f г, остальное в блюде не менялось"
	partRule = "\n   меняется только часть «%s»: «%s». Остальное не трогай. В part напиши was — сколько граммов этой части сидит в прежней строке, now — сколько её было на самом деле, и состав этой части на 100 г; grams и прочие поля — вся строка после этого изменения."
)

type Part struct {
	Name  string
	Said  string
	Grams float64
	Dish  models.Appraisal
}

type partAnswered struct {
	Was     float64 `json:"was"`
	Now     float64 `json:"now"`
	Kcal    float64 `json:"kcal100"`
	Protein float64 `json:"protein100"`
	Fat     float64 `json:"fat100"`
	Carbs   float64 `json:"carbs100"`
	Fiber   float64 `json:"fiber100"`
	Alcohol float64 `json:"alcohol100"`
}

func (p Part) text() string {
	text := fmt.Sprintf(partRule, p.Name, p.Said)
	if p.Grams > 0 {
		text += fmt.Sprintf(" Он назвал вес этой части: now = %.0f.", p.Grams)
	}
	return text
}

func (p Part) now(a partAnswered) float64 {
	if p.Grams > 0 {
		return p.Grams
	}
	return max(0, a.Now)
}

func (p Part) faults(a partAnswered, want Direction) []string {
	var out []string
	add := func(format string, args ...any) { out = append(out, fmt.Sprintf(format, args...)) }
	now := p.now(a)
	if a.Was <= 0 || a.Was > p.Dish.Grams*(1+weightApart) {
		add("part.was — сколько граммов части в прежней строке, от 1 до %.0f", p.Dish.Grams)
	}
	if p.Dish.Grams-a.Was+now <= 0 {
		add("part — только часть блюда, вся строка из неё состоять не перестаёт")
	}
	if want == Lower && now >= a.Was || want == Higher && now <= a.Was {
		add("он сказал, что %s, а part.was %.0f и part.now %.0f", directionWords[want], a.Was, now)
	}
	return append(out, Impossible(a.composition())...)
}

func (a partAnswered) composition() models.Appraisal {
	return models.Appraisal{Kcal: a.Kcal, Protein: a.Protein, Fat: a.Fat, Carbs: a.Carbs, Fiber: a.Fiber, Alcohol: a.Alcohol}
}

func (p Part) applied(a partAnswered) Portion {
	dish, part := p.Dish, a.composition()
	was := min(max(a.Was, 0), dish.Grams)
	now := p.now(a)
	if dish.Grams-was+now <= 0 {
		return Portion{Appraisal: dish}
	}
	out := dish
	if !dish.Weighed {
		out.Grams = dish.Grams - was + now
		out.Low, out.High = dish.Low*out.Grams/dish.Grams, dish.High*out.Grams/dish.Grams
	}
	mixed := func(whole, one float64) float64 {
		total := whole*dish.Grams + one*(now-was)
		if dish.Weighed && dish.Grams > was {
			rest := max(0, (whole*dish.Grams-one*was)/(dish.Grams-was))
			total -= rest * (now - was)
		}
		return max(0, total) / out.Grams
	}
	out.Kcal, out.Protein, out.Fat = mixed(dish.Kcal, part.Kcal), mixed(dish.Protein, part.Protein), mixed(dish.Fat, part.Fat)
	out.Carbs, out.Fiber = mixed(dish.Carbs, part.Carbs), mixed(dish.Fiber, part.Fiber)
	out.Alcohol = mixed(dish.Alcohol, part.Alcohol)
	out.Why, out.Named = fmt.Sprintf(partNote, p.Name, was, now), nil
	return Portion{Appraisal: out}
}
