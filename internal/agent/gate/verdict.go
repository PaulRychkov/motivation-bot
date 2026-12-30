package gate

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
)

const (
	fromNowhere = "none"
	byWords     = "words"

	undoneReason   = "Не сделано: %s"
	unaskedReason  = "Сделано не то, о чём он просил: %s"
	baselessReason = "Неверно или без основания: «%s»"
	extraReason    = "Он об этом не спрашивал, убери: «%s»"
)

var errNothingWeighed = errors.New("в проверке нет ни одной просьбы и ни одного утверждения")

type wish struct {
	What string `json:"what"`
	By   string `json:"by"`
	Done *bool  `json:"done"`
	Told bool   `json:"told"`
	Why  string `json:"why"`
}

type change struct {
	Did   string `json:"did"`
	Asked string `json:"asked"`
	OK    *bool  `json:"ok"`
}

type claim struct {
	Says  string `json:"says"`
	From  string `json:"from"`
	Proof string `json:"proof"`
	OK    *bool  `json:"ok"`
}

type verdict struct {
	Asks    []wish   `json:"asks"`
	Changes []change `json:"changes"`
	Claims  []claim  `json:"claims"`
	Extra   []string `json:"extra"`
}

type Weighed struct {
	Undone   []string
	Unasked  []string
	Baseless []string
	Extra    []string
	missing  []string
	idle     bool
	doubtful []string
}

func (v verdict) check() error {
	if len(v.Asks) == 0 && len(v.Claims) == 0 {
		return errNothingWeighed
	}
	return nil
}

func Weigh(ctx context.Context, ask Ask, model, prompt, matter string) (Weighed, error) {
	got, err := askObject[verdict](ctx, ask, model, PurposeJudge, prompt, matter)
	if err != nil {
		return Weighed{}, err
	}
	return got.weighed(), nil
}

func (v verdict) weighed() Weighed {
	var out Weighed
	for _, w := range v.Asks {
		if denied(w.Done) {
			out.Undone = append(out.Undone, fmt.Sprintf(undoneReason, explained(w.What, w.Why)))
			if what := strings.TrimRight(strings.TrimSpace(w.What), ".;"); what != "" {
				out.missing = append(out.missing, what)
			}
			out.idle = out.idle || w.By != byWords && !w.Told
		}
	}
	for _, c := range v.Changes {
		if denied(c.OK) {
			out.Unasked = append(out.Unasked, fmt.Sprintf(unaskedReason, explained(c.Did, c.Asked)))
		}
	}
	for _, c := range v.Claims {
		if says := unquoted(c.Says); says != "" && (denied(c.OK) || c.From == fromNowhere) {
			out.Baseless = append(out.Baseless, explained(fmt.Sprintf(baselessReason, says), c.Proof))
			out.doubtful = append(out.doubtful, says)
		}
	}
	for _, e := range v.Extra {
		if e = unquoted(e); e != "" {
			out.Extra = append(out.Extra, e)
		}
	}
	return out
}

func (w Weighed) Reasons() []string {
	out := slices.Concat(w.Undone, w.Unasked, w.Baseless)
	for _, e := range w.Extra {
		out = append(out, fmt.Sprintf(extraReason, e))
	}
	return out
}

func denied(ok *bool) bool { return ok != nil && !*ok }

func explained(what, why string) string {
	what, why = strings.TrimRight(strings.TrimSpace(what), ".;"), strings.TrimSpace(why)
	switch {
	case why == "":
		return what
	case what == "":
		return why
	}
	return what + " — " + why
}

func unquoted(text string) string { return strings.Trim(strings.TrimSpace(text), "«»\"") }
