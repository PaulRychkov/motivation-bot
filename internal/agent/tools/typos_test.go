package tools

import "testing"

func TestAQuoteIsHisWordsEvenWithHisTyposCorrected(t *testing.T) {
	heard := []string{"Данные по залу должны быть доступны \n\nС окончания зала дошел до дома и подготовился к раьоте", "запкскай помдиор"}
	for quote, want := range map[string]bool{
		"С окончания зала дошел до дома и подготовился к работе": true,
		"подготовился к работе":                                  true,
		"запускай помидор":                                       true,
		"дошёл до дома":                                          true,
		"запусти помидор":                                        false,
		"подготовился к отдыху":                                  false,
		"да":                                                     false,
		"":                                                       false,
	} {
		if got := quoted(quote, heard); got != want {
			t.Errorf("quoted(%q) = %v, want %v", quote, got, want)
		}
	}
}
