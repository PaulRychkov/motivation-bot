package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/PaulRychkov/motivation-bot/internal/agent/coreclient"
	"github.com/PaulRychkov/motivation-bot/internal/core/logic"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

func NewCoreTools(core *coreclient.Client, chatID int64, now Clock, heard ...string) *Static {
	s := NewStatic()

	s.Add("get_profile",
		"Настройки бота и все сообщения, которые он пишет сам: когда уходит каждый вид, выключен ли и чем его выключить или отложить. Бери отсюда на «когда ты пишешь», «не пиши…», «как отключить».",
		nil,
		func(ctx context.Context, _ json.RawMessage) (string, error) {
			p, err := core.Profile(ctx, chatID)
			if err != nil {
				return "", err
			}
			messages, err := core.BotMessages(ctx, chatID)
			if err != nil {
				return "", err
			}
			view := settingsView(p, messages)
			view["own_messages"] = ownMessagesView(messages, profileLocation(p))
			return MustJSON(view), nil
		})

	s.Add("update_profile",
		"Изменить настройки бота. Передавай только то, что меняется: тихие часы «с 23 до 7» — quiet_start и quiet_end, часовой пояс не трогай. Время — HH:MM, «нет» убирает тихие часы, отчёт по своему времени или паузу. turn_off — навсегда: только когда такие сообщения ему больше не нужны совсем, и все такие виды одним списком. Просьба не писать сегодня или до какого-то часа — это mute_nudges, а не turn_off. Пауза на несколько дней: pause_until=YYYY-MM-DD (или «завтра») — по этот день включительно. Время утреннего плана, вечернего итога и отчёта меняется насовсем; нужно только на один день — добавь only_on.",
		obj(map[string]any{
			"timezone":               prop("string", "IANA-таймзона Area/City; только когда Павел сказал, что сменил часовой пояс"),
			"morning_plan":           prop("string", "время утреннего плана HH:MM"),
			"evening_review":         prop("string", "время вечернего итога HH:MM"),
			"day_report":             prop("string", "время отчёта о дне HH:MM"),
			"quiet_start":            prop("string", "начало тихих часов HH:MM"),
			"quiet_end":              prop("string", "конец тихих часов HH:MM"),
			"free_ping_daily_budget": prop("integer", "сколько свободных пингов в день"),
			"phone_limit_minutes":    prop("integer", "дневной лимит отвлечений в телефоне (игры, соцсети, видео), минут; 0 — без лимита. Когда он исчерпан, бот один раз напишет"),
			"default_tone":           enumProp([]string{"gentle", "neutral", "energetic", "strict", "humorous"}, "тон сообщений"),
			"persona":                prop("string", "как боту себя вести; «нет» — убрать"),
			"pause_until":            prop("string", "YYYY-MM-DD или «нет» — снять паузу"),
			"turn_off":               listOf(enumProp(messageKinds, ""), "какие виды больше не присылать никогда, списком сразу все нужные: "+messageKindsAbout),
			"turn_on":                listOf(enumProp(messageKinds, ""), "какие сообщения снова присылать"),
			"only_on":                prop("string", "YYYY-MM-DD или «завтра»: morning_plan, evening_review, day_report только на этот день, «нет» в них — вернуть обычное время; без only_on — насовсем"),
		}),
		func(ctx context.Context, args json.RawMessage) (string, error) {
			current, err := core.Profile(ctx, chatID)
			if err != nil {
				return "", err
			}
			if once, ok, err := OnceRequest(args, now().In(profileLocation(current))); err != nil || ok {
				if err != nil {
					return "", err
				}
				saved, err := core.SetOnce(ctx, chatID, once)
				if err != nil {
					return "", err
				}
				return MustJSON(onceView(saved, current)), nil
			}
			patch, err := ProfilePatch(args, current, now())
			if err != nil {
				return "", err
			}
			p, err := core.UpdateProfile(ctx, chatID, patch)
			if err != nil {
				return "", err
			}
			view, quieted := ProfileView(p), []string(nil)
			if messages, err := core.BotMessages(ctx, chatID); err == nil {
				view, quieted = settingsView(p, messages), messages.Quieted
			}
			out := map[string]any{"status": "сохранено", "profile": view}
			if _, set := patch["quiet_start_min"]; set && len(quieted) > 0 {
				out["quieted"] = quietedWords + strings.Join(quieted, "; ")
			}
			noteSettingChanges(out, ProfileView(current), ProfileView(p), "pause_until")
			return MustJSON(out), nil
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
		"Записать ответ Павла на напоминание: rescheduled — «не сейчас», «позже», «через час»; refused — отказался совсем («не пойду», «сегодня без этого»); activated — начал; partial — сделал часть. Другие напоминания при этом остаются.",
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

	s.Add("save_note",
		"Сохранить заметку в долгосрочную память (upsert по key). Ключи с неймспейсом через точку, например timing.best_ping_hours. Заметка не меняет расписание, настройки и записи: для них есть свои инструменты.",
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
		"Телефон по данным приложения Focus: экранное время и отвлечения за сегодня, топ приложений, что открыто сейчас. В link — связь с телефоном: посчитанные эпизоды молчания с since (начало, конец, длительность, сумма, незакрытый отдельно), время последней связи и проверки приложения на тот момент. «Сколько раз отваливался» и «почему молчит» отвечай только по link: чего там нет, то неизвестно.",
		obj(map[string]any{"since": prop("string", "с какого дня считать молчания, YYYY-MM-DD; по умолчанию 7 дней")}),
		func(ctx context.Context, args json.RawMessage) (string, error) {
			var in struct {
				Since string `json:"since"`
			}
			if err := decodeArgs(args, &in); err != nil {
				return "", err
			}
			if strings.TrimSpace(in.Since) != "" {
				day, err := ParseDay(in.Since, now())
				if err != nil {
					return "", err
				}
				in.Since = day
			}
			activity, err := core.PhoneActivity(ctx, chatID)
			if err != nil {
				return "", err
			}
			link, err := core.PhoneLink(ctx, chatID, in.Since)
			if err != nil {
				return "", err
			}
			return MustJSON(struct {
				models.PhoneActivity
				Link models.PhoneLink `json:"link"`
			}{activity, link}), nil
		})

	s.Add("report_event",
		"Записать, что уже было на самом деле с событием по времени (сборы в зал, зал, дорога, обед, встреча): когда началось, когда закончилось или что его не было. Вызывай, когда пользователь сам это говорит («пошёл в зал в 6:00», «уже собираюсь», «закончил тренировку в 8:10», «в зал сегодня не ходил») или поправляет неверное время. started_at и ended_at — только время из его слов; не называл — не передавай, время возьмётся по плану и так и будет названо. Названное время заменяет записанное раньше. Событие называй как в разделе «Сегодня». Не для планов: «сделай обед на полчаса», «перенеси зал» меняют расписание через навык tasks.",
		obj(map[string]any{
			"event":      prop("string", "название события, например «Зал» или «Сборы в зал»"),
			"started_at": prop("string", "во сколько началось, HH:MM"),
			"ended_at":   prop("string", "во сколько закончилось, HH:MM"),
			"cancelled":  prop("boolean", "true — события сегодня не было"),
			"just_now":   prop("boolean", "true — началось только что: «пошёл», «уже собираюсь»; вместе с finished — закончилось только что"),
			"finished":   prop("boolean", "true — уже закончилось, а во сколько, он не сказал: «вернулся из зала», «дошёл до дома», «пообедал». Из разговора видно, что закончилось недавно и позже плана, — добавь just_now"),
			"still":      prop("boolean", "true — идёт уже какое-то время, а когда началось, он не сказал: «ещё в зале», «до сих пор обедаю»"),
		}, "event"),
		func(ctx context.Context, args json.RawMessage) (string, error) {
			p, err := core.Profile(ctx, chatID)
			if err != nil {
				return "", err
			}
			loc := profileLocation(p)
			in, err := EventReport(args, now().In(loc))
			if err != nil {
				return "", err
			}
			var dropped []string
			if len(heard) > 0 {
				dropped = keepOnlyNamed(&in, strings.Join(heard, "\n"))
			}
			run, err := core.MarkEventStarted(ctx, chatID, in)
			if err != nil {
				return "", err
			}
			out := EventReportView(in.Title, run, loc)
			if startUnsaid(in, run, now()) {
				out["started"] = "раньше " + run.StartedAt.In(loc).Format("15:04") + ", во сколько — он не говорил; ещё идёт"
			}
			if len(dropped) > 0 {
				out["not_taken"] = "времени " + strings.Join(dropped, " и ") + " он не называл, поэтому оно не записано как его"
			}
			return MustJSON(out), nil
		})

	s.Add("mute_nudges",
		"Тишина на время: он отдыхает, занят или просит не писать сегодня или до какого-то часа. До этого времени сам не пишешь ничего — ни напоминаний о делах, ни вопросов о начале, ни про телефон и простой, — кроме того, о чём он сам просил напомнить. На весь сегодняшний день — until=23:59. С event — отложить только напоминания и вопрос о начале про одно дело со временем, в пределах сегодня. Без аргументов — на 2 часа. off=true — снова писать.",
		obj(map[string]any{
			"minutes": prop("integer", "на сколько минут"),
			"until":   prop("string", "до какого времени, HH:MM"),
			"off":     prop("boolean", "true — снова писать"),
			"event":   prop("string", "дело из «Сегодня», если отложить только про него"),
		}),
		func(ctx context.Context, args json.RawMessage) (string, error) {
			p, err := core.Profile(ctx, chatID)
			if err != nil {
				return "", err
			}
			loc := profileLocation(p)
			until, err := MuteUntil(args, now().In(loc))
			if err != nil {
				return "", err
			}
			var about struct {
				Event string `json:"event"`
			}
			if len(args) > 0 {
				if err := decodeArgs(args, &about); err != nil {
					return "", err
				}
			}
			if event := strings.TrimSpace(about.Event); event != "" && until != nil {
				snooze, err := core.Snooze(ctx, chatID, models.SnoozeRequest{Event: event, Until: *until})
				if err != nil {
					return "", err
				}
				return MustJSON(map[string]any{"status": "про «" + snooze.Title + "» напомню не раньше " + snooze.Until.In(loc).Format("15:04") + "; остальные сообщения идут как обычно"}), nil
			}
			var value any
			status := "снова пишу сам"
			if until != nil {
				value = until.Format(time.RFC3339)
				status = "до " + until.Format("15:04") + " сам ничего не пишу — ни напоминаний, ни вопросов о начале, ни про телефон и простой; придёт только то, о чём он сам просил напомнить. Настройки не менялись"
			}
			if _, err := core.UpdateProfile(ctx, chatID, map[string]any{"muted_until": value}); err != nil {
				return "", err
			}
			return MustJSON(map[string]any{"status": status}), nil
		})

	s.Add("get_day_report",
		"Отчёт о дне с оценкой продуктивности (тот же, что бот присылает вечером): оценка и её части, продуктивные минуты, спорт, отвлечения, покрытие данными, выполнение плана и готовый текст. По умолчанию — сегодня (предварительный). Если отчёт за этот день уже отправлен, score и message — из отправленного; когда по нынешним данным выходит другая оценка, придут обе (score и score_now) и что изменилось — назови обе и объясни разницу.",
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
	"date", "wake", "from", "to", "score", "score_parts", "score_basis", "score_gaps", "target_minutes", "productive_minutes", "sport_minutes",
	"distraction_minutes", "unplanned_minutes", "neutral_minutes", "away_minutes", "unknown_minutes", "longest_focus", "work_from", "work_to",
	"pickups", "phone_screen_minutes", "coverage_percent", "plan", "efforts", "food", "review", "blind",
}

func CompactDayReport(raw json.RawMessage) string {
	var view struct {
		Report  map[string]any       `json:"report"`
		Message string               `json:"message"`
		Sent    *logic.SentDayReport `json:"sent"`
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
	if view.Sent != nil {
		tellSent(out, *view.Sent)
	}
	return MustJSON(out)
}

func tellSent(out map[string]any, sent logic.SentDayReport) {
	out["sent_at"], out["message"] = sent.At, sent.Text
	if sent.ScoreNow == "" {
		out["sent"] = "отчёт за этот день уже отправлен, оценка в нём та же"
		return
	}
	out["score_parts_now"] = out["score_parts"]
	delete(out, "score_parts")
	out["score"], out["score_now"] = sent.Score, sent.ScoreNow
	out["sent"] = "отчёт за этот день уже отправлен с оценкой score, а по нынешним данным выходит score_now: данные дополнились или изменились после отправки"
	out["only_in_sent"], out["only_now"] = sent.Gone, sent.Added
}

const quietedWords = "из-за тихих часов вовремя не придут, скажи ему об этом: "

const lastingSetting = "постоянная настройка: действует каждый день, пока её не поменяют"

func noteSettingChanges(out, before, after map[string]any, temporary ...string) {
	keys := slices.Sorted(maps.Keys(before))
	for k := range after {
		if _, ok := before[k]; !ok {
			keys = append(keys, k)
		}
	}
	changed, lasting := []string{}, false
	for _, k := range keys {
		was, now := settingText(before[k]), settingText(after[k])
		if was == now {
			continue
		}
		changed = append(changed, k+": "+was+" → "+now)
		lasting = lasting || !slices.Contains(temporary, k)
	}
	out["changed"] = changed
	if lasting {
		out["lasting"] = lastingSetting
	}
}

func settingText(v any) string {
	if v == nil {
		return "нет"
	}
	return fmt.Sprint(v)
}
