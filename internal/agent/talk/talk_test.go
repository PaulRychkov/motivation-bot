package talk

import (
	"strings"
	"testing"
	"time"
)

const argued = "Я посчитал по обычным порциям. Чтобы уточнить калорийность, нужно знать вес каждого продукта. Сколько граммов было гречки?"

func TestSentencesKeepDecimals(t *testing.T) {
	got := Sentences("Вышло 12.5 г белка. Записал!\nДальше обед")
	if strings.Join(got, "|") != "Вышло 12.5 г белка.|Записал!|Дальше обед" {
		t.Fatalf("%q", got)
	}
}

func TestRepeatIsSeenThroughOtherWords(t *testing.T) {
	m := Remember(argued)
	if !m.Repeats("Чтобы уточнить калорийность, нужно знать веса каждого продукта.") {
		t.Fatal("the same demand in other endings is a repeat")
	}
	if m.Repeats("Убрал лишнее масло и чипсы, стало 1480 ккал.") {
		t.Fatal("a new result is not a repeat")
	}
}

func TestNewNumbersAreNotARepeat(t *testing.T) {
	m := Remember("Итого за день 2640 ккал, белки 96, жиры 120, углеводы 240.")
	if m.Repeats("Итого за день 1900 ккал, белки 80, жиры 85, углеводы 200.") {
		t.Fatal("the corrected total was taken for a repeat")
	}
}

func TestGuardLeavesOnlyWhatIsNew(t *testing.T) {
	now := time.Date(2026, 12, 15, 22, 40, 0, 0, time.UTC)
	g := Guard{
		Asked:  "там нет и никогда не будет весов",
		Memory: Remember(argued),
		Wishes: Listen(now, []Said{{At: now.Add(-5 * time.Minute), Text: "прекрати что либо писать не по теме и задавать бессмысленные вопросы"}}),
	}
	if !g.Wishes.NoQuestions {
		t.Fatal("the ban on questions is not heard")
	}
	for name, tc := range map[string]struct{ draft, done, want string }{
		"all said before":       {argued, "", ""},
		"said before, but done": {argued, "1480 ккал · Б 96 · Ж 45 · У 170", "1480 ккал · Б 96 · Ж 45 · У 170"},
		"new words stay":        {"Уменьшил порции до 1480 ккал. Верно?", "", "Уменьшил порции до 1480 ккал."},
		"no inner kitchen":      {"Инструмент вернул ошибку. Порции уменьшил.", "", "Порции уменьшил."},
	} {
		if got := g.Settle(tc.draft, tc.done); got != tc.want {
			t.Errorf("%s: %q, want %q", name, got, tc.want)
		}
	}
	if n := len(g.Remarks(argued)); n != 2 {
		t.Fatalf("%d remarks to the argument, want the repeat and the question", n)
	}
}

func TestTheSameAnswerToTheSameQuestionIsAllowed(t *testing.T) {
	answer := "Сейчас идёт помидор на английский, осталось 12 минут."
	g := Guard{Asked: "что сейчас идёт?", Memory: Remember(answer)}
	if got := g.Settle(answer, ""); got != answer {
		t.Fatalf("%q", got)
	}
	if len(g.Remarks(answer)) != 0 {
		t.Fatal("an asked answer is not a repeat")
	}
}

func TestOldBanIsForgotten(t *testing.T) {
	now := time.Date(2026, 12, 15, 22, 40, 0, 0, time.UTC)
	if Listen(now, []Said{{At: now.Add(-30 * time.Hour), Text: "не задавай вопросов"}}).NoQuestions {
		t.Fatal("the ban must not outlive the day")
	}
	if Listen(now, []Said{{At: now, Text: "есть вопрос по тренировке"}}).NoQuestions {
		t.Fatal("a question of the user is not a ban")
	}
}

func TestQuestionsAreWrittenWhenAskedFor(t *testing.T) {
	ban := Wishes{NoQuestions: true}
	draft := "1. Чем вы гордитесь? 2. Что мешает?"
	if got := (Guard{Asked: "придумай два вопроса для собеседования", Wishes: ban}).Settle(draft, ""); got != draft {
		t.Fatalf("%q", got)
	}
	if (Guard{Asked: "прекрати задавать вопросы", Wishes: ban}).MayNotAsk() != true {
		t.Fatal("the ban itself mentions questions and stays a ban")
	}
}
