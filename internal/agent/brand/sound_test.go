package brand

import "testing"

func TestAMarkIsFoundInHisOwnSpelling(t *testing.T) {
	for _, tc := range []struct{ mark, message, want string }{
		{"Ferrero Rocher", "Фереро Роше 1 штука", "фереро роше"},
		{"Ferrero", "1 Ферреро Роше", "ферреро"},
		{"Hardee's", "Хардис маленькая картошка, соус ранч", "хардис"},
		{"Hardee's", "заехал в хардиса, взял бургер", "хардиса"},
		{"Choco Boys", "Чокобойс одна маленькая упаковка", "чокобойс"},
		{"Choco Boy", "чоко бой маленький", "чоко бой"},
		{"Parmalat", "50мл капучино пармалат", "пармалат"},
		{"Bombbar", "Упаковка ПП сухариков бомбар", "бомбар"},
		{"7Days", "батончик севендейс", "севендейс"},
		{"Dr Pepper", "банка др пеппера", "др пеппера"},
		{"Doritos", "пачка доритосов", "доритосов"},
		{"Lay's", "лэйс с крабом", "лэйс"},
		{"Coca-Cola", "кока кола без сахара", "кока кола"},
		{"Buldak", "лапша булдак острая", "булдак"},
		{"Fanta", "Фанта 0.2", "фанта"},
		{"After Eight", "порция шоколада after eight", "after eight"},
		{"Мираторг", "котлета с макаронами", ""},
		{"Danone", "йогурт с фруктами и мёдом", ""},
		{"Lay's", "лосось с рисом и лист салата", ""},
		{"Parmalat", "капучино 0.3", ""},
		{"KFC", "стрипсы из кфс", "кфс"},
	} {
		if got := Written(tc.mark, tc.message); got != tc.want {
			t.Errorf("%s in %q: %q, want %q", tc.mark, tc.message, got, tc.want)
		}
	}
}
