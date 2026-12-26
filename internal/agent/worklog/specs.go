package worklog

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"

	"github.com/PaulRychkov/motivation-bot/internal/core/models"
	"github.com/PaulRychkov/motivation-bot/internal/texts"
)

type spec struct {
	title    func(call) string
	summary  func(call) string
	response func(call) []models.Field
	done     func(call) string
}

func fixed(s string) func(call) string {
	return func(call) string { return s }
}

func about(prefix, key string) func(call) string {
	return func(c call) string {
		if v := c.str(key); v != "" {
			return prefix + " " + quoted(v)
		}
		return prefix
	}
}

func orElse(text, otherwise string) string {
	if text != "" {
		return text
	}
	return otherwise
}

var (
	kcalRe     = regexp.MustCompile(`ккал ([\d,]+)`)
	answerRe   = regexp.MustCompile(`^([\d,]+) ккал · Б ([\d,]+) · Ж ([\d,]+) · У ([\d,]+)`)
	energyRe   = regexp.MustCompile(`^([\d,]+) ккал`)
	workoutsRe = regexp.MustCompile(`За 7 дней тренировок: (\d+)`)
	dayMealsRe = regexp.MustCompile(`(?s)записей: (\d+)\..*Весь день: (\d+) ккал`)
	loggedRe   = regexp.MustCompile(`дней с записями: (\d+) из (\d+)`)
	chatLineRe = regexp.MustCompile(`(?m)^\[\d\d\.\d\d `)
)

var specs = map[string]spec{
	"get_profile": {
		title: fixed("Смотрю настройки бота"),
		summary: func(c call) string {
			return joinFacts(figuresIf("утренний план в", c.field("morning_plan")), figuresIf("вечерний итог в", c.field("evening_review")))
		},
	},
	"update_profile": {
		title: func(c call) string {
			return "Меняю настройки бота: " + strings.ToLower(strings.Join(requestLabels(c), ", "))
		},
		summary: fixed("сохранено"),
	},
	"list_pending_interventions": {
		title: fixed("Смотрю, на какие сообщения бота ещё ждём реакцию"),
		summary: func(c call) string {
			return countWords(len(c.array()), "сообщение ждёт реакции", "сообщения ждут реакции", "сообщений ждут реакции", "таких сообщений нет")
		},
	},
	"set_intervention_outcome": {
		title: func(c call) string {
			return "Отмечаю реакцию на сообщение бота: " + c.requestWord("outcome")
		},
		summary: func(c call) string { return "отмечено: " + c.requestWord("outcome") },
	},
	"save_note": {
		title:   fixed("Запоминаю заметку"),
		summary: func(c call) string { return "запомнено: " + quoted(c.str("note")) },
	},
	"get_effectiveness_stats": {
		title:   fixed("Смотрю, как сработали напоминания бота"),
		summary: fixed("сводка по видам и исходам получена"),
	},
	"get_phone_activity": {
		title: fixed("Смотрю активность в телефоне"),
		summary: func(c call) string {
			o := c.object()
			if o == nil || o["updated_at"] == nil {
				return "данных с телефона нет"
			}
			return joinFacts("экран сегодня "+minutesOf(o["today_minutes"]), "отвлечения "+minutesOf(o["today_distracting_minutes"]))
		},
		response: func(c call) []models.Field {
			o := c.object()
			if o == nil {
				return nil
			}
			return fields(
				"Экран сегодня", minutesOf(o["today_minutes"]),
				"Отвлечения сегодня", minutesOf(o["today_distracting_minutes"]),
				"Сейчас открыто", scalarText(o["foreground_app"]),
			)
		},
	},
	"delegate": {
		title: about("Поручаю помощнику:", "task"),
		summary: func(c call) string {
			switch c.field("status") {
			case "ok":
				return orElse(c.field("answer"), "помощник ответил")
			case "not_found":
				return joinFacts("помощник не нашёл", c.field("missing"))
			}
			return orElse(c.field("missing"), "помощник не ответил")
		},
		response: func(c call) []models.Field {
			o := c.object()
			if o == nil {
				return nil
			}
			var facts []string
			list, _ := o["facts"].([]any)
			for _, fact := range list {
				if text := scalarText(fact); text != "" {
					facts = append(facts, text)
				}
			}
			return fields("Ответ", c.field("answer"), "Факты", strings.Join(facts, "; "), "Чего нет", c.field("missing"))
		},
	},
	"study_overview": {
		title: func(c call) string { return "Смотрю учёбу: " + c.day("date") },
		summary: func(c call) string {
			o := c.object()
			if o == nil {
				return "данных об учёбе нет"
			}
			return joinFacts("учёба "+minutesOf(o["minutes"]), figuresIf("осталось карточек", scalarText(o["cards"])))
		},
		response: func(c call) []models.Field {
			o := c.object()
			if o == nil {
				return nil
			}
			return fields(
				"Учёба", minutesOf(o["minutes"]),
				"Ответов", scalarText(o["answers"]),
				"Осталось карточек", scalarText(o["cards"]),
				"Следующий урок", scalarText(c.nested("next", "title")),
			)
		},
	},
	"report_event": {
		title: func(c call) string {
			if c.flag("cancelled") {
				return "Записываю, что события не было: " + quoted(c.str("event"))
			}
			return "Записываю время события " + quoted(c.str("event"))
		},
		summary: func(c call) string {
			if c.flag("cancelled") {
				return "отмечено: события не было"
			}
			return joinFacts(figuresIf("началось в", c.str("started_at")), figuresIf("закончилось в", c.str("ended_at")))
		},
	},
	"mute_nudges": {
		title: func(c call) string {
			if c.flag("off") {
				return "Снова включаю напоминания о работе"
			}
			return "Отключаю напоминания о работе"
		},
		summary: func(c call) string { return c.field("status") },
	},
	"get_day_report": {
		title: func(c call) string { return "Смотрю отчёт о дне: " + c.day("date") },
		summary: func(c call) string {
			o := c.object()
			if score, ok := o["score"].(float64); ok {
				text := "оценка " + number(math.Round(score*10)/10) + " из 10"
				if namesBy(o["score_gaps"], "title") != "" {
					text += " по неполным данным"
				}
				return text
			}
			return joinFacts("оценки нет", scalarText(c.nested("review", "headline")))
		},
		response: func(c call) []models.Field {
			o := c.object()
			if o == nil {
				return nil
			}
			return fields(
				"Оценка", scalarText(o["score"]),
				"Не учтено в оценке", namesBy(o["score_gaps"], "title"),
				"Полезное время", minutesOf(o["productive_minutes"]),
				"Отвлечения", minutesOf(o["distraction_minutes"]),
				"Спорт", minutesOf(o["sport_minutes"]),
				"Не видно", namesBy(o["blind"], "what"),
				"Данных за день", percentOf(o["coverage_percent"]),
				"Вывод", scalarText(c.nested("review", "headline")),
			)
		},
	},
	"list_recent_interventions": {
		title: fixed("Смотрю, что бот писал сам"),
		summary: func(c call) string {
			return countWords(len(c.array()), "сообщение", "сообщения", "сообщений", "сообщений не было")
		},
	},
	"get_journal": {
		title: func(c call) string {
			title := "Смотрю журнал: " + c.period()
			if c.has("kinds") {
				title += " (" + c.valueText("kinds", c.args["kinds"]) + ")"
			}
			return title
		},
		summary: func(c call) string {
			return countWords(lineCount(c.out, "- "), "событие", "события", "событий", "событий нет")
		},
	},
	"read_chat": {
		title: func(c call) string {
			if q := c.str("text"); q != "" {
				return "Ищу в переписке: " + quoted(q)
			}
			if c.has("date") || c.has("from") || c.has("to") {
				return "Читаю переписку: " + c.period()
			}
			return "Читаю последние сообщения"
		},
		summary: func(c call) string {
			return countWords(len(chatLineRe.FindAllString(c.out, -1)), "сообщение", "сообщения", "сообщений", "сообщений нет")
		},
	},
	"edit_message": {
		title:   fixed("Исправляю своё сообщение"),
		summary: fixed("исправлено"),
	},
	"delete_message": {
		title:   fixed("Удаляю своё сообщение"),
		summary: fixed("удалено"),
	},
	"ask_choice": {
		title: about("Задаю вопрос кнопками:", "question"),
		summary: func(c call) string {
			return "вопрос показан, " + texts.Count(len(c.list("options")), "вариант", "варианта", "вариантов")
		},
	},
	"log_workout": {
		title: func(c call) string {
			switch {
			case c.flag("not_done"):
				return "Записываю, что тренировки не было"
			case c.flag("as_planned"):
				return "Записываю тренировку: всё по программе"
			}
			return "Записываю тренировку: " + c.valueText("groups", c.args["groups"])
		},
		summary: func(c call) string {
			if c.flag("not_done") {
				return "записано: тренировки не было"
			}
			return "форма показана" + figuresAfter(", ", countWords(len(c.list("groups")), "группа", "группы", "групп", ""))
		},
	},
	"ask_workout": {
		title:   fixed("Показываю форму тренировки"),
		summary: fixed("форма показана"),
	},
	"log_meal": {
		title: func(c call) string {
			if c.has("meal") {
				return "Исправляю запись о еде"
			}
			if t := c.str("title"); t != "" {
				return "Записываю еду: " + t
			}
			return "Записываю еду: " + c.valueText("items", c.args["items"])
		},
		summary: func(c call) string {
			if m := answerRe.FindStringSubmatch(c.field("answer")); m != nil {
				return "записано " + m[1] + " ккал"
			}
			if kcal, ok := mealKcal(c.out); ok {
				return "записано " + kcal + " ккал"
			}
			return "таблица показана"
		},
		response: mealResponse,
	},
	"show_dishes": {
		title:   fixed("Показываю карточки частых блюд"),
		summary: fixed("карточки показаны"),
	},
	"health_knowledge": {
		title: about("Ищу в базе знаний:", "question"),
		summary: func(c call) string {
			if strings.HasPrefix(c.out, "Такого раздела нет") {
				return "подходящего раздела нет"
			}
			return countWords(strings.Count(c.out, "\n\n")+1, "раздел", "раздела", "разделов", "ничего не нашлось")
		},
	},
	"research_search": {
		title: about("Ищу исследования:", "query"),
		summary: func(c call) string {
			if n := lineCount(c.out, "- "); n > 0 {
				return countWords(n, "работа", "работы", "работ", "")
			}
			return "ничего не нашлось"
		},
	},
	"pomodoro_status": {
		title:   fixed("Смотрю таймер помидора"),
		summary: pomodoroState,
		response: func(c call) []models.Field {
			return pomodoroFacts(c.object())
		},
	},
	"pomodoro_start": {
		title: func(c call) string {
			switch {
			case c.has("task"):
				return "Запускаю помидор на задачу " + quoted(c.str("task"))
			case c.has("label"):
				return "Запускаю помидор: " + quoted(c.str("label"))
			case c.has("slot"):
				return "Запускаю помидор по слоту " + c.str("slot")
			}
			return "Запускаю следующий помидор по плану"
		},
		summary: pomodoroState,
		response: func(c call) []models.Field {
			return pomodoroFacts(c.object())
		},
	},
	"pomodoro_control": {
		title:   func(c call) string { return "Таймер помидора: " + c.requestWord("action") },
		summary: pomodoroState,
		response: func(c call) []models.Field {
			return pomodoroFacts(c.object())
		},
	},
	"pomodoro_plan": {
		title: func(c call) string {
			if c.flag("refresh") {
				return "Пересобираю план помидоров на сегодня"
			}
			return "Смотрю план помидоров на сегодня"
		},
		summary: func(c call) string {
			slots, done := c.array(), 0
			for _, s := range slots {
				if m, ok := s.(map[string]any); ok && strings.Contains(scalarText(m["state"]), "сделан") {
					done++
				}
			}
			if len(slots) == 0 {
				return "слотов нет"
			}
			return joinFacts(texts.Count(len(slots), "слот", "слота", "слотов"), figuresIf("сделано", strconv.Itoa(done)))
		},
	},
	"pomodoro_set_slot": {
		title:   func(c call) string { return "Меняю слот плана помидоров: " + c.str("slot") },
		summary: fixed("слот изменён"),
	},
	"pomodoro_get_settings": {
		title: fixed("Смотрю настройки помидора"),
		summary: func(c call) string {
			return joinFacts(figuresIf("фокус", minutesOf(c.object()["focus_minutes"])), figuresIf("короткий перерыв", minutesOf(c.object()["short_break_minutes"])))
		},
	},
	"pomodoro_update_settings": {
		title: func(c call) string {
			return "Меняю настройки помидора: " + strings.ToLower(strings.Join(requestLabels(c), ", "))
		},
		summary: fixed("сохранено"),
	},
	"pomodoro_sessions": {
		title: func(c call) string { return "Смотрю помидоры за день: " + c.day("date") },
		summary: func(c call) string {
			minutes := 0
			for _, s := range c.array() {
				if m, ok := s.(map[string]any); ok {
					if n, ok := m["focus_minutes"].(float64); ok {
						minutes += int(n)
					}
				}
			}
			if len(c.array()) == 0 {
				return "помидоров не было"
			}
			return joinFacts(texts.Count(len(c.array()), "сессия", "сессии", "сессий"), "в фокусе "+texts.Minutes(minutes))
		},
	},
	"pomodoro_relabel_session": {
		title:   fixed("Переподписываю сессию помидора"),
		summary: fixed("подпись изменена"),
	},
	"pomodoro_presets": {
		title: func(c call) string {
			name := quoted(c.str("name"))
			switch c.str("action") {
			case "save":
				return "Сохраняю пресет дня " + name
			case "delete":
				return "Удаляю пресет дня " + name
			case "assign":
				return "Закрепляю пресет дня " + name + " за днём: " + c.valueText("weekday", c.args["weekday"])
			}
			return "Смотрю пресеты дня"
		},
		summary: func(c call) string {
			switch c.str("action") {
			case "save":
				return "пресет сохранён"
			case "delete":
				return "пресет удалён"
			case "assign":
				return "пресет закреплён"
			}
			presets, _ := c.nested("presets").([]any)
			return countWords(len(presets), "пресет", "пресета", "пресетов", "пресетов нет")
		},
	},
	"pomodoro_activity": {
		title:   func(c call) string { return "Смотрю, что было на ноутбуке: " + c.day("date") },
		summary: fixed("данные трекера за день получены"),
	},
	"tasks_list_day": {
		title: func(c call) string { return "Смотрю задачи на " + c.day("date") },
		summary: func(c call) string {
			list, _ := c.nested("tasks").([]any)
			if len(list) == 0 {
				return "задач на день нет"
			}
			done, passed := 0, 0
			for _, t := range list {
				m, _ := t.(map[string]any)
				switch scalarText(m["status"]) {
				case "completed":
					done++
				case "skipped", "missed":
					passed++
				}
			}
			return joinFacts(texts.Count(len(list), "задача", "задачи", "задач"), figuresIf("сделано", numberIf(done)), figuresIf("пропущено", numberIf(passed)))
		},
	},
	"tasks_find": {
		title: func(c call) string {
			if q := c.str("query"); q != "" {
				return "Ищу задачи: " + quoted(q)
			}
			return "Смотрю все активные задачи"
		},
		summary: func(c call) string {
			return countWords(len(c.array()), "задача", "задачи", "задач", "ничего не нашлось")
		},
	},
	"tasks_create_task": {
		title:   about("Создаю задачу", "title"),
		summary: func(c call) string { return "создана " + quoted(c.fieldOf("task", "title")) },
		response: func(c call) []models.Field {
			return taskFacts(c)
		},
	},
	"tasks_update_task": {
		title:   about("Меняю задачу", "task"),
		summary: func(c call) string { return "изменена " + quoted(c.fieldOf("task", "title")) },
		response: func(c call) []models.Field {
			return taskFacts(c)
		},
	},
	"tasks_delete_task": {
		title:   about("Удаляю задачу", "task"),
		summary: func(c call) string { return "удалена " + quoted(c.field("title")) },
	},
	"tasks_mark": {
		title: func(c call) string {
			return "Отмечаю задачу " + quoted(orElse(c.str("task"), "дня")) + ": " + c.requestWord("action")
		},
		summary: func(c call) string {
			status := map[string]string{"completed": "сделана", "skipped": "пропущена", "pending": "ещё не сделана", "missed": "пропущена"}[c.field("status")]
			return joinFacts(quoted(c.field("title"))+" "+status, figuresIf("добавлено", minutesOf(c.object()["done_minutes"])))
		},
	},
	"tasks_reschedule_missed": {
		title:   about("Переношу пропущенные дни задачи", "task"),
		summary: fixed("пропущенные дни перенесены"),
	},
	"tasks_topics": {
		title: func(c call) string {
			topic := quoted(orElse(c.str("topic"), c.str("name")))
			switch c.str("action") {
			case "create":
				return "Создаю тему задач " + topic
			case "rename":
				return "Переименовываю тему задач " + topic
			case "move":
				return "Переношу тему задач " + topic
			case "archive":
				return "Скрываю тему задач " + topic
			case "delete":
				return "Удаляю тему задач " + topic
			}
			return "Смотрю темы задач"
		},
		summary: func(c call) string {
			action := c.str("action")
			if action == "" || action == "list" {
				return countWords(len(c.array()), "тема", "темы", "тем", "тем нет")
			}
			return map[string]string{"create": "тема создана", "rename": "тема переименована", "move": "тема перенесена", "archive": "тема скрыта", "delete": "тема удалена"}[action]
		},
	},
	"sport_overview": {
		title: fixed("Смотрю спорт: программу и историю тренировок"),
		summary: func(c call) string {
			if strings.HasPrefix(c.out, "Программы нет") {
				return "программы нет"
			}
			if m := workoutsRe.FindStringSubmatch(c.out); m != nil {
				return "тренировок за неделю: " + m[1]
			}
			return "данные получены"
		},
	},
	"set_program": {
		title: about("Сохраняю программу тренировок", "title"),
		summary: func(c call) string {
			return "программа сохранена: " + texts.Count(len(c.list("days")), "день", "дня", "дней")
		},
		done: about("Сохранена программа тренировок", "title"),
	},
	"nutrition_overview": {
		title: func(c call) string {
			days := 7
			if n, ok := c.num("days"); ok && n > 0 {
				days = int(n)
			}
			return "Смотрю питание за " + texts.Count(days, "день", "дня", "дней")
		},
		summary: func(c call) string {
			if strings.Contains(c.out, "Еда за этот период не записана") {
				return "еда за период не записана"
			}
			if m := loggedRe.FindStringSubmatch(c.out); m != nil {
				return "дней с записями: " + m[1] + " из " + m[2]
			}
			return "данные получены"
		},
	},
	"meals_of_day": {
		title: func(c call) string { return "Смотрю всю еду за день: " + c.day("date") },
		summary: func(c call) string {
			if m := dayMealsRe.FindStringSubmatch(c.out); m != nil {
				return "записей: " + m[1] + ", за день " + m[2] + " ккал"
			}
			return "еда за день не записана"
		},
	},
	"food_search": {
		title: about("Ищу состав продукта:", "query"),
		summary: func(c call) string {
			if strings.HasPrefix(c.out, "В таблице такого нет") {
				return "ничего не нашлось"
			}
			return countWords(lineCount(c.out, "- id "), "продукт", "продукта", "продуктов", "ничего не нашлось")
		},
	},
	"body_overview": {
		title:   fixed("Смотрю вес и состав тела"),
		summary: func(c call) string { return firstLine(c.out) },
	},
	"log_body": {
		title: func(c call) string {
			return "Записываю " + strings.ToLower(joinFacts(bodyParts(c)...))
		},
		summary: func(c call) string { return "записано: " + strings.ToLower(joinFacts(bodyParts(c)...)) },
		done:    func(c call) string { return "Записано: " + strings.ToLower(joinFacts(bodyParts(c)...)) },
	},
	"set_profile": {
		title: func(c call) string {
			return "Сохраняю данные о теле: " + strings.ToLower(strings.Join(requestLabels(c), ", "))
		},
		summary: fixed("сохранено"),
		done: func(c call) string {
			return "Сохранены данные о теле: " + strings.ToLower(strings.Join(requestLabels(c), ", "))
		},
	},
	"list_goals": {
		title: fixed("Смотрю цели"),
		summary: func(c call) string {
			return countWords(lineCount(c.out, "- "), "цель", "цели", "целей", "целей нет")
		},
	},
	"save_goal": {
		title: func(c call) string {
			if c.has("goal") && !c.has("title") {
				return "Записываю ход цели"
			}
			return about("Записываю цель", "title")(c)
		},
		summary: fixed("записано во вкладку «Цели»"),
		done: func(c call) string {
			if c.has("goal") && !c.has("title") {
				return "Записан ход цели"
			}
			return about("Записана цель", "title")(c)
		},
	},
	"delete_record": {
		title:   func(c call) string { return "Удаляю запись: " + c.requestWord("kind") },
		summary: fixed("удалено"),
		done:    func(c call) string { return "Удалена запись: " + c.requestWord("kind") },
	},
	"open_skill": {
		title: func(c call) string {
			return fmt.Sprintf("Открываю навык «%s»", SkillTitle(c.str("name")))
		},
		summary: fixed("правила и инструменты получены"),
	},
	"switch_section": {
		title: func(c call) string {
			if c.has("section") {
				return "Переключаю раздел приложения"
			}
			return "Смотрю разделы приложения"
		},
		summary: func(c call) string {
			if c.has("section") {
				return "раздел " + map[bool]string{true: "включён", false: "выключен"}[c.flag("on")]
			}
			return countWords(lineCount(c.out, "- "), "раздел", "раздела", "разделов", "разделов нет")
		},
	},
	"revise_meal": {
		title: func(c call) string {
			if kcal, ok := c.num("total_kcal"); ok && kcal > 0 {
				return "Пересчитываю еду: всего было " + number(kcal) + " ккал"
			}
			if c.has("verdict") {
				return "Пересчитываю еду: " + c.requestWord("verdict")
			}
			return "Пересчитываю еду: " + c.valueText("items", c.args["items"])
		},
		summary: func(c call) string {
			if strings.Contains(c.field("answer"), "удалена целиком") {
				return "запись удалена"
			}
			before, after := energyRe.FindStringSubmatch(c.field("before")), energyRe.FindStringSubmatch(c.field("after"))
			if before != nil && after != nil {
				return "было " + before[1] + " ккал, стало " + after[1]
			}
			return "пересчитано"
		},
		response: func(c call) []models.Field {
			m := answerRe.FindStringSubmatch(c.field("answer"))
			if m == nil {
				return nil
			}
			return fields("Калории", m[1], "Белки", m[2], "Жиры", m[3], "Углеводы", m[4], "Было", c.field("before"))
		},
		done: func(c call) string { return "Еда пересчитана" },
	},
}

func mealResponse(c call) []models.Field {
	if m := answerRe.FindStringSubmatch(c.field("answer")); m != nil {
		return fields("Калории", m[1], "Белки", m[2], "Жиры", m[3], "Углеводы", m[4])
	}
	return mealFacts(c.out)
}

func figuresIf(label, value string) string {
	if strings.TrimSpace(value) == "" {
		return ""
	}
	return label + " " + value
}

func figuresAfter(separator, text string) string {
	if text == "" {
		return ""
	}
	return separator + text
}

func numberIf(n int) string {
	if n == 0 {
		return ""
	}
	return strconv.Itoa(n)
}

func namesBy(v any, key string) string {
	var names []string
	items, _ := v.([]any)
	for _, item := range items {
		if line, ok := item.(map[string]any); ok {
			if name := scalarText(line[key]); name != "" {
				names = append(names, name)
			}
		}
	}
	return strings.Join(names, ", ")
}

func minutesOf(v any) string {
	n, ok := v.(float64)
	if !ok {
		return ""
	}
	if n < 0.5 {
		return "0 мин"
	}
	return texts.Minutes(int(math.Round(n)))
}

func percentOf(v any) string {
	if n, ok := v.(float64); ok {
		return number(n) + " %"
	}
	return ""
}

func fields(pairs ...string) []models.Field {
	var out []models.Field
	for i := 0; i+1 < len(pairs); i += 2 {
		if pairs[i+1] != "" {
			out = append(out, models.Field{Label: pairs[i], Value: pairs[i+1]})
		}
	}
	return out
}

func requestLabels(c call) []string {
	var out []string
	for _, f := range c.requestFields() {
		out = append(out, f.Label)
	}
	return out
}

func (c call) requestWord(key string) string {
	v := c.str(key)
	if word, ok := valueWord(c.tool, v); ok && enumArgs[key] {
		return word
	}
	return v
}

func (c call) fieldOf(parent, key string) string {
	if m, ok := c.object()[parent].(map[string]any); ok {
		return scalarText(m[key])
	}
	return c.field(key)
}

func taskFacts(c call) []models.Field {
	task, ok := c.object()["task"].(map[string]any)
	if !ok {
		return nil
	}
	return fields(
		"Задача", scalarText(task["title"]),
		"Время", scalarText(task["time"]),
		"Объём", minutesOf(task["effort_minutes"]),
		"День", dayText(scalarText(task["date"])),
		"Срок", dayText(scalarText(task["due"])),
	)
}

func bodyParts(c call) []string {
	var parts []string
	if v := c.str("weight"); v != "" {
		parts = append(parts, "вес "+v+" кг")
	}
	if v := c.str("fat"); v != "" {
		parts = append(parts, "жир "+v+" %")
	}
	if v := c.str("resting_hr"); v != "" {
		parts = append(parts, "пульс покоя "+v)
	}
	if len(parts) == 0 {
		parts = append(parts, "данные о теле")
	}
	return parts
}

var phaseWords = map[string]string{"idle": "таймер стоит", "focus": "идёт помидор", "short_break": "идёт короткий перерыв", "long_break": "идёт длинный перерыв"}

func pomodoroState(c call) string {
	o := c.object()
	if o == nil {
		return ""
	}
	text := phaseWords[scalarText(o["phase"])]
	if paused, _ := o["paused"].(bool); paused {
		text = "помидор на паузе"
	}
	if what := orElse(scalarText(o["task"]), scalarText(o["label"])); what != "" && scalarText(o["phase"]) == "focus" {
		text += " " + quoted(what)
	}
	if left, ok := o["remaining_minutes"].(float64); ok && scalarText(o["phase"]) != "idle" {
		text += ", осталось " + texts.Minutes(int(math.Ceil(left)))
	}
	return joinFacts(text, figuresIf("сегодня сделано", scalarText(o["completed_today"])))
}

func pomodoroFacts(o map[string]any) []models.Field {
	if o == nil {
		return nil
	}
	return fields(
		"Сейчас", phaseWords[scalarText(o["phase"])],
		"Задача", orElse(scalarText(o["task"]), scalarText(o["label"])),
		"Осталось", minutesOf(o["remaining_minutes"]),
		"Сделано сегодня", scalarText(o["completed_today"]),
	)
}

func mealKcal(card string) (string, bool) {
	total, found := 0.0, false
	for _, line := range strings.Split(card, "\n") {
		m := kcalRe.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		n, err := strconv.ParseFloat(strings.Replace(m[1], ",", ".", 1), 64)
		if err != nil {
			continue
		}
		if strings.HasPrefix(line, "Итого:") {
			return number(math.Round(n)), true
		}
		total += n
		found = true
	}
	return number(math.Round(total)), found
}

var mealColumns = []struct{ head, label string }{
	{"ккал", "Калории"}, {"Б", "Белки"}, {"Ж", "Жиры"}, {"У", "Углеводы"}, {"Кл", "Клетчатка"},
}

func mealFacts(card string) []models.Field {
	var row string
	for _, line := range strings.Split(card, "\n") {
		if strings.HasPrefix(line, "Итого:") {
			row = line
			break
		}
		if row == "" && kcalRe.MatchString(line) {
			row = line
		}
	}
	var out []models.Field
	words := strings.Fields(row)
	for _, col := range mealColumns {
		for i := 0; i+1 < len(words); i++ {
			if words[i] == col.head {
				out = append(out, models.Field{Label: col.label, Value: words[i+1]})
				break
			}
		}
	}
	return out
}

func SkillTitle(name string) string {
	if title, ok := skillTitles[name]; ok {
		return title
	}
	return name
}

var skillTitles = map[string]string{
	"day": "Разбор дня", "goals": "Цели и тело", "nutrition": "Питание", "pomodoro": "Помидоры",
	"settings": "Настройки бота", "sport": "Спорт", "study": "Учёба", "tasks": "Задачи",
}
