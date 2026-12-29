package tools

import "time"

// actionLabels name, in the user's words, what a tool that changes something did. The engine uses them to
// tell the user what was done when the model fails to write its own answer. Read-only tools are not listed.
var actionLabels = map[string]string{
	"tasks_create_task":        "создал задачу",
	"tasks_update_task":        "изменил задачу",
	"tasks_delete_task":        "удалил задачу",
	"tasks_mark":               "отметил задачу",
	"tasks_shift":              "сдвинул события",
	"tasks_reschedule_missed":  "перенёс пропущенные дни",
	"tasks_topics":             "обновил темы",
	"pomodoro_start":           "запустил помидор",
	"pomodoro_control":         "переключил таймер",
	"pomodoro_set_slot":        "поменял слот плана",
	"pomodoro_update_settings": "сохранил настройки помидоров",
	"pomodoro_relabel_session": "переподписал сессию",
	"pomodoro_presets":         "обновил пресеты",
	"pomodoro_plan":            "обновил план помидоров",
	"update_profile":           "сохранил настройки профиля",
	"save_note":                "запомнил",
	"set_intervention_outcome": "отметил реакцию",
	"report_event":             "записал время события",
	"mute_nudges":              "поставил тишину",
	"edit_message":             "исправил своё сообщение",
	"delete_message":           "удалил своё сообщение",
	"ask_choice":               "показал вопрос с кнопками",
	"save_workout":             "записал тренировку",
	"move_workout":             "перенёс тренировку",
	"show_workout_form":        "показал форму тренировки",
	"set_program":              "сохранил программу",
	"log_meal":                 "записал еду",
	"show_dishes":              "показал карточки блюд",
	"log_body":                 "записал вес",
	"set_profile":              "сохранил данные о теле",
	"save_goal":                "записал цель",
	"delete_record":            "удалил запись",
	"switch_section":           "переключил раздел приложения",
	"edit_meal":                "исправил запись о еде",
}

// ActionLabel says what a tool that changes something did, or "" for a read-only tool.
func ActionLabel(name string) string {
	return actionLabels[name]
}

var patience = map[string]time.Duration{
	"log_meal": 4 * time.Minute, "edit_meal": 4 * time.Minute, "save_workout": time.Minute, "move_workout": time.Minute,
	"delegate": 3 * time.Minute, "web_search": 2 * time.Minute, "open_page": time.Minute, "look_at_photo": 2 * time.Minute, "ask_choice": 2 * time.Minute,
}

func Patience(name string) time.Duration { return patience[name] }
