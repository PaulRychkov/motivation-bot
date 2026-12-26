package tools

import "time"

// actionLabels name, in the user's words, what a tool that changes something did. The engine uses them to
// tell the user what was done when the model fails to write its own answer. Read-only tools are not listed.
var actionLabels = map[string]string{
	"tasks_create_task":        "создал задачу",
	"tasks_update_task":        "изменил задачу",
	"tasks_delete_task":        "удалил задачу",
	"tasks_mark":               "отметил задачу",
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
	"mute_nudges":              "отключил напоминания о работе",
	"edit_message":             "исправил своё сообщение",
	"delete_message":           "удалил своё сообщение",
	"ask_choice":               "показал вопрос с кнопками",
	"log_workout":              "записал тренировку",
	"ask_workout":              "показал форму тренировки",
	"set_program":              "сохранил программу",
	"log_meal":                 "записал еду",
	"show_dishes":              "показал карточки блюд",
	"log_body":                 "записал вес",
	"set_profile":              "сохранил данные о теле",
	"save_goal":                "записал цель",
	"delete_record":            "удалил запись",
	"switch_section":           "переключил раздел приложения",
	"revise_meal":              "пересчитал еду",
}

// ActionLabel says what a tool that changes something did, or "" for a read-only tool.
func ActionLabel(name string) string {
	return actionLabels[name]
}

var patience = map[string]time.Duration{"log_meal": 4 * time.Minute, "revise_meal": 4 * time.Minute, "log_workout": time.Minute, "delegate": 3 * time.Minute}

func Patience(name string) time.Duration { return patience[name] }

var aside = map[string]bool{
	"save_note":                true,
	"edit_message":             true,
	"delete_message":           true,
	"show_dishes":              true,
	"ask_choice":               true,
	"set_intervention_outcome": true,
}

func Aside(name string) bool { return aside[name] }
