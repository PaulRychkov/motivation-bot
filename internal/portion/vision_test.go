package portion

import (
	"encoding/json"
	"errors"
	"math"
	"strings"
	"testing"
)

func decode[T any](t *testing.T, text string) T {
	t.Helper()
	var out T
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		t.Fatalf("%s: %v", text, err)
	}
	return out
}

func TestNumbersAreReadLeniently(t *testing.T) {
	cases := map[string]float64{`120`: 120, `"120 г"`: 120, `"1,5"`: 1.5, `null`: 0, `"abc"`: 0, `"about 30 ml"`: 30}
	for text, want := range cases {
		if got := decode[Number](t, text); float64(got) != want {
			t.Errorf("%s: got %v, want %v", text, got, want)
		}
	}
}

func TestRangesAreReadInEveryShape(t *testing.T) {
	cases := map[string]Range{
		`{"low":100,"likely":150,"high":200}`: {Low: 100, Likely: 150, High: 200},
		`{"min":100,"mid":150,"max":200}`:     {Low: 100, Likely: 150, High: 200},
		`[100,150,200]`:                       {Low: 100, Likely: 150, High: 200},
		`[100,200]`:                           {Low: 100, High: 200},
		`"150-200 г"`:                         {Low: 150, High: 200},
		`180`:                                 {Likely: 180},
		`"180"`:                               {Likely: 180},
		`null`:                                {},
	}
	for text, want := range cases {
		if got := decode[Range](t, text); got != want {
			t.Errorf("%s: got %+v, want %+v", text, got, want)
		}
	}
}

func TestDimensionsAreReadInEveryShape(t *testing.T) {
	cases := map[string]Dims{
		`{"a":12,"b":10,"h":4}`:               {A: 12, B: 10, H: 4},
		`{"length":12,"width":10,"height":4}`: {A: 12, B: 10, H: 4},
		`{"diameter":20,"thickness":2}`:       {A: 20, H: 2},
		`[12,10,4]`:                           {A: 12, B: 10, H: 4},
		`[12,4]`:                              {A: 12, B: 4},
		`"12x10x4 см"`:                        {A: 12, B: 10, H: 4},
		`null`:                                {},
		`"unknown"`:                           {},
	}
	for text, want := range cases {
		if got := decode[Dims](t, text); got != want {
			t.Errorf("%s: got %+v, want %+v", text, got, want)
		}
	}
}

func TestAPackThatIsNotAnObjectIsEmpty(t *testing.T) {
	for _, text := range []string{`"330 г"`, `null`, `[]`, `{}`} {
		pack := decode[Pack](t, text)
		if !pack.Empty() {
			t.Errorf("%s: pack is not empty: %+v", text, pack)
		}
	}
	var none *Pack
	if !none.Empty() {
		t.Error("a nil pack must be empty")
	}
	if pack := decode[Pack](t, `{"net_g":330,"per100":{"kcal":59,"protein":3.5,"fat":1,"carbs":9}}`); pack.Empty() || !pack.HasNutrition() || pack.NetGrams != 330 {
		t.Errorf("pack %+v", pack)
	}
}

const richVision = `{"scene":{"kind":"food","text":"plate"},"photos":[{"i":1,"role":"overview","view":"top","meal":1}],
"references":[{"kind":"plate","what":"dinner plate","size_cm":26,"size_from":"estimated","photo":1,"conf":0.7}],
"vessels":[{"id":"v1","kind":"plate","diameter_cm":26,"photo":1}],
"items":[{"id":"a","name_ru":"курица жареная","group":"poultry","state":"fried","photo":1,"vessel":"v1","shape":"slab","dims_cm":{"a":12,"b":8,"h":2},"fill":0.9,"grams":{"low":110,"likely":150,"high":190},"visible_fat":"glossy","conf":0.7},
{"id":"b","name_ru":"рис","group":"refined_grains","state":"boiled","photo":1,"shape":"heap_cap","dims_cm":[12,10,4],"grams":{"likely":180}}],
"hidden":[{"what":"масло","for":"a","topic":"oil","grams":{"likely":10},"p_present":0.8}]}`

func TestAFullAnswerIsParsed(t *testing.T) {
	v, err := ParseVision(richVision)
	if err != nil {
		t.Fatal(err)
	}
	if !v.IsFood() || len(v.Items) != 2 || len(v.Hidden) != 1 || len(v.Vessels) != 1 || len(v.References) != 1 {
		t.Fatalf("parsed %+v", v)
	}
	if it := v.Items[0]; it.NameRU != "курица жареная" || it.Grams.Likely != 150 || it.DimsCM.A != 12 || ParseShape(it.Shape) != ShapeSlab || it.Confidence != 0.7 {
		t.Errorf("item %+v", it)
	}
	if note := v.Note(1); note.Role != "overview" || note.View != "top" || note.Meal != 1 {
		t.Errorf("note %+v", note)
	}
	if gaps := v.Gaps(); len(gaps) != 0 {
		t.Errorf("unexpected gaps %+v", gaps)
	}
}

func TestLooselyTypedValuesAreCleaned(t *testing.T) {
	v, err := ParseVision(`{"scene":{"kind":"Food"},"items":[{"name_ru":"рис","grams":"150-200 г","dims_cm":"12x10x4","shape":"Heap","count":"2 шт","conf":"80%","photo":"2"}]}`)
	if err != nil {
		t.Fatal(err)
	}
	it := v.Items[0]
	if it.Grams.Low != 150 || it.Grams.High != 200 || math.Abs(it.Grams.Likely-math.Sqrt(150*200)) > 1e-9 {
		t.Errorf("grams %+v", it.Grams)
	}
	if it.DimsCM != (Dims{A: 12, B: 10, H: 4}) || it.Count != 2 || it.Confidence != 0.8 || it.Photo != 2 || ParseShape(it.Shape) != ShapeHeapCap {
		t.Errorf("item %+v", it)
	}
	if len(v.Photos) != 2 || v.Photos[1].Index != 2 || v.Photos[1].Meal != 1 {
		t.Errorf("photos %+v", v.Photos)
	}
	if v.Items[0].ID != "i1" {
		t.Errorf("id %q", v.Items[0].ID)
	}
}

func TestDimensionsInMillimetresAreConverted(t *testing.T) {
	v, err := ParseVision(`{"scene":{"kind":"food"},"items":[{"name_ru":"хлеб","dims_cm":{"a":120,"b":110,"h":40}}]}`)
	if err != nil {
		t.Fatal(err)
	}
	if d := v.Items[0].DimsCM; d != (Dims{A: 12, B: 11, H: 4}) {
		t.Errorf("dims %+v", d)
	}
}

func TestRepeatedAndMissingIdsAreFixed(t *testing.T) {
	v, err := ParseVision(`{"scene":{"kind":"food"},"items":[{"id":"a","name_ru":"рис"},{"id":"a","name_ru":"чай"},{"name_ru":"хлеб"}]}`)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, it := range v.Items {
		if it.ID == "" || seen[it.ID] {
			t.Fatalf("ids %+v", v.Items)
		}
		seen[it.ID] = true
	}
}

func TestAnAnswerInsideChatterAndFencesIsFound(t *testing.T) {
	v, err := ParseVision("Вот ответ:\n```json\n{\"scene\":{\"kind\":\"food\"},\"items\":[{\"name_ru\":\"яблоко\",\"grams\":{\"likely\":150}}]}\n```\nГотово.")
	if err != nil || len(v.Items) != 1 || v.Items[0].Grams.Likely != 150 {
		t.Fatalf("%+v, %v", v, err)
	}
}

func TestAnAnswerWithoutJSONIsAnError(t *testing.T) {
	for _, text := range []string{"Извините, не могу.", "", "{}", `{"items":[]}`, "[1,2]"} {
		if _, err := ParseVision(text); !errors.Is(err, ErrNoJSON) {
			t.Errorf("%q: error %v", text, err)
		}
	}
}

func TestANonFoodPhotoKeepsItsText(t *testing.T) {
	v, err := ParseVision(`{"scene":{"kind":"other","text":"экран весов: 78,4 кг"}}`)
	if err != nil {
		t.Fatal(err)
	}
	if v.IsFood() || len(v.Items) != 0 {
		t.Fatalf("%+v", v)
	}
	tables := defaultTables(t)
	res := tables.Reconcile(v)
	if res.Food || res.Text != "экран весов: 78,4 кг" || len(res.Meals) != 0 {
		t.Errorf("result %+v", res)
	}
}

func TestOnlyTheMissingFieldsAreAskedAndFilled(t *testing.T) {
	v, err := ParseVision(`{"scene":{"kind":"food"},"items":[
{"id":"a","name_ru":"рис"},
{"id":"b","name_ru":"курица","grams":{"likely":150}},
{"id":"c","name_ru":"хлеб","dims_cm":{"a":10,"b":8,"h":2}},
{"id":"d","name_ru":"йогурт","pack":{"net_g":330}}]}`)
	if err != nil {
		t.Fatal(err)
	}
	gaps := v.Gaps()
	if len(gaps) != 2 || gaps[0].Item != "a" || strings.Join(gaps[0].Fields, ",") != "grams,shape,dims_cm" || gaps[1].Item != "c" || strings.Join(gaps[1].Fields, ",") != "shape" {
		t.Fatalf("gaps %+v", gaps)
	}
	question := v.Question(gaps)
	for _, want := range []string{"a (рис)", "c (хлеб)", "grams, shape, dims_cm"} {
		if !strings.Contains(question, want) {
			t.Errorf("no %q in the question: %s", want, question)
		}
	}
	for _, unwanted := range []string{"курица", "йогурт", "(b", "(d"} {
		if strings.Contains(question, unwanted) {
			t.Errorf("the question repeats %q: %s", unwanted, question)
		}
	}
	patch, err := ParseVision(`{"items":[{"id":"a","grams":{"likely":180},"shape":"slab","dims_cm":[12,8,2]},{"id":"c","shape":"slab"}]}`)
	if err != nil {
		t.Fatal(err)
	}
	if filled := v.Fill(patch); filled != 4 {
		t.Errorf("filled %d fields", filled)
	}
	if gaps := v.Gaps(); len(gaps) != 0 {
		t.Errorf("gaps left: %+v", gaps)
	}
	if got := v.Items[0]; got.Grams.Likely != 180 || ParseShape(got.Shape) != ShapeSlab || got.DimsCM.A != 12 {
		t.Errorf("item a %+v", got)
	}
	if got := v.Items[1]; got.Grams.Likely != 150 {
		t.Errorf("item b was changed: %+v", got)
	}
}

func TestAPatchDoesNotOverwriteWhatIsKnown(t *testing.T) {
	v, err := ParseVision(`{"scene":{"kind":"food"},"items":[{"id":"a","name_ru":"рис","grams":{"likely":180},"shape":"slab","dims_cm":[12,8,2]}]}`)
	if err != nil {
		t.Fatal(err)
	}
	patch, err := ParseVision(`{"items":[{"id":"a","grams":{"likely":999},"shape":"box","dims_cm":[1,1,1]}]}`)
	if err != nil {
		t.Fatal(err)
	}
	if filled := v.Fill(patch); filled != 0 || v.Items[0].Grams.Likely != 180 {
		t.Errorf("filled %d, item %+v", filled, v.Items[0])
	}
}
