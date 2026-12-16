package foodbench

import (
	"bytes"
	"context"
	"errors"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/PaulRychkov/motivation-bot/internal/agent/openrouter"
	"github.com/PaulRychkov/motivation-bot/internal/foodphoto"
	"github.com/PaulRychkov/motivation-bot/internal/portion"
)

const header = "dish_id\tmass_g\tkcal\tprotein_g\tfat_g\tcarb_g\trgb_bytes\tingredients_g\tfile\n"

func near(got, want, tolerance float64) bool { return math.Abs(got-want) <= tolerance }

func TestDishesAreReadByColumnName(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "dish_1.png"), []byte("png"), 0o644); err != nil {
		t.Fatal(err)
	}
	table := filepath.Join(dir, "dishes.tsv")
	text := header + "dish_1\t192\t529\t19.2\t39.9\t34.9\t426914\talmonds 80; grapes 81\thttps://example.test/1.png\n" +
		"dish_2\t122\t69\t1.5\t1.3\t14.4\t283933\tberries 85\thttps://example.test/2.png\n"
	if err := os.WriteFile(table, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	dishes, err := ReadDishes(table, dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(dishes) != 2 {
		t.Fatalf("%d dishes", len(dishes))
	}
	first := dishes[0]
	if first.ID != "dish_1" || first.Truth != (Truth{Mass: 192, Kcal: 529, Protein: 19.2, Fat: 39.9, Carbs: 34.9}) || first.Ingredients != "almonds 80; grapes 81" || filepath.Base(first.Image) != "dish_1.png" {
		t.Errorf("first dish %+v", first)
	}
	if dishes[1].Image != "" {
		t.Errorf("a dish without a picture has %q", dishes[1].Image)
	}
}

func TestATableWithoutAColumnIsRejected(t *testing.T) {
	table := filepath.Join(t.TempDir(), "dishes.tsv")
	if err := os.WriteFile(table, []byte("dish_id\tmass_g\ndish_1\t100\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadDishes(table, ""); err == nil || !strings.Contains(err.Error(), "kcal") {
		t.Errorf("error %v", err)
	}
}

func TestAnIdWithAPathIsNeverFollowedToAFile(t *testing.T) {
	dir := t.TempDir()
	if got := findImage(dir, "../secret"); got != "" {
		t.Errorf("found %q", got)
	}
	if _, err := (RawStore{Dir: dir}).Load("../secret"); err == nil {
		t.Error("an unsafe id was accepted by the raw store")
	}
	if err := (RawStore{Dir: dir}).Save("a/b", []string{"x"}); err == nil {
		t.Error("an unsafe id was accepted for saving")
	}
}

func armRow(truth float64, arm string, v Value) Row {
	return Row{Dish: "d", Truth: Truth{Mass: truth, Kcal: truth}, Arms: map[string]Measures{arm: {Mass: v, Kcal: v}}}
}

func TestTheStatisticsAreComputedFromTheRows(t *testing.T) {
	rows := []Row{
		armRow(100, ArmFused, Value{Mid: 110, Low: 90, High: 130}),
		armRow(200, ArmFused, Value{Mid: 150, Low: 120, High: 190}),
		armRow(300, ArmFused, Value{Mid: 450, Low: 250, High: 500}),
		armRow(0, ArmFused, Value{Mid: 10, Low: 1, High: 20}),
		armRow(100, ArmDirect, Value{Mid: 100, Low: 90, High: 110}),
	}
	s := Compute(rows, ArmFused, Metrics[0])
	if s.N != 3 {
		t.Fatalf("%d dishes counted", s.N)
	}
	checks := map[string][2]float64{
		"median abs":   {s.MedianAbs, 50},
		"mean abs":     {s.MeanAbs, 70},
		"mape":         {s.MAPE, (0.1 + 0.25 + 0.5) / 3 * 100},
		"median ratio": {s.MedianRatio, 1.1},
		"bias":         {s.Bias, (math.Log(1.1) + math.Log(0.75) + math.Log(1.5)) / 3},
		"within 20":    {s.Within20, 100.0 / 3},
		"within 30":    {s.Within30, 200.0 / 3},
		"inside":       {s.Inside, 200.0 / 3},
	}
	for name, c := range checks {
		if !near(c[0], c[1], 1e-6) {
			t.Errorf("%s: got %v, want %v", name, c[0], c[1])
		}
	}
	if direct := Compute(rows, ArmDirect, Metrics[0]); direct.N != 1 || direct.MAPE != 0 || direct.Inside != 100 {
		t.Errorf("direct %+v", direct)
	}
	if none := Compute(rows, ArmVolume, Metrics[0]); none.N != 0 {
		t.Errorf("volume %+v", none)
	}
}

func TestCommonKeepsOnlyDishesWithAllThreeWays(t *testing.T) {
	all := Row{Dish: "all", Arms: map[string]Measures{ArmDirect: {}, ArmVolume: {}, ArmFused: {}}}
	some := Row{Dish: "some", Arms: map[string]Measures{ArmDirect: {}, ArmFused: {}}}
	if got := Common([]Row{all, some}); len(got) != 1 || got[0].Dish != "all" {
		t.Errorf("common %+v", got)
	}
}

func TestTheStoreKeepsTheLastRowOfADishAndSkipsBrokenLines(t *testing.T) {
	path := filepath.Join(t.TempDir(), "rows.jsonl")
	store := Store{Path: path}
	failed := Row{Dish: "d1", Error: "boom"}
	done := Row{Dish: "d1", Arms: map[string]Measures{ArmFused: {Mass: Value{Mid: 100}}}}
	for _, row := range []Row{failed, {Dish: "d2", Error: "later"}, done} {
		if err := store.Append(row); err != nil {
			t.Fatal(err)
		}
	}
	file, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = file.WriteString("{\"dish_id\":\"d3\",\"arms\":{\n")
	file.Close()
	rows, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 || !rows["d1"].Done() || rows["d2"].Done() {
		t.Errorf("rows %+v", rows)
	}
	if missing, err := (Store{Path: filepath.Join(t.TempDir(), "none.jsonl")}).Load(); err != nil || len(missing) != 0 {
		t.Errorf("a missing file: %+v, %v", missing, err)
	}
}

func TestRawRepliesAreSavedAndLoaded(t *testing.T) {
	store := RawStore{Dir: filepath.Join(t.TempDir(), "raw")}
	if err := store.Save("dish_1", []string{"one", "two"}); err != nil {
		t.Fatal(err)
	}
	got, err := store.Load("dish_1")
	if err != nil || len(got) != 2 || got[0] != "one" || got[1] != "two" {
		t.Errorf("replies %v, %v", got, err)
	}
	if none, err := store.Load("dish_2"); err != nil || len(none) != 0 {
		t.Errorf("none %v, %v", none, err)
	}
}

type fakeModel struct {
	mu      sync.Mutex
	replies []string
	asked   int
}

func (m *fakeModel) ask(context.Context, openrouter.ChatRequest) (openrouter.Message, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.asked++
	if len(m.replies) == 0 {
		return openrouter.Message{}, errors.New("no more replies")
	}
	next := m.replies[0]
	m.replies = m.replies[1:]
	return openrouter.Message{Role: "assistant", Content: next}, nil
}

const plateReply = `{"scene":{"kind":"food"},"photos":[{"i":1,"role":"overview","view":"top","meal":1}],"items":[
{"id":"a","name_ru":"куриная грудка жареная","group":"poultry","state":"fried","photo":1,"grams":{"low":110,"likely":150,"high":190}},
{"id":"b","name_ru":"рис отварной","group":"refined_grains","state":"boiled","photo":1,"grams":{"low":120,"likely":180,"high":240}}]}`

func pipeline(t *testing.T, model *fakeModel) *foodphoto.Pipeline {
	t.Helper()
	tables, err := portion.DefaultTables()
	if err != nil {
		t.Fatal(err)
	}
	p := &foodphoto.Pipeline{Tables: tables, Model: "vision", Prompt: "schema"}
	if model != nil {
		p.Ask = model.ask
	}
	return p
}

func testDish(t *testing.T) Dish {
	t.Helper()
	image := filepath.Join(t.TempDir(), "dish_1.png")
	if err := os.WriteFile(image, []byte("png"), 0o644); err != nil {
		t.Fatal(err)
	}
	return Dish{ID: "dish_1", Truth: Truth{Mass: 300, Kcal: 500, Protein: 40, Fat: 15, Carbs: 50}, Ingredients: "chicken 150; rice 150", Image: image}
}

func TestARunWritesRowsAndResumesWithoutAskingAgain(t *testing.T) {
	dir := t.TempDir()
	dish := testDish(t)
	model := &fakeModel{replies: []string{plateReply}}
	var out bytes.Buffer
	runner := &Runner{Pipe: pipeline(t, model), Rows: Store{Path: filepath.Join(dir, "rows.jsonl")}, Raw: RawStore{Dir: filepath.Join(dir, "raw")}, Out: &out}
	rows, err := runner.Run(context.Background(), []Dish{dish})
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || !rows[0].Done() || model.asked != 1 || rows[0].Requests != 1 {
		t.Fatalf("rows %+v, %d requests", rows, model.asked)
	}
	if !near(rows[0].Arms[ArmFused].Mass.Mid, 330, 1e-6) || !near(rows[0].Arms[ArmDirect].Mass.Mid, 330, 1e-6) || rows[0].Arms[ArmFused].Kcal.Mid <= 0 {
		t.Errorf("arms %+v", rows[0].Arms)
	}
	if _, ok := rows[0].Arms[ArmVolume]; ok {
		t.Error("the volume way is present for a photo without sizes")
	}
	if raw, err := runner.Raw.Load(dish.ID); err != nil || len(raw) != 1 {
		t.Errorf("raw replies %v, %v", raw, err)
	}
	for _, want := range []string{"dish_1", "истина", "слияние", "прямая оценка модели", "не применим"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("no %q in the output: %s", want, out.String())
		}
	}

	again := &fakeModel{}
	var second bytes.Buffer
	resumed := &Runner{Pipe: pipeline(t, again), Rows: runner.Rows, Raw: runner.Raw, Out: &second}
	rows, err = resumed.Run(context.Background(), []Dish{dish})
	if err != nil || len(rows) != 1 || again.asked != 0 || !strings.Contains(second.String(), "уже есть") {
		t.Fatalf("resume: rows %+v, %d requests, %v, output %s", rows, again.asked, err, second.String())
	}
}

func TestAFailedDishIsAskedAgainOnTheNextRun(t *testing.T) {
	dir := t.TempDir()
	dish := testDish(t)
	runner := &Runner{Pipe: pipeline(t, &fakeModel{}), Rows: Store{Path: filepath.Join(dir, "rows.jsonl")}, Raw: RawStore{Dir: filepath.Join(dir, "raw")}, Out: &bytes.Buffer{}}
	rows, err := runner.Run(context.Background(), []Dish{dish})
	if err != nil || len(rows) != 1 || rows[0].Done() || rows[0].Error == "" {
		t.Fatalf("rows %+v, %v", rows, err)
	}
	model := &fakeModel{replies: []string{plateReply}}
	runner.Pipe = pipeline(t, model)
	rows, err = runner.Run(context.Background(), []Dish{dish})
	if err != nil || len(rows) != 1 || !rows[0].Done() || model.asked != 1 {
		t.Fatalf("rows %+v, %d requests, %v", rows, model.asked, err)
	}
}

func TestAReplayRecomputesFromTheSavedRepliesWithoutTheModel(t *testing.T) {
	dir := t.TempDir()
	raw := RawStore{Dir: filepath.Join(dir, "raw")}
	if err := raw.Save("dish_1", []string{plateReply}); err != nil {
		t.Fatal(err)
	}
	dish := Dish{ID: "dish_1", Truth: Truth{Mass: 300, Kcal: 500, Protein: 40, Fat: 15, Carbs: 50}}
	var out bytes.Buffer
	runner := &Runner{Pipe: pipeline(t, nil), Raw: raw, Out: &out, Replay: true}
	rows, err := runner.Run(context.Background(), []Dish{dish, {ID: "dish_2"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 || !rows[0].Done() || !near(rows[0].Arms[ArmFused].Mass.Mid, 330, 1e-6) || rows[0].Requests != 1 {
		t.Fatalf("rows %+v", rows)
	}
	if rows[1].Done() || !strings.Contains(rows[1].Error, ErrNoReplies.Error()) {
		t.Errorf("a dish without saved replies: %+v", rows[1])
	}
}

func TestTheSummaryNamesAllThreeWays(t *testing.T) {
	rows := []Row{{Dish: "d1", Truth: Truth{Mass: 300, Kcal: 500, Protein: 40, Fat: 15, Carbs: 50}, Arms: map[string]Measures{
		ArmDirect: {Mass: Value{Mid: 330, Low: 250, High: 400}},
		ArmVolume: {Mass: Value{Mid: 280, Low: 200, High: 350}},
		ArmFused:  {Mass: Value{Mid: 310, Low: 260, High: 370}},
	}}, {Dish: "d2", Error: "boom"}}
	var out bytes.Buffer
	Print(&out, rows)
	for _, want := range []string{"разобрано 1, не разобрано 1", "прямая оценка модели", "объём с плотностью", "слияние", "MAPE", "истина в диапазоне", "только блюда, где применимы все три способа (1)"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("no %q in the summary: %s", want, out.String())
		}
	}
}
