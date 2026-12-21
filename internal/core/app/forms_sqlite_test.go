package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/PaulRychkov/motivation-bot/internal/contracts"
	"github.com/PaulRychkov/motivation-bot/internal/core/forms"
	"github.com/PaulRychkov/motivation-bot/internal/core/logic"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
	"github.com/PaulRychkov/motivation-bot/internal/core/tasksclient"
	"github.com/PaulRychkov/motivation-bot/internal/kafkax"
)

type fakeTasks struct {
	mu       sync.Mutex
	records  map[string]tasksclient.Record
	off      map[string]bool
	measured int
	broken   bool
}

const (
	fakeProgram = `{"title":"Сплит","days":[{"title":"Спина","groups":[{"name":"Спина","sets":7}]},{"title":"Бицепс","groups":[
		{"name":"Бицепс","sets":6,"exercises":[{"name":"Подъём штанги","weight":30}]},{"name":"Квадрицепс","sets":6},{"name":"Задняя дельта","sets":3}]}]}`
	fakeExercises = `[{"group":"Бицепс","times":1,"exercises":[{"name":"Подъём штанги","times":2,"last":{"date":"2026-12-10","weight":32.5,"reps":8}},{"name":"Молотки","times":1}]},
		{"group":"Квадрицепс","times":1,"exercises":[{"name":"Приседания","times":1}]},{"group":"Грудь","times":1,"exercises":[{"name":"Жим лёжа","times":1}]}]`
	fakeFoods = `[{"id":"1","name":"Гречка варёная","match":1,"per_100":{"kcal":92,"protein":3.4,"iron":0.8}},{"id":"2","name":"Гречка сухая","match":0.6,"per_100":{"kcal":343}}]`
)

func newFakeTasks(t *testing.T, a *App) *fakeTasks {
	t.Helper()
	f := &fakeTasks{records: map[string]tasksclient.Record{}, off: map[string]bool{}}
	srv := httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(srv.Close)
	a.Tasks = tasksclient.New(srv.URL)
	return f
}

func (f *fakeTasks) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	path := strings.TrimPrefix(r.URL.Path, "/api/v1")
	reply := func(v any) { _ = json.NewEncoder(w).Encode(v) }
	kind, id, _ := strings.Cut(strings.TrimPrefix(path, "/records/"), "/")
	switch {
	case path == "/features":
		list := []map[string]any{}
		for _, key := range []string{featureSport, featureSurvey, featureWeights} {
			list = append(list, map[string]any{"key": key, "active": !f.off[key]})
		}
		reply(list)
	case path == "/sport/summary":
		reply(map[string]any{"program": map[string]any{"id": "p1", "data": json.RawMessage(fakeProgram)}, "planned": []map[string]any{{"date": "2099-01-01", "program_day": 1}}})
	case path == "/sport/exercises":
		_, _ = w.Write([]byte(fakeExercises))
	case path == "/nutrition/foods" && strings.Contains(strings.ToLower(r.URL.Query().Get("q")), "гречка"):
		_, _ = w.Write([]byte(fakeFoods))
	case path == "/nutrition/foods":
		_, _ = w.Write([]byte(`[]`))
	case path == "/nutrition/dishes":
		_, _ = w.Write([]byte(`[{"title":"Овсянка","total":{"kcal":350},"items":[{"name":"Овсянка","grams":250,"nutrients":{"kcal":350}}]}]`))
	case path == "/sport/measured":
		f.measured++
		var in tasksclient.MeasuredWorkout
		_ = json.NewDecoder(r.Body).Decode(&in)
		kept, known := f.records[in.ID]
		if !known {
			data, _ := json.Marshal(map[string]any{"type": in.Type, "status": "measured", "started_at": in.StartedAt, "ended_at": in.EndedAt, "calories": 210})
			kept = tasksclient.Record{ID: in.ID, Kind: "workout", Date: in.StartedAt.In(time.FixedZone("", 5*3600)).Format("2006-01-02"), Data: data}
			f.records[in.ID] = kept
		}
		reply(kept)
	case id == "" && r.Method == http.MethodGet:
		list := []tasksclient.Record{}
		for _, rec := range f.records {
			if rec.Kind == kind && rec.Date >= r.URL.Query().Get("from") && rec.Date <= r.URL.Query().Get("to") {
				list = append(list, rec)
			}
		}
		reply(list)
	case r.Method == http.MethodGet && id != "":
		kept, known := f.records[id]
		if !known || kept.Kind != kind {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		reply(kept)
	case r.Method == http.MethodPut && f.broken:
		w.WriteHeader(http.StatusInternalServerError)
	case r.Method == http.MethodPut:
		var in struct {
			Date string          `json:"date"`
			At   *time.Time      `json:"at"`
			Data json.RawMessage `json:"data"`
		}
		_ = json.NewDecoder(r.Body).Decode(&in)
		f.records[id] = tasksclient.Record{ID: id, Kind: kind, Date: in.Date, At: in.At, Data: in.Data}
		reply(f.records[id])
	case r.Method == http.MethodDelete:
		delete(f.records, id)
		w.WriteHeader(http.StatusNoContent)
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func (f *fakeTasks) only(t *testing.T, kind string, out any) tasksclient.Record {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	var found []tasksclient.Record
	for _, r := range f.records {
		if r.Kind == kind {
			found = append(found, r)
		}
	}
	if len(found) != 1 {
		t.Fatalf("%d records of %s, want one", len(found), kind)
	}
	if err := json.Unmarshal(found[0].Data, out); err != nil {
		t.Fatal(err)
	}
	return found[0]
}

func formsApp(t *testing.T) (*App, *recordingSender, *fakeTasks) {
	a := sqliteApp(t, "")
	sender := &recordingSender{}
	a.Prod = sender
	return a, sender, newFakeTasks(t, a)
}

func act(t *testing.T, a *App, id uuid.UUID, acts ...string) models.FormCard {
	t.Helper()
	var card models.FormCard
	for _, one := range acts {
		raw, _ := json.Marshal(contracts.TgUpdate{ChatID: testChatID, CallbackID: "1", CallbackData: forms.Callback(id.String(), one)})
		if err := a.HandleTgUpdate(context.Background(), raw); err != nil {
			t.Fatalf("%q: %v", one, err)
		}
	}
	card, err := a.FormByID(context.Background(), testChatID, id)
	if err != nil {
		t.Fatal(err)
	}
	return card
}

func TestSurveyAfterAMeasuredWorkout(t *testing.T) {
	a, sender, tasks := formsApp(t)
	ctx := context.Background()
	p, err := a.ProfileByChatID(ctx, testChatID)
	if err != nil {
		t.Fatal(err)
	}
	loc := a.location(p)
	now := time.Date(2026, 12, 14, 11, 0, 0, 0, loc)
	detail, _ := json.Marshal(map[string]any{"record_id": "0b0cf7a4-4bb1-4f0c-9d37-5f4c8f1f0001", "end": now.Add(-40 * time.Minute), "exercise": "strength_training"})
	if err := a.DB.Create(&models.DeviceEvent{ChatID: testChatID, DeviceID: "PKX110", Kind: logic.PhoneWorkout, OccurredAt: now.Add(-76 * time.Minute).UTC(), Detail: detail}).Error; err != nil {
		t.Fatal(err)
	}
	a.syncWorkouts(ctx, p, loc, now, true)
	if got := len(sender.outgoing(t)); got != 0 {
		t.Fatalf("%d messages in quiet hours", got)
	}
	a.syncWorkouts(ctx, p, loc, now, false)
	a.syncWorkouts(ctx, p, loc, now.Add(time.Minute), false)
	out := sender.outgoing(t)
	if len(out) != 1 || tasks.measured != 1 {
		t.Fatalf("%d messages, %d measures: the survey must come once", len(out), tasks.measured)
	}
	if !out[0].HTML || !strings.Contains(out[0].Text, "14.12, 09:44–10:20") || !strings.Contains(out[0].Text, "По программе: Бицепс") || len(out[0].Keyboard) < 4 {
		t.Fatalf("survey %+v", out[0])
	}
	raw, _, ok := forms.ParseCallback(out[0].Keyboard[0][0].Data)
	if !ok {
		t.Fatal("no form behind the button")
	}
	id := uuid.MustParse(raw)

	card := act(t, a, id, "g1", "g0", "next", "e0", "next", "e0", "next")
	if card.Status != models.FormDone || !strings.Contains(card.Text, "1. Квадрицепс") {
		t.Fatalf("card %+v", card)
	}
	var w tasksclient.Workout
	tasks.only(t, tasksclient.RecordWorkout, &w)
	if w.Status != tasksclient.WorkoutConfirmed || w.Title != "Бицепс" || w.ProgramDay == nil || *w.ProgramDay != 1 || len(w.Groups) != 3 || w.StartedAt == nil {
		t.Fatalf("workout %+v", w)
	}
	if g := w.Groups[1]; g.Name != "Бицепс" || g.Order != 2 || g.Exercises[0].Weight != 32.5 || g.Exercises[0].Sets != 6 || !w.Groups[2].Skipped {
		t.Errorf("groups %+v", w.Groups)
	}
	var kept map[string]any
	tasks.only(t, tasksclient.RecordWorkout, &kept)
	if kept["calories"] != 210.0 {
		t.Errorf("the survey lost what the band measured: %v", kept)
	}
	a.syncWorkouts(ctx, p, loc, now.Add(2*time.Minute), false)
	if got := len(sender.outgoing(t)); got != 1 {
		t.Errorf("%d messages after the answers", got)
	}
	msgs, err := a.SearchDialog(ctx, testChatID, models.DialogQuery{})
	if err != nil || len(msgs) != 1 || msgs[0].Form == nil || msgs[0].Form.ID != id || !strings.Contains(msgs[0].Text(), "Записано в историю") {
		t.Errorf("the bot does not see its own form: %+v %v", msgs, err)
	}
}

func TestNoSurveyWhenItIsSwitchedOff(t *testing.T) {
	a, sender, tasks := formsApp(t)
	tasks.off[featureSurvey] = true
	ctx := context.Background()
	p, _ := a.ProfileByChatID(ctx, testChatID)
	now := time.Now().UTC()
	detail, _ := json.Marshal(map[string]any{"record_id": "w1", "end": now.Add(-time.Hour), "exercise": "strength_training"})
	if err := a.DB.Create(&models.DeviceEvent{ChatID: testChatID, DeviceID: "PKX110", Kind: logic.PhoneWorkout, OccurredAt: now.Add(-2 * time.Hour), Detail: detail}).Error; err != nil {
		t.Fatal(err)
	}
	a.syncWorkouts(ctx, p, a.location(p), now, false)
	if len(sender.outgoing(t)) != 0 || tasks.measured != 1 {
		t.Errorf("%d messages, %d measures", len(sender.outgoing(t)), tasks.measured)
	}
}

func TestWorkoutToldInWordsIsShownFilled(t *testing.T) {
	a, sender, tasks := formsApp(t)
	ctx := context.Background()
	start := time.Now().UTC().Add(-3 * time.Hour)
	end := start.Add(time.Hour)
	in := models.FormOpening{Kind: forms.KindWorkout, Workout: &models.WorkoutReport{StartedAt: &start, EndedAt: &end, Groups: []tasksclient.DoneGroup{
		{Name: "бицепс", Sets: 6, Exercises: []tasksclient.DoneExercise{{Name: "молотки", Sets: 2, Weight: 14, Reps: 12}, {Name: "Подъём штанги"}}},
	}}}
	card, err := a.OpenForm(ctx, testChatID, contracts.ChannelTelegram, in)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"1. Бицепс — 6 подходов", "Молотки: 2 подхода, 14 кг × 12", "Подъём штанги: 4 подхода", "Не делал: Квадрицепс, Задняя дельта"} {
		if !strings.Contains(card.Text, want) {
			t.Errorf("no %q in\n%s", want, card.Text)
		}
	}
	again, err := a.OpenForm(ctx, testChatID, contracts.ChannelTelegram, models.FormOpening{Kind: forms.KindWorkout, Workout: &models.WorkoutReport{StartedAt: &start, AsPlanned: true}})
	if err != nil {
		t.Fatal(err)
	}
	var w tasksclient.Workout
	tasks.only(t, tasksclient.RecordWorkout, &w)
	if again.ID != card.ID || len(w.Groups) != 3 || w.Groups[2].Skipped {
		t.Errorf("the second telling made %s (was %s), %+v", again.ID, card.ID, w.Groups)
	}
	if got := len(sender.outgoing(t)); got != 1 {
		t.Errorf("%d messages to Telegram, want the form once, updated in place", got)
	}
	var shown []models.DialogMessage
	if err := a.DB.Where("form_id IS NOT NULL").Find(&shown).Error; err != nil {
		t.Fatal(err)
	}
	if len(shown) != 1 || shown[0].DeletedAt != nil || !strings.Contains(shown[0].Text(), "Квадрицепс") || strings.Contains(shown[0].Text(), "Не делал") {
		t.Errorf("the card in the chat is not the corrected one: %+v", shown)
	}
	tomorrow := time.Now().Add(48 * time.Hour)
	if _, err := a.OpenForm(ctx, testChatID, "", models.FormOpening{Kind: forms.KindWorkout, Workout: &models.WorkoutReport{StartedAt: &tomorrow}}); err == nil {
		t.Error("a workout of the future was taken")
	}
}

func TestGroupsOfAnotherProgramDayMakeTheWorkoutThatDay(t *testing.T) {
	a, _, tasks := formsApp(t)
	ctx := context.Background()
	start := time.Now().UTC().Add(-3 * time.Hour)
	in := models.FormOpening{Kind: forms.KindWorkout, Workout: &models.WorkoutReport{StartedAt: &start, Groups: []tasksclient.DoneGroup{{Name: "спина", Sets: 5}}}}
	card, err := a.OpenForm(ctx, testChatID, contracts.ChannelTelegram, in)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(card.Text, "Бицепс") || !strings.Contains(card.Text, "Спина — 5 подходов") {
		t.Errorf("the form keeps the planned day instead of the one done:\n%s", card.Text)
	}
	var w tasksclient.Workout
	tasks.only(t, tasksclient.RecordWorkout, &w)
	if w.ProgramDay == nil || *w.ProgramDay != 0 || w.Title != "Спина" || len(w.Groups) != 1 {
		t.Errorf("the workout is not the back day of the program: day %v, %q, %+v", w.ProgramDay, w.Title, w.Groups)
	}
}

func TestMealIsCountedByTheEngine(t *testing.T) {
	a, _, tasks := formsApp(t)
	ctx := context.Background()
	open := func(items ...models.MealItem) (models.FormCard, error) {
		return a.OpenForm(ctx, testChatID, contracts.ChannelTelegram, models.FormOpening{Kind: forms.KindMeal, Meal: &models.MealReport{Items: items}})
	}
	if _, err := open(models.MealItem{Name: " ", Grams: 100}); err == nil {
		t.Fatal("a product without a name was taken")
	}
	card, err := open(models.MealItem{Name: "Гречка", Grams: 200}, models.MealItem{Name: "Бабушкин пирог", Grams: 100, Per100: map[string]float64{"kcal": 300, "protein": 6, "fat": 12, "carbs": 40}})
	if err != nil {
		t.Fatal(err)
	}
	var m tasksclient.Meal
	rec := tasks.only(t, tasksclient.RecordMeal, &m)
	if m.Items[0].FoodID != "" || m.Items[0].Nutrients["kcal"] != 300 || m.Items[0].Nutrients["iron"] <= 0 || !strings.Contains(m.Items[0].Basis, "из базы блюд") || m.Items[0].Estimated {
		t.Errorf("the weighed item %+v", m.Items[0])
	}
	if m.Items[1].FoodID != "" || m.Items[1].Nutrients["kcal"] != 300 || m.Items[1].Estimated {
		t.Errorf("the item with its own numbers %+v", m.Items[1])
	}
	if card.Answer == "" {
		t.Errorf("the card has no one-line answer: %+v", card)
	}
	act(t, a, card.ID, "edit", "x0.5")
	tasks.only(t, tasksclient.RecordMeal, &m)
	if m.Items[0].Grams != 100 {
		t.Errorf("half a portion was not saved: %+v", m.Items[0])
	}
	tasks.mu.Lock()
	tasks.broken = true
	tasks.mu.Unlock()
	pressed, err := a.PressForm(ctx, testChatID, card.ID, "x2", contracts.ChannelApp)
	if err != nil || !strings.Contains(pressed.Text, notSaved) {
		t.Errorf("a failed save is not told: %v %s", err, pressed.Text)
	}
	tasks.mu.Lock()
	tasks.broken = false
	tasks.mu.Unlock()
	if gone := act(t, a, card.ID, "del"); gone.Status != models.FormCancelled || len(tasks.records) != 0 {
		t.Errorf("the meal %s is still there", rec.ID)
	}
	var runs []models.AgentRun
	if err := a.DB.Where("thread = ? AND kind = ?", models.ThreadBody, kindMeal).Find(&runs).Error; err != nil {
		t.Fatal(err)
	}
	statuses := map[string]string{}
	for _, r := range runs {
		statuses[r.Title] = r.Status
	}
	for title, status := range map[string]string{"Записана еда": models.RunDone, "Не записал еду": models.RunFailed, "Удалена запись о еде": models.RunDone} {
		title += ": Гречка, Бабушкин пирог"
		if statuses[title] != status {
			t.Errorf("the body thread has no %q with status %s: %v", title, status, statuses)
		}
	}
}

func TestFoodOfAPastDayStaysOnThatDay(t *testing.T) {
	a, _, tasks := formsApp(t)
	ctx := context.Background()
	p, err := a.ProfileByChatID(ctx, testChatID)
	if err != nil {
		t.Fatal(err)
	}
	day := time.Now().In(a.location(p)).AddDate(0, 0, -3)
	in := models.MealReport{Date: day.Format("2006-01-02"), Title: "Еда за день", Items: []models.MealItem{{Name: "Плов", Amount: "порция"}}}
	open := func() (models.FormCard, tasksclient.Record, tasksclient.Meal) {
		t.Helper()
		card, err := a.OpenForm(ctx, testChatID, contracts.ChannelTelegram, models.FormOpening{Kind: forms.KindMeal, Meal: &in})
		if err != nil {
			t.Fatal(err)
		}
		var m tasksclient.Meal
		return card, tasks.only(t, tasksclient.RecordMeal, &m), m
	}
	card, rec, m := open()
	if rec.Date != in.Date || rec.At == nil || rec.At.In(a.location(p)).Format("2006-01-02") != in.Date || m.Kind != "" {
		t.Errorf("the record is on %s at %v, kind %q", rec.Date, rec.At, m.Kind)
	}
	if !strings.Contains(card.Text, day.Format("02.01")+" Еда за день") || strings.Contains(card.Text, "Ужин") || strings.Contains(card.Text, "Обед") {
		t.Errorf("the card does not name the day: %s", card.Text)
	}
	in = models.MealReport{Record: rec.ID, Items: []models.MealItem{{Name: "Плов", Amount: "порция"}, {Name: "Чай", Amount: "200 мл"}}}
	if _, again, m := open(); again.Date != rec.Date || !again.At.Equal(*rec.At) || len(m.Items) != 2 || m.Kind != "" {
		t.Errorf("the corrected record moved to %s %v, %+v", again.Date, again.At, m)
	}
	in = models.MealReport{Date: time.Now().In(a.location(p)).AddDate(0, 0, 3).Format("2006-01-02"), Items: in.Items}
	if _, err := a.OpenForm(ctx, testChatID, contracts.ChannelTelegram, models.FormOpening{Kind: forms.KindMeal, Meal: &in}); err == nil {
		t.Error("food of the future was taken")
	}
}

func TestTheSameListToldTwiceIsOneRecord(t *testing.T) {
	a, _, tasks := formsApp(t)
	ctx := context.Background()
	first, second := uuid.New(), uuid.New()
	tell := func(run uuid.UUID, token string, names ...string) {
		t.Helper()
		in := models.MealReport{Token: token}
		for _, name := range names {
			in.Items = append(in.Items, models.MealItem{Name: name, Amount: "порция"})
		}
		if _, err := a.OpenForm(ctx, testChatID, contracts.ChannelTelegram, models.FormOpening{Kind: forms.KindMeal, RunID: &run, Meal: &in}); err != nil {
			t.Fatal(err)
		}
	}
	tell(first, "a", "плов", "чай чёрный")
	shown := func() int {
		var n int64
		a.DB.Model(&models.DialogMessage{}).Where("form_id IS NOT NULL").Count(&n)
		return int(n)
	}
	cards := shown()
	tell(first, "a", "плов", "чай чёрный")
	if shown() != cards {
		t.Errorf("the same call showed the card again: %d messages, were %d", shown(), cards)
	}
	tell(first, "b", "плов узбекский", "чай чёрный")
	var m tasksclient.Meal
	tasks.only(t, tasksclient.RecordMeal, &m)
	var messages []models.DialogMessage
	if err := a.DB.Where("form_id IS NOT NULL").Order("created_at").Find(&messages).Error; err != nil {
		t.Fatal(err)
	}
	if len(messages) != 1 || messages[0].DeletedAt != nil || !strings.Contains(messages[0].Text(), "узбекский") {
		t.Errorf("the card is not corrected in place: %+v", messages)
	}
	if len(m.Items) != 2 || m.Items[0].Name != "плов узбекский" {
		t.Errorf("the repeated call of one run %+v", m.Items)
	}
	tell(second, "c", "чай чёрный")
	if len(tasks.records) != 2 {
		t.Errorf("%d records, want a second cup of tea as a new one", len(tasks.records))
	}
	tell(second, "d", "борщ", "гуляш", "рис", "компот", "хлеб")
	tell(uuid.New(), "e", "борщ", "гуляш говяжий", "рис", "компот", "хлеб")
	if len(tasks.records) != 3 {
		t.Errorf("%d records, want the long list told again to correct its record", len(tasks.records))
	}
}

func TestFoodOfTheWholeDayHasNoMealName(t *testing.T) {
	a, _, tasks := formsApp(t)
	card, err := a.OpenForm(context.Background(), testChatID, contracts.ChannelTelegram, models.FormOpening{Kind: forms.KindMeal, Meal: &models.MealReport{
		WholeDay: true, Title: "Еда за день", Items: []models.MealItem{{Name: "Плов", Amount: "порция"}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	var m tasksclient.Meal
	tasks.only(t, tasksclient.RecordMeal, &m)
	if m.Kind != "" || !strings.HasPrefix(strings.TrimSpace(card.Text), "Еда за день") {
		t.Errorf("kind %q, card %s", m.Kind, card.Text)
	}
}

func TestAVerdictFromTheTasksAppMovesThePortions(t *testing.T) {
	a, _, tasks := formsApp(t)
	ctx := context.Background()
	_, err := a.OpenForm(ctx, testChatID, contracts.ChannelTelegram, models.FormOpening{Kind: forms.KindMeal, Meal: &models.MealReport{
		Title: "Обед", Items: []models.MealItem{{Name: "Гречка", Amount: "тарелка"}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	var first, second, third tasksclient.Meal
	rec := tasks.only(t, tasksclient.RecordMeal, &first)
	judge := func(meal, verdict string) {
		t.Helper()
		if err := a.mealJudgedInTasks(ctx, map[string]any{"meal_id": meal, "verdict": verdict}); err != nil {
			t.Fatal(err)
		}
	}
	judge(rec.ID, forms.VerdictLower)
	tasks.only(t, tasksclient.RecordMeal, &second)
	if second.Items[0].Grams >= first.Items[0].Grams || second.Verdict != nil {
		t.Errorf("the portion went from %v to %v, verdict %+v", first.Items[0].Grams, second.Items[0].Grams, second.Verdict)
	}
	judge(rec.ID, forms.VerdictRight)
	tasks.only(t, tasksclient.RecordMeal, &third)
	if third.Items[0].Grams != second.Items[0].Grams || third.Verdict == nil || third.Verdict.Value != forms.VerdictRight {
		t.Errorf("a confirmed portion became %v, verdict %+v", third.Items[0].Grams, third.Verdict)
	}
	judge("00000000-0000-0000-0000-000000000001", forms.VerdictLower)
	judge(rec.ID, "unknown")
	tasks.only(t, tasksclient.RecordMeal, &second)
	if second.Items[0].Grams != third.Items[0].Grams {
		t.Errorf("an unknown meal or word changed the portion to %v", second.Items[0].Grams)
	}
}

func TestChoiceGoesBackToTheAgentAndAClosedOneIsSilent(t *testing.T) {
	a, sender, _ := formsApp(t)
	ctx := context.Background()
	ask := func(question string) models.FormCard {
		card, err := a.OpenForm(ctx, testChatID, contracts.ChannelTelegram, models.FormOpening{Kind: forms.KindChoice, Choice: &models.ChoiceRequest{Question: question, Options: []string{"Зал", "Бег"}, Multiple: true}})
		if err != nil {
			t.Fatal(err)
		}
		return card
	}
	old := ask("Что завтра?")
	card := ask("Что в среду?")
	act(t, a, old.ID, "o0", "ok")
	act(t, a, card.ID, "o0", "o1", "ok")
	var updates []contracts.TgUpdate
	for i, topic := range sender.topics {
		if topic == kafkax.TopicTgUpdates {
			var u contracts.TgUpdate
			_ = json.Unmarshal(sender.values[i], &u)
			updates = append(updates, u)
		}
	}
	if len(updates) != 1 || updates[0].Text != "Зал, Бег" || updates[0].DialogID == "" {
		t.Fatalf("updates %+v", updates)
	}
	next := ask("А в четверг?")
	said := "да"
	if _, err := a.AppendDialogMessage(ctx, testChatID, models.DialogAppend{Role: models.RoleUser, Content: &said}); err != nil {
		t.Fatal(err)
	}
	if got, _ := a.FormByID(ctx, testChatID, next.ID); got.Status != models.FormCancelled {
		t.Errorf("an answer in words left the buttons: %+v", got)
	}
}

func TestACallerThatGaveUpDoesNotBreakTheForm(t *testing.T) {
	a, _, tasks := formsApp(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	in := models.FormOpening{Kind: forms.KindMeal, Meal: &models.MealReport{Token: "gone", Items: []models.MealItem{{Name: "Плов", Amount: "порция"}}}}
	if _, err := a.OpenForm(ctx, testChatID, contracts.ChannelTelegram, in); err != nil {
		t.Fatal(err)
	}
	var m tasksclient.Meal
	tasks.only(t, tasksclient.RecordMeal, &m)
	card, err := a.OpenForm(context.Background(), testChatID, contracts.ChannelTelegram, in)
	if err != nil || card.Answer == "" {
		t.Errorf("the repeated call: %+v, %v", card, err)
	}
	tasks.only(t, tasksclient.RecordMeal, &m)
}

func TestAFormToldAgainAfterPavelWroteComesBelowHisMessage(t *testing.T) {
	a, sender, _ := formsApp(t)
	ctx := context.Background()
	start := time.Now().UTC().Add(-3 * time.Hour)
	in := models.FormOpening{Kind: forms.KindWorkout, Workout: &models.WorkoutReport{StartedAt: &start, AsPlanned: true}}
	card, err := a.OpenForm(ctx, testChatID, contracts.ChannelTelegram, in)
	if err != nil {
		t.Fatal(err)
	}
	var first models.DialogMessage
	if err := a.DB.Where("form_id = ?", card.ID).First(&first).Error; err != nil {
		t.Fatal(err)
	}
	if err := a.DB.Model(&first).Update("created_at", time.Now().UTC().Add(-2*time.Minute)).Error; err != nil {
		t.Fatal(err)
	}
	said := "сегодня была грудь"
	pavel := models.DialogMessage{ID: uuid.New(), ChatProfileID: first.ChatProfileID, Role: models.RoleUser, Content: &said, CreatedAt: time.Now().UTC().Add(-time.Minute)}
	if err := a.DB.Create(&pavel).Error; err != nil {
		t.Fatal(err)
	}
	again, err := a.OpenForm(ctx, testChatID, contracts.ChannelTelegram, models.FormOpening{Kind: forms.KindWorkout, Workout: &models.WorkoutReport{StartedAt: &start, Groups: []tasksclient.DoneGroup{{Name: "грудь", Sets: 3}}}})
	if err != nil {
		t.Fatal(err)
	}
	if again.ID != card.ID {
		t.Errorf("a second form %s for the same workout %s", again.ID, card.ID)
	}
	if got := len(sender.outgoing(t)); got != 2 {
		t.Errorf("%d messages to Telegram, want the form posted again under Pavel's message", got)
	}
	var shown []models.DialogMessage
	if err := a.DB.Where("form_id IS NOT NULL AND deleted_at IS NULL").Find(&shown).Error; err != nil {
		t.Fatal(err)
	}
	if len(shown) != 1 || !shown[0].CreatedAt.After(pavel.CreatedAt) || shown[0].ID == first.ID {
		t.Errorf("the form on screen is not the one under Pavel's message: %+v", shown)
	}
}
