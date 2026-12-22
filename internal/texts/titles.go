package texts

import "github.com/PaulRychkov/motivation-bot/internal/core/models"

const unknownKindTitle = "Фоновое сообщение"

var kindTitles = map[string]string{
	models.KindMorningPlan:      "Утренний план",
	models.KindEveningReview:    "Вечерний итог",
	models.KindDayReport:        "Отчёт о дне",
	models.KindDeadlineReminder: "Напоминание",
	models.KindPraise:           "Похвала",
	models.KindFreePing:         "Пинг",
	models.KindQuestion:         "Наблюдение",
	models.KindSelfReview:       "Проверка своих сообщений",
	models.KindOrder:            "Ответ на просьбу",
}

var reasonTitles = map[string]string{
	"activity_recent":     "Телефон за последние часы",
	"phone_limit":         "Лимит отвлечений исчерпан",
	"work_nudge":          "Дела стоят, телефон в руках",
	"stall_nudge":         "Работа стоит",
	"laptop_rest":         "Отдых за ноутбуком",
	"meeting_soon":        "Скоро событие",
	"meeting_start":       "Событие начинается",
	"meeting_no_pomodoro": "Событие идёт без помидора",
	"meeting_resume":      "Обещанное начало",
}

func KindTitle(kind string) string {
	if title := kindTitles[kind]; title != "" {
		return title
	}
	return unknownKindTitle
}

func ReasonTitle(reason string) string {
	return reasonTitles[reason]
}

func MessageTitle(kind, reason, task string) string {
	title := KindTitle(kind)
	if t := ReasonTitle(reason); t != "" {
		title = t
	}
	if task != "" {
		title += ": " + task
	}
	return title
}
