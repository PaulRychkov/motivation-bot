package gate

import "testing"

func TestAlienWord(t *testing.T) {
	for _, tc := range []struct{ draft, evidence, want string }{
		{"Ты писал «ещё дополню», но additions не пришло.", "Павел: ещё дополню", "additions"},
		{"Прошлый ответ был без 数据, теперь всё записано.", "", "数"},
		{"Проверил страницу Bombbar и creatine из твоей заметки.", "заметка: Creatine 5 г", ""},
		{"Смотри `explain analyze` и https://example.com/some-page, там видно индекс.", "", ""},
		{"Файл main.go собран.", "", ""},
		{"Sure, here is the letter you asked for.", "", ""},
	} {
		if got := alienWord(tc.draft, tc.evidence); got != tc.want {
			t.Errorf("%q: got %q, want %q", tc.draft, got, tc.want)
		}
	}
}
