package tools

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/PaulRychkov/motivation-bot/internal/agent/coreclient"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
	"github.com/PaulRychkov/motivation-bot/internal/core/tasksclient"
)

type gym struct{ told []models.WorkoutTold }

func (g *gym) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var in models.WorkoutTold
	_ = json.NewDecoder(r.Body).Decode(&in)
	g.told = append(g.told, in)
	after := models.WorkoutState{Record: keptRecord, Date: in.Date, Data: tasksclient.Workout{Title: "Грудь", Groups: in.Groups}}
	_ = json.NewEncoder(w).Encode(models.WorkoutSaved{After: after, Program: "Грудь и трицепс", Untold: []string{"Трицепс"}})
}

func gymDesk(t *testing.T, g *gym) *Static {
	t.Helper()
	srv := httptest.NewServer(g)
	t.Cleanup(srv.Close)
	now := time.Date(2026, 12, 14, 21, 0, 0, 0, time.FixedZone("UTC+5", 5*3600))
	return NewWorkoutTools(Scope{Core: coreclient.New(srv.URL), ChatID: 7, Now: func() time.Time { return now }, Told: now, Today: "2026-12-14"})
}

func TestAWorkoutIsRecordedExactlyAsTold(t *testing.T) {
	g := &gym{}
	out, err := do(t, gymDesk(t, g), "save_workout", `{"date":"вчера","started":"18:00","ended":"19:10","groups":[
		{"name":"Грудь","exercises":[{"name":"Жим лёжа","done":[{"weight":60,"reps":10,"times":3},{"weight":80,"reps":3,"kind":"max"}]},{"name":"Бабочка","sets":4,"done":[{"weight":45}]}]},
		{"name":"Плечи","partial":true,"note":"не помню сколько"}]}`)
	if err != nil {
		t.Fatal(err)
	}
	told := g.told[0]
	bench, fly := told.Groups[0].Exercises[0], told.Groups[0].Exercises[1]
	if told.Date != "2026-12-13" || told.StartedAt == nil || told.StartedAt.UTC().Format("15:04") != "13:00" || told.EndedAt == nil {
		t.Errorf("the day and the time: %+v", told)
	}
	if bench.Sets != 4 || len(bench.BySet) != 4 || bench.BySet[3].Kind != tasksclient.SetMax || bench.Partial {
		t.Errorf("bench %+v", bench)
	}
	if fly.Sets != 4 || len(fly.BySet) != 1 || !fly.Partial || told.Groups[0].Sets != 8 {
		t.Errorf("fly %+v, group %+v", fly, told.Groups[0])
	}
	if shoulders := told.Groups[1]; !shoulders.Partial || shoulders.Sets != 0 || shoulders.Skipped {
		t.Errorf("what he did not say was invented: %+v", shoulders)
	}
	contains(t, out, "Записано: тренировка", "Жим лёжа — 4 подхода, 3 раза по 60 кг × 10, 80 кг × 3 максимум", "Плечи: назвал не всё; его слова: не помню сколько", "Он не говорил о группах: Трицепс")
}

func TestAWorkoutWithImpossibleCountsIsRefused(t *testing.T) {
	g := &gym{}
	tool := gymDesk(t, g)
	for name, args := range map[string]string{
		"fewer sets than named": `{"date":"сегодня","groups":[{"name":"Грудь","exercises":[{"name":"Жим","sets":2,"done":[{"weight":60,"reps":10,"times":3}]}]}]}`,
		"more than a group has": `{"date":"сегодня","groups":[{"name":"Грудь","sets":3,"exercises":[{"name":"Жим","sets":4}]}]}`,
		"a hundred sets":        `{"date":"сегодня","groups":[{"name":"Грудь","exercises":[{"name":"Жим","done":[{"weight":60,"times":100}]}]}]}`,
		"nothing":               `{"date":"сегодня"}`,
	} {
		if _, err := do(t, tool, "save_workout", args); err == nil {
			t.Errorf("%s was recorded", name)
		}
	}
	if len(g.told) != 0 {
		t.Errorf("told %+v", g.told)
	}
}

func TestAQuestionIsShownOnlyWithLeave(t *testing.T) {
	k := &kitchen{}
	srv := httptest.NewServer(k)
	t.Cleanup(srv.Close)
	var asked string
	s := Scope{Core: coreclient.New(srv.URL), ChatID: 7, MayAsk: func(_ context.Context, question string) error {
		asked = question
		return errors.New("вопрос не показан: это есть в плане")
	}}
	if _, err := do(t, NewChoiceTool(s), ChoiceTool, `{"question":"Что завтра?","options":["Зал","Бег"]}`); err == nil || asked != "Что завтра? (Зал / Бег)" {
		t.Errorf("%v, asked %q", err, asked)
	}
	s.MayAsk = nil
	if out, err := do(t, NewChoiceTool(s), ChoiceTool, `{"question":"Что завтра?","options":["Зал","Бег"]}`); err != nil || !strings.Contains(out, "Вопрос показан") {
		t.Errorf("%q %v", out, err)
	}
}

func TestAPhotoIsFoundByTheNumberInTheLabel(t *testing.T) {
	var looked []string
	tool := NewPhotoTool([]string{"2d4faf13-0000-4000-8000-000000000000", "aa11bb22-0000-4000-8000-000000000000"}, func(_ context.Context, id, _ string) (string, error) {
		looked = append(looked, id[:8])
		return "чек", nil
	})
	if out, err := do(t, tool, "look_at_photo", `{"photo":"#AA11BB22"}`); err != nil || out != "чек" {
		t.Errorf("%q %v", out, err)
	}
	if _, err := do(t, tool, "look_at_photo", `{"photo":"ffffffff"}`); err == nil || !strings.Contains(err.Error(), "#2d4faf13, #aa11bb22") {
		t.Errorf("a wrong number: %v", err)
	}
	if _, err := do(t, tool, "look_at_photo", `{"photo":"1"}`); err == nil || !slices.Equal(looked, []string{"aa11bb22"}) {
		t.Errorf("a number too short: %v, looked %v", err, looked)
	}
}

func TestALongPageIsShownAroundTheWords(t *testing.T) {
	page := strings.Repeat("вода ", 4000) + "Донат 57 г, 257 ккал" + strings.Repeat(" вода", 4000)
	if got := pageText("Меню", page, "донат"); !strings.Contains(got, "257 ккал") || len([]rune(got)) > 3*fragmentRunes || !strings.HasPrefix(got, "«Меню»") {
		t.Errorf("%d runes: %.80s", len([]rune(got)), got)
	}
	if got := pageText("", page, "пицца"); !strings.Contains(got, "страница длиннее") {
		t.Errorf("a word that is not there: %.80s", got)
	}
	if got := pageText("", "коротко", "донат"); got != "коротко" {
		t.Errorf("%q", got)
	}
}

func TestFoundNumbersAreComparedWithTheirPages(t *testing.T) {
	web := Web{
		Search: func(context.Context, string) (string, error) {
			return "- карта — 527 470 ₸ — https://a.example/card\n- карта — 580 217 ₸ — https://b.example/card\n- карта — 600 000 ₸ — https://c.example/card\n- вышла в марте — https://d.example/news", nil
		},
		Page: func(_ context.Context, address string) (string, string, error) {
			if strings.Contains(address, "c.example") {
				return "", "", errors.New("503")
			}
			return "Видеокарта", "Цена 580 217 ₸, в корзину", nil
		},
	}
	out, _, err := web.Tools().Execute(context.Background(), "web_search", json.RawMessage(`{"query":"цена карты"}`))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(out, "\n")
	for i, want := range []string{"НЕТ 527 470 ₸, а есть: «Видеокарта Цена 580 217 ₸", "числа на ней есть", "не открылась"} {
		if !strings.Contains(strings.Join(lines, "\n"), want) {
			t.Errorf("%d: %q is not in\n%s", i, want, out)
		}
	}
	if !strings.HasSuffix(out, "https://d.example/news") {
		t.Errorf("a line without numbers got a verdict:\n%s", out)
	}
}
