package transcript

import "testing"

func TestTheSamePhraseInARowStaysOnce(t *testing.T) {
	for in, want := range map[string]string{
		"Исправил. Я не буду ничего менять.\n\nЯ не буду ничего менять.\n\nЯ не буду ничего менять.": "Исправил. Я не буду ничего менять.",
		"Капучино 300 мл, 123 ккал. Капучино 300 мл, 123 ккал. Итог 2700.":                           "Капучино 300 мл, 123 ккал. Итог 2700.",
		"1. Кофе — 5 ккал\n2. Чай — 5 ккал\nДа\nДа":                                                  "1. Кофе — 5 ккал\n2. Чай — 5 ккал\nДа\nДа",
		"Вес 2.5 кг… и всё? Да! Нет":                                                                 "Вес 2.5 кг… и всё? Да! Нет",
		"": "",
	} {
		if got := Once(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}
