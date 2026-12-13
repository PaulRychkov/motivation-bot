package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/PaulRychkov/motivation-bot/internal/agent/coreclient"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

func NewCoreTools(core *coreclient.Client, chatID int64) *Static {
	s := NewStatic()

	s.Add("get_profile",
		"Настройки бота для пользователя: таймзона, время утреннего плана, вечернего итога и отчёта о дне, тихие часы, бюджет свободных пингов, тон, персона, пауза проактивных сообщений.",
		nil,
		func(ctx context.Context, _ json.RawMessage) (string, error) {
			p, err := core.Profile(ctx, chatID)
			if err != nil {
				return "", err
			}
			return MustJSON(ProfileView(p)), nil
		})

	s.Add("update_profile",
		"Изменить настройки бота. Передавай только то, что меняется. Время — HH:MM, «нет» убирает тихие часы, отчёт по своему времени или паузу. Пауза: pause_until=YYYY-MM-DD (или «завтра») — до какого дня включительно бот молчит сам.",
		obj(map[string]any{
			"timezone":               prop("string", "IANA-таймзона, например Europe/Moscow"),
			"morning_plan":           prop("string", "время утреннего плана HH:MM"),
			"evening_review":         prop("string", "время вечернего итога HH:MM"),
			"day_report":             prop("string", "время отчёта о дне HH:MM"),
			"quiet_start":            prop("string", "начало тихих часов HH:MM"),
			"quiet_end":              prop("string", "конец тихих часов HH:MM"),
			"free_ping_daily_budget": prop("integer", "сколько свободных пингов в день"),
			"default_tone":           enumProp([]string{"gentle", "neutral", "energetic", "strict", "humorous"}, "тон сообщений"),
			"persona":                prop("string", "как боту себя вести; «нет» — убрать"),
			"pause_until":            prop("string", "YYYY-MM-DD или «нет» — снять паузу"),
		}),
		func(ctx context.Context, args json.RawMessage) (string, error) {
			current, err := core.Profile(ctx, chatID)
			if err != nil {
				return "", err
			}
			patch, err := ProfilePatch(args, current.Timezone)
			if err != nil {
				return "", err
			}
			p, err := core.UpdateProfile(ctx, chatID, patch)
			if err != nil {
				return "", err
			}
			return MustJSON(map[string]any{"status": "сохранено", "profile": ProfileView(p)}), nil
		})

	s.Add("list_pending_interventions",
		"Список интервенций бота с открытым окном ожидания (outcome pending/partial).",
		nil,
		func(ctx context.Context, _ json.RawMessage) (string, error) {
			list, err := core.PendingInterventions(ctx, chatID)
			if err != nil {
				return "", err
			}
			return MustJSON(list), nil
		})

	s.Add("set_intervention_outcome",
		"Закрыть интервенцию исходом из диалога: refused (пользователь отказался) или rescheduled (перенёс). Также допустимы activated/partial/ignored.",
		map[string]any{
			"type":     "object",
			"required": []string{"intervention_id", "outcome"},
			"properties": map[string]any{
				"intervention_id": map[string]any{"type": "string", "description": "UUID интервенции"},
				"outcome":         map[string]any{"type": "string", "enum": []string{"activated", "partial", "ignored", "refused", "rescheduled"}},
			},
		},
		func(ctx context.Context, args json.RawMessage) (string, error) {
			var in struct {
				InterventionID string `json:"intervention_id"`
				Outcome        string `json:"outcome"`
			}
			if err := json.Unmarshal(args, &in); err != nil {
				return "", fmt.Errorf("невалидные аргументы: %w", err)
			}
			id, err := uuid.Parse(in.InterventionID)
			if err != nil {
				return "", fmt.Errorf("intervention_id должен быть UUID: %w", err)
			}
			if err := core.SetInterventionOutcome(ctx, id, in.Outcome); err != nil {
				return "", err
			}
			return `{"status":"ok"}`, nil
		})

	s.Add("send_ping",
		"Инициировать проактивное касание вне расписания: free_ping (лёгкий пинг, тратит дневной бюджет) или question (уточняющий вопрос, вне бюджета). Может быть подавлено тихими часами, паузой, бюджетом или skipped-задачей — тогда вернётся status=suppressed.",
		map[string]any{
			"type":     "object",
			"required": []string{"kind", "reason"},
			"properties": map[string]any{
				"kind":             map[string]any{"type": "string", "enum": []string{"free_ping", "question"}},
				"reason":           map[string]any{"type": "string", "description": "зачем пингуешь — попадёт в контекст генерации текста"},
				"task_external_id": map[string]any{"type": "string", "description": "UUID задачи из tasks, если пинг про конкретную задачу"},
				"target_date":      map[string]any{"type": "string", "description": "YYYY-MM-DD, день вхождения задачи"},
			},
		},
		func(ctx context.Context, args json.RawMessage) (string, error) {
			var in struct {
				Kind           string  `json:"kind"`
				Reason         string  `json:"reason"`
				TaskExternalID *string `json:"task_external_id"`
				TargetDate     *string `json:"target_date"`
			}
			if err := json.Unmarshal(args, &in); err != nil {
				return "", fmt.Errorf("невалидные аргументы: %w", err)
			}
			req := models.AgentInterventionRequest{
				ChatID:         chatID,
				Kind:           in.Kind,
				TaskExternalID: in.TaskExternalID,
				TargetDate:     in.TargetDate,
				Context:        map[string]any{"reason": in.Reason},
			}
			if in.TaskExternalID != nil {
				src := models.SourceTasks
				req.TaskSource = &src
			}
			res, err := core.CreateIntervention(ctx, req)
			if err != nil {
				return "", err
			}
			return MustJSON(res), nil
		})

	s.Add("save_note",
		"Сохранить заметку в долгосрочную память (upsert по key). Ключи с неймспейсом через точку, например timing.best_ping_hours.",
		map[string]any{
			"type":     "object",
			"required": []string{"key", "note"},
			"properties": map[string]any{
				"key":        map[string]any{"type": "string"},
				"note":       map[string]any{"type": "string"},
				"confidence": map[string]any{"type": "number", "description": "0..1"},
				"expires_at": map[string]any{"type": "string", "description": "RFC3339, когда забыть; не передавай, если помнить всегда"},
			},
		},
		func(ctx context.Context, args json.RawMessage) (string, error) {
			var in struct {
				Key        string   `json:"key"`
				Note       string   `json:"note"`
				Confidence *float64 `json:"confidence"`
				ExpiresAt  *string  `json:"expires_at"`
			}
			if err := json.Unmarshal(args, &in); err != nil {
				return "", fmt.Errorf("невалидные аргументы: %w", err)
			}
			if in.Key == "" || in.Note == "" {
				return "", fmt.Errorf("нужны key и note")
			}
			value := map[string]any{"note": in.Note}
			if in.Confidence != nil {
				value["confidence"] = *in.Confidence
			}
			var expiresAt *time.Time
			if in.ExpiresAt != nil && *in.ExpiresAt != "" {
				t, err := time.Parse(time.RFC3339, *in.ExpiresAt)
				if err != nil {
					return "", fmt.Errorf("expires_at: %w", err)
				}
				expiresAt = &t
			}
			raw, err := json.Marshal(value)
			if err != nil {
				return "", err
			}
			if err := core.SaveNote(ctx, in.Key, raw, expiresAt); err != nil {
				return "", err
			}
			return `{"status":"ok"}`, nil
		})

	s.Add("get_effectiveness_stats",
		"Агрегированная статистика эффективности интервенций: счётчики по kind и outcome.",
		nil,
		func(ctx context.Context, _ json.RawMessage) (string, error) {
			stats, err := core.Stats(ctx, chatID)
			if err != nil {
				return "", err
			}
			return MustJSON(stats), nil
		})

	s.Add("get_phone_activity",
		"Активность в телефоне по данным приложения Focus: экранное время и отвлечения за сегодня (минуты), разбивка по категориям (games/social/video/…), топ приложений, отвлечения за последний час и прямо сейчас, приложение на переднем плане. Пусто, если данных ещё нет.",
		nil,
		func(ctx context.Context, _ json.RawMessage) (string, error) {
			activity, err := core.PhoneActivity(ctx, chatID)
			if err != nil {
				return "", err
			}
			return MustJSON(activity), nil
		})

	s.Add("report_event",
		"Записать, что на самом деле было с событием по времени (сборы в зал, зал, дорога, обед, встреча): когда началось, когда закончилось или что его не было. Вызывай, когда пользователь сам это говорит («пошёл в зал в 6:00», «уже собираюсь», «закончил тренировку в 8:10», «в зал сегодня не ходил») или поправляет неверное время. Названное время заменяет записанное раньше. Без времени начало = сейчас. Событие называй как в разделе «Сегодня».",
		obj(map[string]any{
			"event":      prop("string", "название события, например «Зал» или «Сборы в зал»"),
			"started_at": prop("string", "во сколько началось, HH:MM"),
			"ended_at":   prop("string", "во сколько закончилось, HH:MM"),
			"cancelled":  prop("boolean", "true — события сегодня не было"),
		}, "event"),
		func(ctx context.Context, args json.RawMessage) (string, error) {
			p, err := core.Profile(ctx, chatID)
			if err != nil {
				return "", err
			}
			loc, err := time.LoadLocation(p.Timezone)
			if err != nil {
				loc = time.Local
			}
			in, err := EventReport(args, time.Now().In(loc))
			if err != nil {
				return "", err
			}
			run, err := core.MarkEventStarted(ctx, chatID, in)
			if err != nil {
				return "", err
			}
			return MustJSON(EventReportView(in.Title, run, loc)), nil
		})

	s.Add("mute_nudges",
		"Не напоминать о работе какое-то время: пользователь сказал, что отдыхает, занят или просит не торопить. Вопросы о начале событий и напоминания о встречах остаются. Без аргументов — на 2 часа. off=true — снова напоминать.",
		obj(map[string]any{
			"minutes": prop("integer", "на сколько минут"),
			"until":   prop("string", "до какого времени, HH:MM"),
			"off":     prop("boolean", "true — снова напоминать"),
		}),
		func(ctx context.Context, args json.RawMessage) (string, error) {
			p, err := core.Profile(ctx, chatID)
			if err != nil {
				return "", err
			}
			loc, err := time.LoadLocation(p.Timezone)
			if err != nil {
				loc = time.Local
			}
			until, err := MuteUntil(args, time.Now().In(loc))
			if err != nil {
				return "", err
			}
			var value any
			status := "напоминания о работе снова включены"
			if until != nil {
				value = until.Format(time.RFC3339)
				status = "напоминания о работе отключены до " + until.Format("15:04")
			}
			if _, err := core.UpdateProfile(ctx, chatID, map[string]any{"muted_until": value}); err != nil {
				return "", err
			}
			return MustJSON(map[string]any{"status": status}), nil
		})

	s.Add("get_day_report",
		"Отчёт о дне с оценкой продуктивности (тот же, что бот присылает вечером): оценка и её части, продуктивные минуты, спорт, отвлечения, покрытие данными, выполнение плана и готовый текст. По умолчанию — сегодня (предварительный).",
		map[string]any{
			"type": "object",
			"properties": map[string]any{
				"date": map[string]any{"type": "string", "description": "YYYY-MM-DD, по умолчанию сегодня"},
			},
		},
		func(ctx context.Context, args json.RawMessage) (string, error) {
			var in struct {
				Date string `json:"date"`
			}
			if len(args) > 0 {
				if err := json.Unmarshal(args, &in); err != nil {
					return "", fmt.Errorf("невалидные аргументы: %w", err)
				}
			}
			raw, err := core.DayReport(ctx, chatID, in.Date)
			if err != nil {
				return "", err
			}
			return CompactDayReport(raw), nil
		})

	s.Add("list_recent_interventions",
		"Последние сообщения, которые бот отправлял сам (утренний план, вечерний итог, напоминания о дедлайнах, пинги, похвала, подталкивания), с исходом: activated/partial/ignored/refused/rescheduled/pending. Помогает понять, о чём бот уже напоминал.",
		map[string]any{
			"type": "object",
			"properties": map[string]any{
				"limit": map[string]any{"type": "integer", "description": "сколько последних, по умолчанию 15"},
			},
		},
		func(ctx context.Context, args json.RawMessage) (string, error) {
			var in struct {
				Limit int `json:"limit"`
			}
			if len(args) > 0 {
				if err := json.Unmarshal(args, &in); err != nil {
					return "", fmt.Errorf("невалидные аргументы: %w", err)
				}
			}
			if in.Limit <= 0 || in.Limit > 50 {
				in.Limit = 15
			}
			list, err := core.Interventions(ctx, chatID, in.Limit)
			if err != nil {
				return "", err
			}
			type item struct {
				ID      string `json:"id"`
				Kind    string `json:"kind"`
				Stage   string `json:"stage,omitempty"`
				SentAt  string `json:"sent_at"`
				Outcome string `json:"outcome"`
				Body    string `json:"body"`
			}
			out := make([]item, 0, len(list))
			for _, iv := range list {
				it := item{ID: iv.ID.String(), Kind: iv.Kind, SentAt: iv.SentAt.Format(time.RFC3339), Outcome: iv.Outcome, Body: iv.Body}
				if iv.Stage != nil {
					it.Stage = *iv.Stage
				}
				out = append(out, it)
			}
			return MustJSON(out), nil
		})

	return s
}

var dayReportView = []string{
	"date", "from", "to", "score", "score_parts", "productive_minutes", "sport_minutes", "distraction_minutes",
	"neutral_minutes", "unknown_minutes", "focus_minutes", "laptop_useful_minutes", "longest_focus", "pickups",
	"phone_screen_minutes", "coverage_percent", "preliminary", "plan",
}

// CompactDayReport keeps the figures and the text of a day report and drops its timelines.
func CompactDayReport(raw json.RawMessage) string {
	var view struct {
		Report  map[string]any `json:"report"`
		Message string         `json:"message"`
	}
	if err := json.Unmarshal(raw, &view); err != nil || view.Report == nil {
		return string(raw)
	}
	out := map[string]any{}
	for _, k := range dayReportView {
		if v, ok := view.Report[k]; ok {
			out[k] = v
		}
	}
	out["message"] = view.Message
	return MustJSON(out)
}
