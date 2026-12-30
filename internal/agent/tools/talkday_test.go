package tools

import (
	"slices"
	"strings"
	"testing"
	"time"
)

func TestDaysAreReadFromWords(t *testing.T) {
	lived := time.Date(2026, 12, 28, 15, 0, 0, 0, time.UTC)
	for text, want := range map[string][]string{
		"выпиши список за вчера":                    {"2026-12-27"},
		"вчерашний ужин и сегодняшний завтрак":      {"2026-12-27", "2026-12-28"},
		"что было позавчера":                        {"2026-12-26"},
		"в пятницу жал лёжа":                        {"2026-12-25"},
		"за 24.12 и 2026-12-20":                     {"2026-12-24", "2026-12-20"},
		"капучино 0.3, сок 0.5, пиво 1.5 л, 0.33":   nil,
		"завтра пойду в зал":                        nil,
		"записывай каждый приём пищи, как я говорю": nil,
	} {
		if got := daysNamed(text, lived); !slices.Equal(got, want) {
			t.Errorf("%q: %v, want %v", text, got, want)
		}
	}
}

func TestAListSentAfterTalkingOfYesterdayIsNotTakenForToday(t *testing.T) {
	now := time.Date(2026, 12, 28, 15, 10, 0, 0, time.UTC)
	s := Scope{Now: func() time.Time { return now }, Told: now, Today: "2026-12-28", Asked: "капучино 0.3, бургер", JustBefore: "выпиши список за вчера"}
	err := s.talkedDay("", "")
	if err == nil || !strings.Contains(err.Error(), "27.12") || !strings.Contains(err.Error(), "выпиши список за вчера") {
		t.Fatalf("the day of the talk was not named: %v", err)
	}
	if err := s.talkedDay("2026-12-27", ""); err != nil {
		t.Errorf("the day of the talk was refused: %v", err)
	}
	if err := s.talkedDay("2026-12-28", "Когда была зафиксирована еда последний раз?"); err == nil {
		t.Error("words from another message explained the day")
	}
	s.Asked = "Сейчас перекусил:\nкапучино 0.3, бургер"
	if err := s.talkedDay("2026-12-28", "«сейчас  перекусил»"); err != nil {
		t.Errorf("an explained day was refused: %v", err)
	}
	s.Asked, s.Attached = "", []string{"photo"}
	if err := s.talkedDay("2026-12-28", ""); err != nil {
		t.Errorf("a photo sent now was refused: %v", err)
	}
	s.Attached = nil
	s.Asked = "теперь на сегодня: бургер"
	if err := s.talkedDay("2026-12-28", ""); err != nil {
		t.Errorf("a named day was refused: %v", err)
	}
}
