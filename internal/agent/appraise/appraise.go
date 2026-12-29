package appraise

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"go.uber.org/zap"

	"github.com/PaulRychkov/motivation-bot/internal/agent/openrouter"
	"github.com/PaulRychkov/motivation-bot/internal/agent/printed"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

type Ask func(ctx context.Context, purpose string, req openrouter.ChatRequest) (openrouter.Message, error)

type Appraiser struct {
	Ask    Ask
	Model  string
	Prompt string
	Place  string
	Page   func(ctx context.Context, address string) (title, text string, err error)
	Log    *zap.Logger

	Patience time.Duration
	Grace    time.Duration
}

const (
	Opinions        = 3
	opinionsEnough  = 2
	opinionTries    = 2
	answerTokens    = 12000
	defaultPatience = 100 * time.Second
	defaultGrace    = 12 * time.Second
	searchTool      = "vercel:parallel_search"
	searchMode      = "fast"

	purposeAppraise = "Оцениваю порции и состав"
	purposeRecheck  = "Исправляю ошибки в оценке порций"
	purposeSearch   = "Ищу в интернете вес и калорийность"

	onlyRows     = "Ответ не разобран. Верни один JSON-объект по схеме, в items ровно %d объектов в том же порядке, без текста вокруг."
	faultsRule   = "В ответе ошибки:\n%s\nИсправь эти строки, остальные не меняй, и верни весь JSON-объект заново, все %d строк."
	searchRule   = "\nИнтернет: найди вес порции и калорийность только для строк %s — в меню этой кофейни или кафе либо у производителя. Одного запроса на строку хватает. Остальные строки не ищи: это обычная еда. Страница — подсказка: оптовая упаковка, рецепт на всю форму или чужой размер не подходят. Адрес страницы, на которую опирался, поставь в source."
	placeRule    = " Часовой пояс человека: %s. Меню и страницы бери для его страны, другие — только если таких нет."
	weighedState = "вес он назвал до готовки (%s), состав взят для него; "
)

var (
	errUnreadable = errors.New("оценка порций не разобрана")
	perHundred    = regexp.MustCompile(`(?:[~≈]\s?)?\d+(?:[.,]\d+)?(\s*ккал\s*(?:на|/)\s*100\s*(?:г|мл))`)
)

type answered struct {
	N       int     `json:"n"`
	Grams   float64 `json:"grams"`
	Low     float64 `json:"low"`
	High    float64 `json:"high"`
	Kcal100 float64 `json:"kcal100"`
	Protein float64 `json:"protein100"`
	Fat     float64 `json:"fat100"`
	Carbs   float64 `json:"carbs100"`
	Fiber   float64 `json:"fiber100"`
	Alcohol float64 `json:"alcohol100"`
	Kcal    float64 `json:"kcal"`
	Plain   string  `json:"plain"`
	Why     string  `json:"why"`
	Source  string  `json:"source"`
	Eaten   float64 `json:"eaten"`
	State   string  `json:"weighed_as"`

	Part partAnswered `json:"part"`
}

func (a answered) portion() Portion {
	return Portion{
		Appraisal: models.Appraisal{
			Grams: a.Grams, Low: a.Low, High: a.High, Kcal: a.Kcal100, Protein: a.Protein, Fat: a.Fat, Carbs: a.Carbs, Fiber: a.Fiber, Alcohol: a.Alcohol,
			Why: a.reason(), Source: page(a.Source),
		},
		Plain: strings.TrimSpace(a.Plain),
		Eaten: a.Eaten,
	}
}

func (a answered) reason() string {
	why, state := strings.TrimSpace(a.Why), strings.TrimSpace(a.State)
	if state == "" {
		return why
	}
	return fmt.Sprintf(weighedState, state) + why
}

func page(source string) string {
	source = strings.TrimSpace(source)
	if strings.HasPrefix(source, "http://") || strings.HasPrefix(source, "https://") {
		return source
	}
	return ""
}

func (a *Appraiser) patience() time.Duration { return cmp.Or(a.Patience, defaultPatience) }

func (a *Appraiser) grace() time.Duration { return cmp.Or(a.Grace, defaultGrace) }

func (a *Appraiser) logger() *zap.Logger {
	if a.Log != nil {
		return a.Log
	}
	return zap.NewNop()
}

type opinion struct {
	portions []Portion
	searched bool
	err      error
}

func (a *Appraiser) Appraise(ctx context.Context, sheet Sheet) ([]Portion, error) {
	if len(sheet.Rows) == 0 {
		return nil, nil
	}
	ctx, cancel := context.WithTimeout(ctx, a.patience())
	defer cancel()
	searching := len(sheet.searched()) > 0
	heard := make(chan opinion, Opinions+1)
	start := func(searched bool) {
		go func() {
			portions, err := a.opinion(ctx, sheet, searched)
			heard <- opinion{portions: portions, searched: searched, err: err}
		}()
	}
	for range Opinions {
		start(false)
	}
	if searching {
		start(true)
	}
	own, found, err := a.gather(ctx, heard, searching)
	if len(own) == 0 && found == nil {
		return nil, err
	}
	if len(own) == 0 {
		own = [][]Portion{unsourced(found)}
	}
	out := backed(middle(own), sheet.Rows)
	if found != nil {
		for _, i := range sheet.searched() {
			if a.confirmed(ctx, found[i]) {
				out[i] = found[i]
			}
		}
	}
	return explained(sheet.agreed(out)), nil
}

func (a *Appraiser) confirmed(ctx context.Context, p Portion) bool {
	if p.Source == "" || a.Page == nil {
		return false
	}
	_, text, err := a.Page(ctx, p.Source)
	if err != nil {
		a.logger().Info("страница продукта не открылась", zap.String("source", p.Source), zap.Error(err))
		return false
	}
	holds, _ := printed.HoldsEnergy(text, p.Kcal)
	if !holds {
		a.logger().Info("на странице нет такой калорийности", zap.String("source", p.Source), zap.Float64("kcal", p.Kcal))
	}
	return holds
}

func backed(portions []Portion, rows []Row) []Portion {
	for i, p := range portions {
		if p.Source != "" && !slices.ContainsFunc(rows[i].Facts, func(fact string) bool { return strings.Contains(fact, p.Source) }) {
			portions[i].Source = ""
		}
	}
	return portions
}

func unsourced(portions []Portion) []Portion {
	out := slices.Clone(portions)
	for i := range out {
		out[i].Source = ""
	}
	return out
}

func (a *Appraiser) gather(ctx context.Context, heard <-chan opinion, searching bool) (own [][]Portion, found []Portion, err error) {
	left := Opinions
	if searching {
		left++
	}
	var late <-chan time.Time
	for left > 0 {
		select {
		case o := <-heard:
			left--
			switch {
			case o.err != nil:
				err = errors.Join(err, o.err)
				a.logger().Warn("оценка порций не получена", zap.Bool("searched", o.searched), zap.Error(o.err))
			case o.searched:
				found = o.portions
			default:
				own = append(own, o.portions)
			}
			if late == nil && len(own) >= opinionsEnough && (!searching || found != nil) {
				late = time.After(a.grace())
			}
		case <-late:
			return own, found, nil
		case <-ctx.Done():
			return own, found, errors.Join(err, ctx.Err())
		}
	}
	return own, found, err
}

func (a *Appraiser) opinion(ctx context.Context, sheet Sheet, searched bool) ([]Portion, error) {
	text, purpose := sheet.text(), purposeAppraise
	req := openrouter.ChatRequest{Model: a.Model, MaxTokens: answerTokens}
	if searched {
		rows := sheet.searched()
		text += fmt.Sprintf(searchRule, numbered(rows))
		if a.Place != "" {
			text += fmt.Sprintf(placeRule, a.Place)
		}
		names := make([]string, len(rows))
		for i, row := range rows {
			names[i] = sheet.Rows[row].Name
		}
		purpose = purposeSearch + ": " + strings.Join(names, ", ")
		req.Tools = []openrouter.Tool{openrouter.ServerTool(searchTool, map[string]any{"mode": searchMode})}
	}
	req.Messages = []openrouter.Message{{Role: "system", Content: a.Prompt}, {Role: "user", Content: text}}
	var last []answered
	var failure error
	for range opinionTries {
		reply, err := a.Ask(ctx, purpose, req)
		if err != nil {
			failure = err
			continue
		}
		rows, err := read(reply.Content, len(sheet.Rows))
		if err != nil {
			failure = err
			req.Messages = append(req.Messages, openrouter.Message{Role: "user", Content: fmt.Sprintf(onlyRows, len(sheet.Rows))})
			continue
		}
		last = rows
		faults := sheet.faults(rows)
		if len(faults) == 0 {
			break
		}
		a.logger().Info("в оценке порций ошибки", zap.Strings("faults", faults))
		purpose, req.Tools = purposeRecheck, nil
		req.Messages = append(req.Messages,
			openrouter.Message{Role: "assistant", Content: reply.Content},
			openrouter.Message{Role: "user", Content: fmt.Sprintf(faultsRule, "- "+strings.Join(faults, "\n- "), len(sheet.Rows))},
		)
	}
	if last == nil {
		return nil, failure
	}
	out := make([]Portion, len(last))
	for i, row := range last {
		out[i] = row.settled(sheet.Rows[i])
	}
	return out, nil
}

func numbered(rows []int) string {
	out := make([]string, len(rows))
	for i, row := range rows {
		out[i] = strconv.Itoa(row + 1)
	}
	return strings.Join(out, ", ")
}

func read(text string, want int) ([]answered, error) {
	for at := strings.IndexByte(text, '{'); at >= 0; {
		var body struct {
			Items []answered `json:"items"`
		}
		if json.NewDecoder(strings.NewReader(text[at:])).Decode(&body) == nil && len(body.Items) > 0 {
			return inOrder(body.Items, want)
		}
		next := strings.IndexByte(text[at+1:], '{')
		if next < 0 {
			break
		}
		at += next + 1
	}
	return nil, errUnreadable
}

func inOrder(items []answered, want int) ([]answered, error) {
	if len(items) != want {
		return nil, fmt.Errorf("%w: строк %d вместо %d", errUnreadable, len(items), want)
	}
	slices.SortStableFunc(items, func(x, y answered) int { return cmp.Compare(x.N, y.N) })
	for _, it := range items {
		if it.Grams <= 0 {
			return nil, fmt.Errorf("%w: у строки %d нет веса", errUnreadable, it.N)
		}
	}
	return items, nil
}

func (s Sheet) faults(rows []answered) []string {
	var out []string
	total := 0.0
	for i, row := range rows {
		for _, fault := range row.faults(s.Rows[i]) {
			out = append(out, fmt.Sprintf("строка %d, %s: %s", i+1, s.Rows[i].Name, fault))
		}
		if s.Rows[i].Part != nil {
			total += row.settled(s.Rows[i]).total()
		} else {
			total += row.portion().total()
		}
	}
	if total > dayKcalMost {
		out = append(out, fmt.Sprintf("всего %.0f ккал: столько за день не съесть", total))
	}
	if before := s.before(); before > 0 && !moved(total, before, s.Want) {
		out = append(out, fmt.Sprintf("вся запись: было %.0f ккал, он сказал, что %s, а стало %.0f", before, directionWords[s.Want], total))
	}
	return out
}

func middle(opinions [][]Portion) []Portion {
	out := make([]Portion, len(opinions[0]))
	for i := range out {
		row := make([]Portion, len(opinions))
		for k, o := range opinions {
			row[k] = o[i]
		}
		slices.SortFunc(row, func(x, y Portion) int { return cmp.Compare(x.total(), y.total()) })
		out[i] = row[(len(row)-1)/2]
	}
	return out
}

func explained(portions []Portion) []Portion {
	for i, p := range portions {
		if found := perHundred.FindAllStringSubmatchIndex(p.Why, -1); len(found) == 1 {
			at := found[0]
			portions[i].Why = p.Why[:at[0]] + fmt.Sprintf("%.0f", p.Kcal) + p.Why[at[2]:]
		}
	}
	return portions
}

func (s Sheet) agreed(portions []Portion) []Portion {
	total, weighed := 0.0, 0.0
	for _, p := range portions {
		total += p.total()
		if p.Weighed {
			weighed += p.total()
		}
	}
	before := s.before()
	if before <= 0 || moved(total, before, s.Want) {
		return portions
	}
	want, free := before*shifted(s.Want), total-weighed
	for i, p := range portions {
		switch {
		case free > 0 && want > weighed && !p.Weighed:
			portions[i] = p.weighing(p.Grams * (want - weighed) / free)
		case free <= 0 || want <= weighed:
			portions[i] = p.energised(p.Kcal * want / total)
		}
	}
	return portions
}
