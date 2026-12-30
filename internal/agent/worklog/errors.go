package worklog

import (
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"github.com/PaulRychkov/motivation-bot/internal/texts"
)

const (
	errorLimit       = 160
	genericToolError = "Инструмент не сработал"
	genericLLMError  = "Модель не ответила"
	NoMoney          = "Провайдеру не хватает средств на счёте"
)

var (
	gatewayStatus = regexp.MustCompile(`openrouter (\d{3})`)
	serviceDown   = regexp.MustCompile(`сервис (\w+) недоступен`)
	coreEnvelope  = regexp.MustCompile(`^core \d+ [A-Za-z ]+: `)
	codeInParens  = regexp.MustCompile(`\s*\([a-z_]+\)`)
	serviceTitles = map[string]string{"tasks": "задач", "pomodoro": "помидора"}
	techTails     = []string{": Post ", ": Get ", ": Put ", ": Delete ", ": dial ", ": http", " http://", " https://", ": {"}
)

func hasCyrillic(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Cyrillic, r) {
			return true
		}
	}
	return false
}

func sentence(s string) string {
	return texts.Capitalize(strings.TrimSpace(strings.TrimRight(s, " .")))
}

func ToolError(raw string) string {
	text := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(raw), "ошибка инструмента: "))
	lower := strings.ToLower(text)
	switch {
	case text == "":
		return ""
	case strings.Contains(lower, "не ответил вовремя"), strings.Contains(lower, "deadline exceeded"), strings.Contains(lower, "timeout"):
		return "Сервис не ответил вовремя"
	case strings.Contains(lower, "невалидные аргументы"), strings.Contains(lower, "не являются json"):
		return "Модель передала неверные аргументы"
	case strings.Contains(lower, "неизвестный инструмент"):
		return "Такого инструмента нет"
	case strings.Contains(lower, "не настроен"):
		return "Сервис не настроен"
	}
	if m := serviceDown.FindStringSubmatch(text); m != nil {
		if title, ok := serviceTitles[m[1]]; ok {
			return "Сервис " + title + " недоступен"
		}
		return "Сервис недоступен"
	}
	text = coreEnvelope.ReplaceAllString(text, "")
	text = codeInParens.ReplaceAllString(text, "")
	for _, cut := range techTails {
		if i := strings.Index(text, cut); i > 0 {
			text = text[:i]
		}
	}
	if !hasCyrillic(text) {
		return genericToolError
	}
	return sentence(texts.Shorten(text, errorLimit))
}

func LLMError(raw string) string {
	lower := strings.ToLower(raw)
	status := 0
	if m := gatewayStatus.FindStringSubmatch(lower); m != nil {
		status, _ = strconv.Atoi(m[1])
	}
	has := func(words ...string) bool {
		for _, w := range words {
			if strings.Contains(lower, w) {
				return true
			}
		}
		return false
	}
	switch {
	case raw == "":
		return ""
	case status == http.StatusTooManyRequests, has("rate limit", "too many requests"):
		return "Превышен лимит запросов к модели"
	case status == http.StatusPaymentRequired, has("insufficient", "credits", "balance"):
		return NoMoney
	case has("unavailable_in_region", "available in your region"):
		return "Модель закрыта для этого региона"
	case has("model_not_found"):
		return "У провайдера нет такой модели"
	case status == http.StatusUnauthorized, status == http.StatusForbidden, has("unauthorized", "api key"):
		return "Провайдер не принял ключ доступа"
	case has("deadline exceeded", "timeout", "timed out"):
		return "Модель не ответила вовремя"
	case has("context canceled"):
		return "Запрос к модели отменён"
	case status >= http.StatusInternalServerError, has("bad gateway", "service unavailable"):
		return "Сбой на стороне провайдера модели"
	case status >= http.StatusBadRequest:
		return "Провайдер отклонил запрос"
	case has("пустой ответ", "пустым текстом", "не дала ответа"):
		return "Модель не написала ответ"
	case has("parse openrouter"):
		return "Ответ провайдера не удалось разобрать"
	}
	return genericLLMError
}
