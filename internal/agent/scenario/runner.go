package scenario

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// Result is how one scenario went.
type Result struct {
	Name     string
	Turns    []Turn
	Problems []string
}

// Passed reports whether every check of the scenario held.
func (r Result) Passed() bool { return len(r.Problems) == 0 }

// Run plays the scenarios on the stack. With ideal set, each scenario gets the scripted model; otherwise the
// stack's own model answers. Run stops early when ctx is done.
func Run(ctx context.Context, s *Stack, scenarios []Scenario, ideal bool, progress func(Result)) []Result {
	var out []Result
	for _, sc := range scenarios {
		if ctx.Err() != nil {
			break
		}
		r := runOne(ctx, s, sc, ideal)
		if progress != nil {
			progress(r)
		}
		out = append(out, r)
	}
	return out
}

func runOne(ctx context.Context, s *Stack, sc Scenario, ideal bool) Result {
	r := Result{Name: sc.Name}
	if ideal {
		s.SetLLM(NewIdeal(sc))
	}
	if err := s.Begin(ctx, sc.Setup); err != nil {
		r.Problems = append(r.Problems, "подготовка: "+err.Error())
		return r
	}
	s.SetPomodoroDown(sc.PomodoroDown)
	defer s.SetPomodoroDown(false)
	for _, spec := range sc.Turns {
		if spec.Before != nil {
			if err := spec.Before(ctx, s); err != nil {
				r.Problems = append(r.Problems, "подготовка: "+err.Error())
				return r
			}
		}
		turnCtx, cancel := context.WithTimeout(ctx, 4*time.Minute)
		t := s.Say(turnCtx, spec.Say)
		cancel()
		r.Turns = append(r.Turns, t)
		prefix := fmt.Sprintf("«%s»: ", spec.Say)
		for _, p := range turnProblems(spec, t) {
			r.Problems = append(r.Problems, prefix+p)
		}
		if spec.Check != nil {
			if err := spec.Check(ctx, s, t); err != nil {
				r.Problems = append(r.Problems, prefix+err.Error())
			}
		}
	}
	return r
}

// turnProblems are the checks every turn must pass: an answer came and no tool failed unless the scenario is
// about a failure.
func turnProblems(spec TurnSpec, t Turn) []string {
	var p []string
	if t.Err != nil {
		p = append(p, "ошибка обработки: "+t.Err.Error())
	}
	reply := strings.TrimSpace(t.Reply)
	if reply == "" {
		p = append(p, "бот ничего не ответил: "+heldBack(t))
	} else if strings.TrimSpace(t.Posted) == "" {
		p = append(p, "бот только поправил сообщение выше, под словами Павла ничего нового: "+oneLine(reply, 300))
	}
	if !spec.ToolErrorsOK {
		for _, c := range t.Calls {
			if c.Failed() {
				p = append(p, fmt.Sprintf("инструмент %s вернул ошибку: %s; вызов: %s", c.Name, truncate(c.Result, 200), truncate(fmt.Sprint(c.Args), 1500)))
			}
		}
	}
	return p
}

func heldBack(t Turn) string {
	var needs []string
	for _, n := range t.Order.Needs {
		needs = append(needs, n.Must+" ["+n.Check+" "+n.Tool+"]")
	}
	said := []string{"задание: " + t.Order.Task, "требования: " + strings.Join(needs, "; "), "причина: " + t.Order.LastReason}
	if n := len(t.Order.Rejected); n > 0 {
		said = append(said, "последний отклонённый: "+t.Order.Rejected[n-1])
	}
	return truncate(strings.Join(said, " | "), 1200)
}

// Report is a readable table of the results.
func Report(results []Result) string {
	var b strings.Builder
	passed := 0
	for _, r := range results {
		mark := "OK  "
		if r.Passed() {
			passed++
		} else {
			mark = "FAIL"
		}
		b.WriteString(fmt.Sprintf("%s %s\n", mark, r.Name))
		for _, t := range r.Turns {
			var calls []string
			for _, c := range t.Calls {
				calls = append(calls, c.shown())
			}
			b.WriteString(fmt.Sprintf("     > %s\n     < %s\n     tools: [%s], %.1fs\n", t.Say, oneLine(t.Reply, 300), strings.Join(calls, ", "), t.Elapsed.Seconds()))
		}
		for _, p := range r.Problems {
			b.WriteString("     ! " + p + "\n")
		}
	}
	b.WriteString(fmt.Sprintf("\nпройдено %d из %d\n", passed, len(results)))
	return b.String()
}

func oneLine(s string, max int) string {
	return truncate(strings.Join(strings.Fields(s), " "), max)
}

func truncate(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max]) + "…"
}
