package texts

import "github.com/PaulRychkov/motivation-bot/internal/core/models"

var FallbackBodies = map[string]string{
	models.KindMorningPlan:      "Доброе утро! План на сегодня в планировщике, помидоры расставлены — поехали. Если что-то поменялось, напиши.",
	models.KindEveningReview:    "Вечер. Собрать итог дня не получилось, данные за день сохранены.",
	models.KindDeadlineReminder: "У одной из задач подходит срок, она в начале списка задач.",
	models.KindPraise:           "Задача закрыта — отличная работа! Так держать!",
	models.KindDayReport:        "Итог дня: собрать данные для отчёта не получилось — проверь, что помидор и приложение телефона на связи.",
}
