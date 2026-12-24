package app

import "testing"

func TestATitleNamesTheDayOfTheRecord(t *testing.T) {
	for title, want := range map[string]string{
		"Еда за 15.12":         "Еда за 14.12",
		"Еда за 15.12.2026":    "Еда за 14.12.2026",
		"Еда за 13.12, вечер":  "Еда за 14.12, вечер",
		"Еда за 14.12":         "Еда за 14.12",
		"Повтор набора с 2.12": "Повтор набора с 2.12",
		"Как 13.12":            "Как 13.12",
		"Набор от 13.12":       "Набор от 13.12",
		"15.12, день":          "14.12, день",
		"Сок 0.33 и 1.5 л":     "Сок 0.33 и 1.5 л",
		"Гречка с курицей":     "Гречка с курицей",
	} {
		if got := datedTitle(title, "2026-12-14"); got != want {
			t.Errorf("%q became %q, want %q", title, got, want)
		}
	}
}
