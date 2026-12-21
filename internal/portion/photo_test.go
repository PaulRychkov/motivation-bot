package portion

import (
	"context"
	"fmt"
	"math"
	"strconv"
	"strings"
	"testing"
)

func reconcile(t *testing.T, text string) PhotoResult {
	t.Helper()
	v, err := ParseVision(text)
	if err != nil {
		t.Fatal(err)
	}
	return defaultTables(t).Reconcile(v)
}

func onlyItem(t *testing.T, r PhotoResult) PhotoItem {
	t.Helper()
	if !r.Food || len(r.Meals) != 1 || len(r.Meals[0].Items) != 1 {
		t.Fatalf("expected one item, got %+v", r)
	}
	return r.Meals[0].Items[0]
}

func spread(it PhotoItem) float64 { return it.High / it.Low }

func visionWith(items string, extra ...string) string {
	return `{"scene":{"kind":"food"},"photos":[{"i":1,"role":"overview","view":"top","meal":1}],"items":[` + items + `]` + strings.Join(extra, "") + `}`
}

const riceDirect = `{"id":"a","name_ru":"Рис белый варёный","group":"refined_grains","state":"boiled","photo":1,%s"grams":{"low":150,"likely":%d,"high":260},"conf":0.8}`

func riceItem(dims string, likely int) string { return fmt.Sprintf(riceDirect, dims, likely) }

func TestTwoAgreeingEstimatesNarrowTheRange(t *testing.T) {
	it := onlyItem(t, reconcile(t, visionWith(riceItem(`"shape":"heap_cap","dims_cm":{"a":12,"b":10,"h":4},`, 200))))
	if it.Disagree || it.Source != sourceBoth {
		t.Fatalf("disagree %v, source %q", it.Disagree, it.Source)
	}
	if !near(it.Direct.Likely, 200, 1e-9) || !near(it.Volume.Likely, 148.8, 1) {
		t.Fatalf("direct %+v, volume %+v", it.Direct, it.Volume)
	}
	if it.Likely <= it.Volume.Likely || it.Likely >= it.Direct.Likely {
		t.Errorf("fused %v is not between %v and %v", it.Likely, it.Volume.Likely, it.Direct.Likely)
	}
	if limit := math.Exp(2 * intervalZ * directSigmaLeast); spread(it) >= limit {
		t.Errorf("the range %v-%v is not narrower than the direct one (%v)", it.Low, it.High, limit)
	}
}

func TestDisagreementAboveTwoWidensTheRangeInsteadOfPickingOne(t *testing.T) {
	r := reconcile(t, visionWith(riceItem(`"shape":"heap_cap","dims_cm":{"a":8,"b":8,"h":3},`, 300)))
	it := onlyItem(t, r)
	if !it.Disagree {
		t.Fatalf("no disagreement: direct %+v, volume %+v", it.Direct, it.Volume)
	}
	if it.Likely <= it.Volume.Likely || it.Likely >= it.Direct.Likely {
		t.Errorf("fused %v is not between %v and %v", it.Likely, it.Volume.Likely, it.Direct.Likely)
	}
	if it.Low >= it.Volume.Likely || it.High <= it.Direct.Likely {
		t.Errorf("the range %v-%v does not cover both estimates", it.Low, it.High)
	}
	if spread(it) < 4 {
		t.Errorf("the range %v-%v is too narrow for a 5-fold disagreement", it.Low, it.High)
	}
	if !strings.Contains(strings.Join(r.Notes, "|"), "расходятся") {
		t.Errorf("no note about the disagreement: %v", r.Notes)
	}
}

func TestEstimatesFromOneViewOfThePhotoNarrowTheRangeLessThanIndependentOnes(t *testing.T) {
	a, b := estimate{mid: 200, sigma: 0.35}, estimate{mid: 180, sigma: 0.35}
	fused, _, _, disagree := fuse(a, b)
	if disagree {
		t.Fatal("estimates within 2x are reported as disagreeing")
	}
	if !near(fused.mid, math.Sqrt(200*180), 1e-6) {
		t.Errorf("equal certainty gives %v instead of the geometric mean", fused.mid)
	}
	if independent := 0.35 / math.Sqrt2; fused.sigma <= independent*1.1 || fused.sigma >= 0.35 {
		t.Errorf("fused sigma %v is not between the independent %v and one estimate 0.35", fused.sigma, independent)
	}
}

func TestAFarLessCertainEstimateDoesNotPushTheResultPastTheSurerOne(t *testing.T) {
	sure, vague := estimate{mid: 200, sigma: 0.2}, estimate{mid: 150, sigma: 0.6}
	fused, low, high, _ := fuse(sure, vague)
	if fused.mid > sure.mid+1e-9 || fused.mid < vague.mid {
		t.Errorf("fused %v is outside %v-%v", fused.mid, vague.mid, sure.mid)
	}
	if fused.sigma > sure.sigma+1e-9 {
		t.Errorf("fused sigma %v is wider than the surer estimate %v", fused.sigma, sure.sigma)
	}
	if low > fused.mid || high < fused.mid {
		t.Errorf("the range %v-%v does not hold %v", low, high, fused.mid)
	}
}

func TestPrintedPackWeightBeatsBothEstimates(t *testing.T) {
	item := `{"id":"a","name_ru":"йогурт","group":"dairy","photo":1,"shape":"cylinder","dims_cm":{"a":7,"h":9},"grams":{"likely":250},"pack":{"net_g":330,"text":"330 г"}}`
	it := onlyItem(t, reconcile(t, visionWith(item)))
	if !it.Stated || it.Likely != 330 || it.Low != 330 || it.High != 330 || it.Source != sourcePack {
		t.Fatalf("item %+v", it)
	}
	line := it.Line()
	if line.Grams != 330 || line.Guess != 0 {
		t.Errorf("line %+v", line)
	}
	two := `{"id":"a","name_ru":"йогурт","group":"dairy","photo":1,"count":2,"pack":{"net_g":330}}`
	if it := onlyItem(t, reconcile(t, visionWith(two))); it.Likely != 660 {
		t.Errorf("two packs weigh %v", it.Likely)
	}
}

func TestCountedPiecesPullThePhotoEstimateTowardTheirTableWeight(t *testing.T) {
	item := `{"id":"a","name_ru":"яйцо варёное","group":"eggs","state":"boiled","count":3,"count_unit":"шт","photo":1,"shape":"ellipsoid","dims_cm":{"a":5,"b":4,"h":4},"grams":{"likely":120}}`
	it := onlyItem(t, reconcile(t, visionWith(item)))
	if !it.Piece || it.Source != sourcePieceToo {
		t.Fatalf("item %+v", it)
	}
	if photo := max(it.Direct.Likely, it.Volume.Likely); it.Likely <= photo || it.Likely >= 150 {
		t.Errorf("three eggs of 50 g and a photo of at most %v g give %v", photo, it.Likely)
	}
	if limit := math.Exp(2 * intervalZ * pieceSigma); spread(it) >= limit {
		t.Errorf("the photo did not narrow the range of the counted pieces: %v against %v", spread(it), limit)
	}
	line := it.Line()
	if line.Guess != roundGrams(it.Likely) || line.GuessLow >= line.Guess || line.GuessHigh <= line.Guess {
		t.Errorf("line %+v", line)
	}
}

func TestCountedPiecesWithoutAnyPhotoSizeGiveTheTableWeight(t *testing.T) {
	item := `{"id":"a","name_ru":"яйцо варёное","group":"eggs","state":"boiled","count":3,"count_unit":"шт","photo":1}`
	it := onlyItem(t, reconcile(t, visionWith(item)))
	if !it.Piece || it.Source != sourcePiece || !near(it.Likely, 150, 0.5) {
		t.Fatalf("item %+v", it)
	}
	if want := math.Exp(2 * intervalZ * pieceSigma); !near(spread(it), want, 0.02) {
		t.Errorf("spread %v, want %v", spread(it), want)
	}
}

func TestASmallSideBothEstimatesAgreeOnIsNotRaisedToAPortion(t *testing.T) {
	berries := `{"id":"a","name_ru":"малина","group":"berries","state":"raw","photo":1,"shape":"sphere","dims_cm":{"a":2},"count":2,"count_unit":"шт","grams":{"likely":8}}`
	it := onlyItem(t, reconcile(t, visionWith(berries)))
	if it.Source == sourceClamped || it.Likely > 12 {
		t.Errorf("two raspberries weigh %v by %q", it.Likely, it.Source)
	}
	alone := `{"id":"a","name_ru":"рис","group":"refined_grains","photo":1,"grams":{"likely":5}}`
	if it := onlyItem(t, reconcile(t, visionWith(alone))); it.Source != sourceClamped || it.Likely <= 5 {
		t.Errorf("a lone guess of 5 g of rice stays %v by %q", it.Likely, it.Source)
	}
}

func TestAPieceWeightThePhotoContradictsIsDropped(t *testing.T) {
	cut := `{"id":"a","name_ru":"помидоры кусочками","group":"vegetables_other","state":"raw","count":3,"count_unit":"шт","photo":1,"grams":{"low":20,"likely":40,"high":70}}`
	it := onlyItem(t, reconcile(t, visionWith(cut)))
	if it.Piece || it.Source != sourceDirect || it.Likely != 40 {
		t.Errorf("three bits of a tomato weigh %v by %q", it.Likely, it.Source)
	}
	whole := `{"id":"a","name_ru":"помидор","group":"vegetables_other","state":"raw","count":3,"count_unit":"шт","photo":1,"grams":{"low":250,"likely":320,"high":420}}`
	if it := onlyItem(t, reconcile(t, visionWith(whole))); !it.Piece || it.Likely <= 320 || it.Likely >= 369 {
		t.Errorf("three whole tomatoes weigh %v by %q", it.Likely, it.Source)
	}
	cherry := `{"id":"a","name_ru":"томаты черри","group":"vegetables_other","state":"raw","count":7,"count_unit":"шт","photo":1,"grams":{"low":90,"likely":120,"high":150}}`
	if it := onlyItem(t, reconcile(t, visionWith(cherry))); !it.Piece || !near(it.Likely, 119.5, 1) {
		t.Errorf("seven cherry tomatoes weigh %v by %q", it.Likely, it.Source)
	}
}

func TestAHeapIsNotMultipliedByThePiecesInIt(t *testing.T) {
	heap := `{"id":"a","name_ru":"миндаль","group":"nuts_seeds","state":"raw","count":%d,"count_unit":"шт","photo":1,"shape":"heap_cap","dims_cm":{"a":8,"b":8,"h":2},"fill":0.8}`
	one := onlyItem(t, reconcile(t, visionWith(fmt.Sprintf(heap, 0)))).Volume.Likely
	many := onlyItem(t, reconcile(t, visionWith(fmt.Sprintf(heap, 40)))).Volume.Likely
	if one <= 0 || !near(many, one, 0.001) {
		t.Errorf("a heap of forty weighs %v, the same heap %v", many, one)
	}
}

func TestTheVesselCapacityLimitsALiquid(t *testing.T) {
	milk := `{"id":"a","name_ru":"Молоко","group":"dairy","photo":1,"shape":"liquid_in_vessel","dims_cm":{"a":7,"h":14}%s}`
	vessels := `,"vessels":[{"id":"v1","kind":"glass","capacity_ml":250}]`
	limited := onlyItem(t, reconcile(t, visionWith(strings.Replace(milk, "%s", `,"vessel":"v1"`, 1), vessels)))
	if !near(limited.Likely, 250*capacityLeeway*1.03, 0.5) {
		t.Errorf("limited by the glass: %v", limited.Likely)
	}
	free := onlyItem(t, reconcile(t, visionWith(strings.Replace(milk, "%s", "", 1))))
	if free.Likely < 400 {
		t.Errorf("the same milk without a glass: %v", free.Likely)
	}
}

func TestALiquidIsTakenFromTheCapacityWhenThereAreNoDimensions(t *testing.T) {
	milk := `{"id":"a","name_ru":"Молоко","group":"dairy","photo":1,"shape":"liquid","vessel":"v1"}`
	vessels := `,"vessels":[{"id":"v1","kind":"glass","capacity_ml":250,"fill_frac":0.8}]`
	it := onlyItem(t, reconcile(t, visionWith(milk, vessels)))
	if !near(it.Likely, 200*1.03, 0.5) {
		t.Errorf("milk %v", it.Likely)
	}
}

func TestAnImplausibleWeightIsClampedToTheGroupRange(t *testing.T) {
	item := `{"id":"a","name_ru":"рис","group":"refined_grains","photo":1,"grams":{"likely":5000}}`
	it := onlyItem(t, reconcile(t, visionWith(item)))
	if it.Source != sourceClamped || !near(it.Likely, plausibleHigh*218, 0.01) || it.High < it.Likely {
		t.Errorf("item %+v", it)
	}
}

func TestAnItemWithoutAnySizeGetsTheUsualPortion(t *testing.T) {
	r := reconcile(t, visionWith(`{"id":"a","name_ru":"рис","group":"refined_grains","photo":1}`))
	it := onlyItem(t, r)
	if it.Likely != 0 || it.Source != sourceUsual {
		t.Errorf("item %+v", it)
	}
	if line := it.Line(); line.Grams != 0 || line.Guess != 0 {
		t.Errorf("line %+v", line)
	}
	if !strings.Contains(strings.Join(r.Notes, "|"), "обычная порция") {
		t.Errorf("notes %v", r.Notes)
	}
}

func TestHiddenFryingOilBecomesAFlagAndOtherHiddenLinesBecomeItems(t *testing.T) {
	items := `{"id":"a","name_ru":"куриная грудка жареная","group":"poultry","state":"fried","photo":1,"grams":{"low":110,"likely":150,"high":190},"visible_fat":"glossy"},
{"id":"b","name_ru":"чай","group":"drinks","photo":1,"grams":{"likely":250}}`
	hidden := `,"hidden":[
{"what":"масло для жарки","for":"a","topic":"oil","grams":{"low":5,"likely":10,"high":15},"p_present":0.8},
{"what":"сахар в чае","for":"b","topic":"sugar","grams":{"likely":10},"p_present":0.9},
{"what":"соус","for":"a","topic":"sauce","grams":{"likely":30},"p_present":0.3}]`
	r := reconcile(t, visionWith(items, hidden))
	if len(r.Meals) != 1 || len(r.Meals[0].Items) != 3 {
		t.Fatalf("items %+v", r.Meals)
	}
	chicken := r.Meals[0].Items[0]
	if len(chicken.Flags) != 1 || chicken.Flags[0] != "на масле" {
		t.Errorf("chicken flags %v", chicken.Flags)
	}
	sugar := r.Meals[0].Items[2]
	if !sugar.Added || sugar.Group != Sweets || sugar.Likely != 10 || sugar.Source != sourceHidden || sugar.Low != 5 || sugar.High != 20 {
		t.Errorf("sugar %+v", sugar)
	}
	for _, it := range r.Meals[0].Items {
		if strings.Contains(it.Name, "соус") || strings.Contains(it.Name, "масло") {
			t.Errorf("an unexpected separate item %q", it.Name)
		}
	}
}

func TestDeepFryingIsFlaggedFromTheState(t *testing.T) {
	item := `{"id":"a","name_ru":"картофель фри","group":"vegetables_other","state":"deep_fried","photo":1,"grams":{"likely":120}}`
	it := onlyItem(t, reconcile(t, visionWith(item)))
	if len(it.Flags) != 1 || it.Flags[0] != "во фритюре" {
		t.Errorf("flags %v", it.Flags)
	}
}

func TestSeveralPhotosOfOneMealGiveOneSetOfItemsNotASum(t *testing.T) {
	text := `{"scene":{"kind":"food"},"photos":[{"i":1,"role":"overview","view":"top","meal":1},{"i":2,"role":"overview","view":"oblique","meal":1}],"items":[
{"id":"a","name_ru":"Рис белый варёный","group":"refined_grains","state":"boiled","photo":1,"grams":{"likely":180},"conf":0.8},
{"id":"b","name_ru":"Рис белый варёный","group":"refined_grains","state":"boiled","photo":2,"grams":{"likely":200},"conf":0.6}]}`
	it := onlyItem(t, reconcile(t, text))
	if len(it.Photos) != 2 {
		t.Errorf("photos %v", it.Photos)
	}
	if it.Likely != 180 {
		t.Errorf("the top view must win, got %v", it.Likely)
	}
	if it.Low > 200*math.Exp(-intervalZ*directSigmaLeast) || it.High < 200 {
		t.Errorf("the range %v-%v does not span both photos", it.Low, it.High)
	}
}

func TestThreePhotosGiveTheMedian(t *testing.T) {
	text := `{"scene":{"kind":"food"},"photos":[{"i":1,"view":"top","meal":1},{"i":2,"view":"oblique","meal":1},{"i":3,"view":"side","meal":1}],"items":[
{"id":"a","name_ru":"Рис белый варёный","group":"refined_grains","state":"boiled","photo":1,"grams":{"likely":180},"conf":0.8},
{"id":"b","name_ru":"Рис белый варёный","group":"refined_grains","state":"boiled","photo":2,"grams":{"likely":200}},
{"id":"c","name_ru":"Рис белый варёный","group":"refined_grains","state":"boiled","photo":3,"grams":{"likely":240}}]}`
	if it := onlyItem(t, reconcile(t, text)); it.Likely != 200 || len(it.Photos) != 3 {
		t.Errorf("item %+v", it)
	}
}

func TestTheSamePrintedWeightOnTwoPhotosIsNotDoubled(t *testing.T) {
	text := `{"scene":{"kind":"food"},"photos":[{"i":1,"view":"top","meal":1},{"i":2,"role":"label","meal":1}],"items":[
{"id":"a","name_ru":"йогурт","group":"dairy","photo":1,"grams":{"likely":300}},
{"id":"b","name_ru":"йогурт","group":"dairy","photo":2,"pack":{"net_g":330}}]}`
	if it := onlyItem(t, reconcile(t, text)); !it.Stated || it.Likely != 330 {
		t.Errorf("item %+v", it)
	}
}

func TestTwoPortionsOnOnePhotoAreSummed(t *testing.T) {
	text := visionWith(`{"id":"a","name_ru":"Рис белый варёный","group":"refined_grains","state":"boiled","photo":1,"grams":{"likely":180}},
{"id":"b","name_ru":"Рис белый варёный","group":"refined_grains","state":"boiled","photo":1,"grams":{"likely":120}}`)
	if it := onlyItem(t, reconcile(t, text)); it.Likely != 300 || it.Source != sourceSum {
		t.Errorf("item %+v", it)
	}
}

func TestDifferentMealsStaySeparate(t *testing.T) {
	text := `{"scene":{"kind":"food"},"photos":[{"i":1,"view":"top","meal":1},{"i":2,"view":"top","meal":2}],"items":[
{"id":"a","name_ru":"Рис белый варёный","group":"refined_grains","state":"boiled","photo":1,"grams":{"likely":180}},
{"id":"b","name_ru":"Рис белый варёный","group":"refined_grains","state":"boiled","photo":2,"grams":{"likely":200}}]}`
	r := reconcile(t, text)
	if len(r.Meals) != 2 || len(r.Meals[0].Items) != 1 || len(r.Meals[1].Items) != 1 || r.Meals[0].Items[0].Likely != 180 || r.Meals[1].Items[0].Likely != 200 {
		t.Errorf("meals %+v", r.Meals)
	}
}

func beforeAfter(before, after int) string {
	return `{"scene":{"kind":"food"},"photos":[{"i":1,"role":"before","view":"top","meal":1},{"i":2,"role":"after","view":"top","meal":1}],"items":[
{"id":"a","name_ru":"Рис белый варёный","group":"refined_grains","state":"boiled","photo":1,"grams":{"likely":` + strconv.Itoa(before) + `}},
{"id":"b","name_ru":"Рис белый варёный","group":"refined_grains","state":"boiled","photo":2,"grams":{"likely":` + strconv.Itoa(after) + `}}]}`
}

func TestABeforeAndAfterPairGivesWhatWasEaten(t *testing.T) {
	r := reconcile(t, beforeAfter(300, 100))
	if !r.Meals[0].Eaten {
		t.Fatal("the meal is not marked as eaten")
	}
	it := onlyItem(t, r)
	if !near(it.Likely, 200, 1e-9) || it.Source != sourceDiff || it.Stated || it.Low >= it.Likely || it.High <= it.Likely {
		t.Errorf("item %+v", it)
	}
}

func TestWhatWasNotEatenDropsOut(t *testing.T) {
	r := reconcile(t, beforeAfter(300, 300))
	if !r.Meals[0].Eaten || len(r.Meals[0].Items) != 0 {
		t.Errorf("items %+v", r.Meals[0].Items)
	}
}

func TestOnlyABeforePhotoIsAnOrdinaryMeal(t *testing.T) {
	text := `{"scene":{"kind":"food"},"photos":[{"i":1,"role":"before","view":"top","meal":1}],"items":[
{"id":"a","name_ru":"Рис белый варёный","group":"refined_grains","state":"boiled","photo":1,"grams":{"likely":300}}]}`
	r := reconcile(t, text)
	if r.Meals[0].Eaten || onlyItem(t, r).Likely != 300 {
		t.Errorf("result %+v", r)
	}
}

func TestALineKeepsTheEvidenceOfTheItem(t *testing.T) {
	stated := PhotoItem{Name: "рис", Group: RefinedGrains, Stated: true, Likely: 333}
	if l := stated.Line(); l.Grams != 335 || l.Guess != 0 || l.Group != "refined_grains" {
		t.Errorf("stated line %+v", l)
	}
	guessed := PhotoItem{Name: "рис", Likely: 152, Low: 100, High: 230}
	if l := guessed.Line(); l.Grams != 0 || l.Guess != 150 || l.GuessLow != 100 || l.GuessHigh != 230 {
		t.Errorf("guessed line %+v", l)
	}
	tiny := PhotoItem{Name: "соль", Likely: 3, Low: 0.2, High: 6}
	if l := tiny.Line(); l.Guess != 3 || l.GuessLow != 1 || l.GuessHigh != 6 {
		t.Errorf("tiny line %+v", l)
	}
	counted := PhotoItem{Name: "яйцо", Count: 3, Unit: "шт"}
	if l := counted.Line(); l.Amount != "3 шт" || l.Guess != 0 || l.Grams != 0 {
		t.Errorf("counted line %+v", l)
	}
}

func TestPhotoWeightWithARangeBecomesPhotoEvidence(t *testing.T) {
	est := &Estimator{Tables: defaultTables(t)}
	res := est.Estimate(context.Background(), []Line{{Name: "рис", Group: "refined_grains", State: "boiled", Guess: 200, GuessLow: 150, GuessHigh: 300}})
	it := res.Items[0]
	if it.Evidence != EvidencePhoto || it.Grams.Mid != 200 || it.Grams.Low != 150 || it.Grams.High != 300 {
		t.Fatalf("item %+v", it)
	}
	if want := math.Log(2) / (2 * intervalZ); !near(it.Grams.Sigma, want, 1e-6) {
		t.Errorf("sigma %v, want %v", it.Grams.Sigma, want)
	}
	if !strings.Contains(it.Basis, "по фото") {
		t.Errorf("basis %q", it.Basis)
	}
}

func TestPhotoRangeWithOneBoundIsCompleted(t *testing.T) {
	est := &Estimator{Tables: defaultTables(t)}
	res := est.Estimate(context.Background(), []Line{{Name: "рис", Group: "refined_grains", Guess: 200, GuessLow: 100}})
	if it := res.Items[0]; it.Evidence != EvidencePhoto || !near(it.Grams.High, 400, 1e-6) {
		t.Errorf("item %+v", it)
	}
}

func TestPersonalFactorsApplyOnceToPhotoEvidence(t *testing.T) {
	factors := FactorSet{All: Factor{Log: math.Log(1.2), Weight: 1}}
	est := &Estimator{Tables: defaultTables(t), Factors: factors}
	line := Line{Name: "рис", Group: "refined_grains", State: "boiled", Guess: 200, GuessLow: 150, GuessHigh: 300}
	it := est.Estimate(context.Background(), []Line{line}).Items[0]
	if !near(it.Factor, 1.2, 1e-9) || !near(it.Kcal()/it.BaseKcal, 1.2, 0.01) {
		t.Errorf("factor %v, kcal %v, base %v", it.Factor, it.Kcal(), it.BaseKcal)
	}
	plain := (&Estimator{Tables: defaultTables(t)}).Estimate(context.Background(), []Line{line}).Items[0]
	if plain.Factor != 1 || !near(plain.Kcal(), it.BaseKcal, 0.01) {
		t.Errorf("plain %+v, with factor base %v", plain, it.BaseKcal)
	}
}

func TestStatedPackWeightIsNotShiftedByPersonalFactors(t *testing.T) {
	factors := FactorSet{All: Factor{Log: math.Log(1.2), Weight: 1}}
	est := &Estimator{Tables: defaultTables(t), Factors: factors}
	it := est.Estimate(context.Background(), []Line{{Name: "йогурт", Group: "dairy", Grams: 330}}).Items[0]
	if it.Evidence != EvidenceStated || it.Grams.Mid != 330 || it.Factor != 1 {
		t.Errorf("item %+v", it)
	}
}

func TestOilSeenOnAReadyDishIsPartOfItsRecipe(t *testing.T) {
	items := `{"id":"a","name_ru":"пицца с ветчиной","group":"ready_dishes","state":"fried","photo":1,"grams":{"likely":270},"visible_fat":"glossy"},
{"id":"b","name_ru":"брокколи жареная","group":"vegetables_other","state":"fried","photo":1,"grams":{"likely":90},"visible_fat":"glossy"}`
	hidden := `,"hidden":[
{"what":"масло на пицце","for":"a","topic":"oil","grams":{"likely":8},"p_present":0.8},
{"what":"масло для жарки","for":"b","topic":"oil","grams":{"likely":8},"p_present":0.8}]`
	r := reconcile(t, visionWith(items, hidden))
	if len(r.Meals) != 1 || len(r.Meals[0].Items) != 2 {
		t.Fatalf("items %+v", r.Meals)
	}
	if pizza := r.Meals[0].Items[0]; len(pizza.Flags) != 0 {
		t.Errorf("pizza flags %v", pizza.Flags)
	}
	if broccoli := r.Meals[0].Items[1]; len(broccoli.Flags) != 1 || broccoli.Flags[0] != "на масле" {
		t.Errorf("broccoli flags %v", broccoli.Flags)
	}
}

func TestTheModelsOwnGuessIsNoSurerThanItProvedOnWeighedDishes(t *testing.T) {
	guess, ok := directEstimate(SeenItem{Grams: Range{Low: 140, Likely: 150, High: 160}})
	if !ok || guess.sigma < 0.5 {
		t.Fatalf("a narrow range from the model keeps sigma %v, want at least 0.5", guess.sigma)
	}
	fused, _, _, _ := fuse(guess, estimate{mid: 100, sigma: 0.5})
	if math.Abs(fused.mid-math.Sqrt(150*100)) > 1 {
		t.Errorf("equally sure guess and volume fuse to %v, want their geometric middle", fused.mid)
	}
}
