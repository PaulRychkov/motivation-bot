package worklog

import (
	"strings"
	"testing"

	"github.com/PaulRychkov/motivation-bot/internal/agent/openrouter"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

func fieldValue(fields []models.Field, label string) string {
	for _, f := range fields {
		if f.Label == label {
			return f.Value
		}
	}
	return ""
}

func TestAToolErrorIsAShortRussianReasonWithoutTechnicalTails(t *testing.T) {
	cases := []struct{ raw, want string }{
		{"", ""},
		{"ошибка инструмента: сервис не ответил вовремя", "Сервис не ответил вовремя"},
		{"Get \"http://tasks/api\": context deadline exceeded", "Сервис не ответил вовремя"},
		{"невалидные аргументы: invalid character 'x'", "Модель передала неверные аргументы"},
		{"неизвестный инструмент", "Такого инструмента нет"},
		{"сервис tasks недоступен", "Сервис задач недоступен"},
		{"сервис pomodoro недоступен", "Сервис помидора недоступен"},
		{"core 404 Not Found: запись не найдена (not_found)", "Запись не найдена"},
		{"connection refused", "Инструмент не сработал"},
		{"задача не найдена: Post http://tasks:8080/x", "Задача не найдена"},
	}
	for _, c := range cases {
		if got := ToolError(c.raw); got != c.want {
			t.Fatalf("%q: %q, ожидали %q", c.raw, got, c.want)
		}
	}
}

func TestAModelErrorIsAShortRussianReason(t *testing.T) {
	cases := []struct{ raw, want string }{
		{"", ""},
		{"openrouter 429 Too Many Requests: slow down", "Превышен лимит запросов к модели"},
		{"openrouter 402 Payment Required: insufficient credits", "Провайдеру не хватает средств на счёте"},
		{"openrouter 401 Unauthorized: bad key", "Провайдер не принял ключ доступа"},
		{`openrouter 403 Forbidden: {"error":{"message":"m is not available in your region","type":"model_unavailable_in_region"}}`, "Модель закрыта для этого региона"},
		{"openrouter 502 Bad Gateway: <html>", "Сбой на стороне провайдера модели"},
		{"openrouter 400 Bad Request: context", "Провайдер отклонил запрос"},
		{"openrouter request: context deadline exceeded", "Модель не ответила вовремя"},
		{"openrouter request: context canceled", "Запрос к модели отменён"},
		{"openrouter: пустой ответ", "Модель не написала ответ"},
		{"something strange", "Модель не ответила"},
	}
	for _, c := range cases {
		if got := LLMError(c.raw); got != c.want {
			t.Fatalf("%q: %q, ожидали %q", c.raw, got, c.want)
		}
	}
}

func TestAFailedToolCallKeepsItsRequestAndHidesTheRawText(t *testing.T) {
	entry := Tool("tasks_create_task", `{"title":"Зал","start_time":"19:00","days":[1,3]}`, "", "ошибка инструмента: сервис не ответил вовремя")
	if entry.Error != "Сервис не ответил вовремя" || entry.Summary != "" || !entry.SideEffect {
		t.Fatalf("%+v", entry)
	}
	if fieldValue(entry.Request, "Название") != "Зал" || fieldValue(entry.Request, "Начало") != "19:00" || fieldValue(entry.Request, "Дни") != "понедельник, среда" {
		t.Fatalf("запрос не по-русски: %+v", entry.Request)
	}
}

func TestADayReportIsSummarisedWithAndWithoutAScore(t *testing.T) {
	scored := Tool("get_day_report", `{"date":"2026-12-14"}`, `{"score":7.34,"productive_minutes":210,"distraction_minutes":0,"sport_minutes":45,"coverage_percent":80,"review":{"headline":"Работал ровно"}}`, "")
	if scored.Title != "Смотрю отчёт о дне: 14 декабря" || scored.Summary != "оценка 7,3 из 10" {
		t.Fatalf("%+v", scored)
	}
	for label, want := range map[string]string{"Оценка": "7,34", "Полезное время": "3 ч 30 мин", "Отвлечения": "0 мин", "Спорт": "45 мин", "Данных за день": "80 %", "Вывод": "Работал ровно"} {
		if got := fieldValue(scored.Response, label); got != want {
			t.Fatalf("%s: %q, ожидали %q", label, got, want)
		}
	}

	partial := Tool("get_day_report", `{}`, `{"score":8.3,"score_gaps":[{"key":"balance_phone","title":"отвлечения на телефоне"},{"key":"sport","title":"спорт"}]}`, "")
	if partial.Summary != "оценка 8,3 из 10 по неполным данным" || fieldValue(partial.Response, "Не учтено в оценке") != "отвлечения на телефоне, спорт" {
		t.Fatalf("%+v", partial)
	}

	unscored := Tool("get_day_report", `{}`, `{"productive_minutes":0,"blind":[{"what":"телефон","reason":"нет данных","remedy":"включить"},{"what":"сон"}],"review":{"headline":"День почти не виден"}}`, "")
	if unscored.Summary != "оценки нет, День почти не виден" {
		t.Fatalf("%q", unscored.Summary)
	}
	if fieldValue(unscored.Response, "Оценка") != "" || fieldValue(unscored.Response, "Не видно") != "телефон, сон" {
		t.Fatalf("%+v", unscored.Response)
	}
}

func TestADelegatedTaskShowsWhatTheHelperBroughtBack(t *testing.T) {
	done := Tool("delegate", `{"task":"когда был зал"}`, `{"status":"ok","answer":"в 09:45","facts":["14.12 09:45 зал"]}`, "")
	if done.Title != "Поручаю помощнику: «когда был зал»" || done.Summary != "в 09:45" || fieldValue(done.Request, "Поручение") != "когда был зал" || fieldValue(done.Response, "Факты") != "14.12 09:45 зал" || done.SideEffect {
		t.Fatalf("%+v", done)
	}
	for output, want := range map[string]string{
		`{"status":"not_found","missing":"записей нет"}`:                     "помощник не нашёл, записей нет",
		`{"status":"failed","missing":"помощник не справился: нет времени"}`: "помощник не справился: нет времени",
	} {
		if got := Tool("delegate", `{"task":"a"}`, output, "").Summary; got != want {
			t.Fatalf("%q, ожидали %q", got, want)
		}
	}
}

func TestAnOpenedSkillIsShownByItsRussianTitle(t *testing.T) {
	entry := Tool("open_skill", `{"name":"sport"}`, "правила", "")
	if entry.Title != "Открываю навык «Спорт»" || fieldValue(entry.Request, "Название") != "Спорт" {
		t.Fatalf("%+v", entry)
	}
	if SkillTitle("unknown") != "unknown" {
		t.Fatal("неизвестный навык показывается как есть")
	}
}

func TestAModelStepNamesWhatItDecidedOrItsRussianFailure(t *testing.T) {
	calls := []Call{{Name: "get_day_report", Args: `{"date":"2026-12-14"}`}, {Name: "get_profile", Args: `{}`}}
	title, summary, reason := Model("", calls, "", "")
	if title != TitleActions || reason != "" || !strings.Contains(summary, "Смотрю отчёт о дне") || !strings.Contains(summary, "Смотрю настройки бота") {
		t.Fatalf("%q %q %q", title, summary, reason)
	}
	if title, summary, _ := Model("", nil, "Привет, как дела?", ""); title != TitleAnswer || summary != "Привет, как дела?" {
		t.Fatalf("%q %q", title, summary)
	}
	if title, _, reason := Model(PurposePhoto, nil, "", "openrouter 429 Too Many Requests"); title != PurposePhoto || reason != "Превышен лимит запросов к модели" {
		t.Fatalf("%q %q", title, reason)
	}
}

func TestTheCoverageCheckFindsWhatIsNotDescribed(t *testing.T) {
	def := openrouter.Tool{Type: "function", Function: openrouter.ToolFunction{
		Name: "invented_tool",
		Parameters: map[string]any{"type": "object", "properties": map[string]any{
			"strange_argument": map[string]any{"type": "string"},
			"kind":             map[string]any{"type": "string", "enum": []string{"free_ping", "no_such_word"}},
			"items": map[string]any{"type": "array", "items": map[string]any{"type": "object", "properties": map[string]any{
				"grams": map[string]any{"type": "number"}, "inner_secret": map[string]any{"type": "string"},
			}}},
		}},
	}}
	got := strings.Join(Gaps([]openrouter.Tool{def}), "\n")
	for _, want := range []string{"нет заголовка", "strange_argument", "no_such_word", "inner_secret"} {
		if !strings.Contains(got, want) {
			t.Fatalf("нет %q в %q", want, got)
		}
	}
	for _, absent := range []string{"free_ping", "grams"} {
		if strings.Contains(got, absent) {
			t.Fatalf("лишнее %q в %q", absent, got)
		}
	}
	if gaps := Gaps([]openrouter.Tool{{Function: openrouter.ToolFunction{Name: "get_profile"}}}); len(gaps) != 0 {
		t.Fatalf("описанный инструмент без аргументов: %v", gaps)
	}
}
