package printed

import (
	"strings"
	"testing"
)

const shop = "Видеокарта Inno3D RTX 5070 Twin X2 580 217 ₸ В корзину Рассрочка 48 351 ₸ в месяц. Код 118034. Энергия 254 ккал на 100 г, 38 г в батончике"

func missingIn(line string) string {
	var out []string
	for _, f := range Missing(Claims(line), shop) {
		out = append(out, f.Text)
	}
	return strings.Join(out, "|")
}

func TestClaimsAreComparedWithThePageThatIsCited(t *testing.T) {
	for line, want := range map[string]string{
		"- Inno3D RTX 5070 Twin X2 — 527 470 ₸ — https://itmag.kz/p/118999-inno3d": "527 470",
		"- Inno3D RTX 5070 Twin X2 — 580 217 ₸, проверено 10 часов назад":          "",
		"- рассрочка 48 351 ₸ на 12 мес":                                           "",
		"- 580,217 тг, скидка 7 %":                                                 "7",
		"- батончик 254 ккал на 100 г, штука 38 г":                                 "",
		"- модель N50702 и RTX-5070":                                               "",
	} {
		if got := missingIn(line); got != want {
			t.Errorf("%s: нет на странице %q, ожидалось %q", line, got, want)
		}
	}
}

func TestTheSameWeightInAnotherUnitIsTheSame(t *testing.T) {
	page := "Масса упаковки 0,38 кг, бутылка 500 мл"
	if missing := Missing(Claims("Кремобон — 380 г, вода 0,5 л, курс с 22.12"), page); len(missing) != 0 {
		t.Errorf("the page holds these figures in another unit: %+v", missing)
	}
	if missing := Missing(Claims("Кремобон — 390 г"), page); len(missing) != 1 {
		t.Errorf("a wrong weight passed: %+v", missing)
	}
}

func TestThePageShowsWhatItSaysInstead(t *testing.T) {
	line := "- Inno3D — 527 470 ₸"
	got := Beside(shop, Missing(Claims(line), shop))
	if len(got) != 2 || !strings.Contains(got[0], "Twin X2 580 217 ₸") || !strings.Contains(got[1], "48 351 ₸") {
		t.Errorf("места страницы: %q", got)
	}
}

func TestAnAddressEndsBeforeThePunctuation(t *testing.T) {
	got := Addresses("- 40 ккал — https://a.kz/x/компот?y=1, и ещё (https://b.kz/z).")
	if strings.Join(got, " ") != "https://a.kz/x/компот?y=1 https://b.kz/z" {
		t.Errorf("адреса: %q", got)
	}
}

func TestEnergyIsTakenFromThePage(t *testing.T) {
	for name, tc := range map[string]struct {
		page     string
		per100   float64
		holds    bool
		readable bool
	}{
		"printed for 100 g":      {"Компот. Калорийность 40 ккал на 100 г", 40, true, true},
		"counted from a serving": {"Порция 250 г. Энергетическая ценность: 310 ккал", 124, true, true},
		"another number":         {"Компот. Калорийность 40 ккал на 100 г", 85, false, true},
		"no energy on the page":  {"Компот вишнёвый, купить", 85, false, false},
	} {
		if holds, readable := HoldsEnergy(tc.page, tc.per100); holds != tc.holds || readable != tc.readable {
			t.Errorf("%s: %v %v", name, holds, readable)
		}
	}
}
