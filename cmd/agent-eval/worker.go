package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"

	"github.com/PaulRychkov/motivation-bot/internal/contracts"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
	"github.com/PaulRychkov/motivation-bot/internal/kafkax"
)

const (
	warningsKept = 60
	dialogShown  = 300
	rejectedMark = "Не пропущено"
)

const (
	eventMessage = "сообщение"
	eventEdit    = "правка"
	eventDelete  = "удаление"
	eventCard    = "карточка"
)

func playCase(args []string) error {
	if len(args) != 1 {
		return errors.New("нужен каталог случая")
	}
	var job Job
	if err := readJSON(filepath.Join(args[0], "job.json"), &job); err != nil {
		return err
	}
	res := Result{ID: job.Case.ID, Status: statusFailed}
	if err := play(job, args[0], &res); err != nil {
		res.Error = err.Error()
	} else {
		res.Status = statusOK
	}
	return writeJSON(filepath.Join(args[0], "result.json"), res)
}

type warnings struct {
	mu    sync.Mutex
	lines []string
}

func (w *warnings) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if len(w.lines) < warningsKept {
		w.lines = append(w.lines, strings.TrimSpace(string(p)))
	}
	return len(p), nil
}

func (w *warnings) Sync() error { return nil }

func (w *warnings) all() []string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return slices.Clone(w.lines)
}

type watcher struct {
	mu     sync.Mutex
	born   time.Time
	sent   time.Time
	seen   map[uuid.UUID]models.DialogMessage
	events []Event
	ids    []uuid.UUID
	answer float64
}

func (w *watcher) turn() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.sent, w.events, w.ids, w.answer = time.Now(), nil, nil, 0
}

func (w *watcher) read() ([]Event, []uuid.UUID, float64) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return slices.Clone(w.events), slices.Clone(w.ids), w.answer
}

func (w *watcher) note(id uuid.UUID, e Event) {
	e.Seconds = time.Since(w.sent).Seconds()
	w.events = append(w.events, e)
	if id != uuid.Nil && !slices.Contains(w.ids, id) {
		w.ids = append(w.ids, id)
	}
	if w.answer == 0 && e.Role == models.RoleAssistant && e.Type == eventMessage {
		w.answer = e.Seconds
	}
}

func (w *watcher) take(topic string, value []byte) {
	if topic != kafkax.TopicChatEvents {
		return
	}
	var ev models.ChatEvent
	if json.Unmarshal(value, &ev) != nil {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	switch {
	case ev.Type == models.ChatEventForm && ev.Form != nil:
		w.note(uuid.Nil, Event{Type: eventCard, Ref: ev.Form.ID.String()[:8], Text: strings.TrimSpace(ev.Form.Kind + " " + ev.Form.Status + "\n" + ev.Form.Text)})
	case ev.Type == models.ChatEventMessage && ev.Message != nil:
		m := *ev.Message
		old, known := w.seen[m.ID]
		w.seen[m.ID] = m
		event := Event{Ref: m.Ref(), Role: m.Role, Text: m.Text()}
		switch {
		case m.DeletedAt != nil:
			if known && old.DeletedAt != nil {
				return
			}
			event.Type = eventDelete
		case !known && !m.CreatedAt.Before(w.born):
			event.Type = eventMessage
		case !known:
			event.Type = eventEdit
			if m.OriginalContent != nil {
				event.Before = *m.OriginalContent
			}
		case old.Text() != m.Text():
			event.Type, event.Before = eventEdit, old.Text()
		default:
			return
		}
		w.note(m.ID, event)
	}
}

func play(job Job, dir string, res *Result) error {
	if drift := time.Since(job.Now); drift < -time.Minute || drift > 10*time.Minute {
		return fmt.Errorf("часы не подменены: %s вместо %s, бинарники собраны без overlay", time.Now().In(zone()).Format(momentLayout), job.Now.In(zone()).Format(momentLayout))
	}
	collected := &warnings{}
	defer func() { res.Warnings = collected.all() }()
	encoder := zap.NewProductionEncoderConfig()
	encoder.EncodeTime = zapcore.ISO8601TimeEncoder
	log := zap.New(zapcore.NewCore(zapcore.NewJSONEncoder(encoder), collected, zapcore.WarnLevel))

	bot, err := newStand(job, dir, log)
	if err != nil {
		return fmt.Errorf("бот не собрался: %w", err)
	}
	defer bot.close()

	paths := map[string]string{"bot": job.CoreDB, "tasks": job.TasksDB, "pomodoro": job.PomodoroDB}
	time.Sleep(1500 * time.Millisecond)
	before, err := readState(paths)
	if err != nil {
		return err
	}
	seen := &watcher{born: time.Now().Add(-time.Second), seen: map[uuid.UUID]models.DialogMessage{}}
	bot.bus.listen(seen.take)
	s := &session{job: job, stand: bot, seen: seen}

	var failure error
	for _, turn := range job.Case.Turns {
		played, err := s.turn(turn)
		res.Turns = append(res.Turns, played)
		if err != nil {
			failure = err
			break
		}
	}

	after, err := readState(paths)
	if err != nil {
		return errors.Join(failure, err)
	}
	res.Changed = diffState(before, after)
	history, err := bot.client.SearchDialog(context.Background(), job.ChatID, models.DialogQuery{From: seen.born, Limit: dialogShown})
	if err != nil {
		return errors.Join(failure, err)
	}
	for _, m := range history {
		res.Dialog = append(res.Dialog, shown(m, seen.born))
	}
	return failure
}

type session struct {
	job   Job
	stand *stand
	seen  *watcher
}

func (s *session) turn(in CaseTurn) (out TurnResult, err error) {
	ctx, cancel := context.WithTimeout(context.Background(), s.job.TurnTimeout)
	defer cancel()
	out = TurnResult{Say: in.Say, Photos: in.Photos, SentAt: time.Now().In(zone()).Format(momentLayout + ":05")}
	defer func() {
		if err != nil {
			out.Error = err.Error()
		}
	}()
	var attachments []string
	for _, name := range in.Photos {
		id, err := s.upload(ctx, name)
		if err != nil {
			return out, fmt.Errorf("фото %s: %w", name, err)
		}
		attachments = append(attachments, id)
	}
	usageBefore, err := s.usage(ctx)
	if err != nil {
		return out, err
	}
	s.seen.turn()
	sent := time.Now()
	if len(in.Arrive) > 0 {
		out.Say = arrivedTitle
		if err := s.arrive(ctx, in.Arrive); err != nil {
			return out, err
		}
	}
	update := contracts.TgUpdate{
		UpdateID: sent.UnixNano(), ChatID: s.job.ChatID, Text: in.Say, Attachments: attachments,
		Channel: contracts.ChannelApp, Date: sent.UTC(),
	}
	var handleErr error
	if in.Say != "" || len(attachments) > 0 {
		handleErr = s.deliver(ctx, kafkax.TopicTgUpdates, update)
	}
	out.Attempts = 1
	for handleErr == nil && out.Attempts <= s.job.Retries {
		id, again, err := s.unfinished()
		if err != nil {
			return out, err
		}
		if !again {
			break
		}
		handleErr = s.deliver(ctx, kafkax.TopicAgentRequests, contracts.AgentRequest{
			CorrelationID: uuid.NewString(), Kind: models.KindOrder,
			Context: map[string]any{"chat_id": s.job.ChatID, "order_id": id},
		})
		out.Attempts++
	}
	out.Seconds = time.Since(sent).Seconds()

	settled, done := context.WithTimeout(context.Background(), 30*time.Second)
	defer done()
	events, ids, answer := s.seen.read()
	out.Timeline, out.AnswerSeconds = events, answer
	messages, readErr := s.messages(settled, ids)
	out.Messages = messages
	steps, stepsErr := s.steps(sent)
	record(&out, steps)
	orders, ordersErr := s.orders(sent)
	out.Orders = orders
	usageAfter, usageErr := s.usage(settled)
	spent := usageAfter.minus(usageBefore)
	spent.ToolCalls = out.Usage.ToolCalls
	out.Usage = spent
	return out, errors.Join(handleErr, readErr, stepsErr, ordersErr, usageErr)
}

func (s *session) deliver(ctx context.Context, topic string, payload any) error {
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	if err := s.stand.bus.Send(topic, fmt.Sprint(s.job.ChatID), raw); err != nil {
		return err
	}
	return s.stand.settle(ctx)
}

const arrivedTitle = "(с телефона дошли новые данные)"

func (s *session) arrive(ctx context.Context, events []json.RawMessage) error {
	now := time.Now().UTC()
	raw, err := json.Marshal(map[string]any{
		"specversion": "1.0", "id": uuid.NewString(), "source": "phone", "type": "phone.activity.events", "time": now, "datacontenttype": "application/json",
		"data": map[string]any{"device_id": "PKX110", "chat_id": s.job.ChatID, "timezone": zoneName, "from": now.Add(-time.Hour), "to": now, "events": events},
	})
	if err != nil {
		return err
	}
	if _, err := s.stand.app.IngestPhoneUsage(ctx, raw); err != nil {
		return err
	}
	return s.stand.db.Exec("UPDATE dialog_orders SET status = ?, next_at = ?, attempts = 0 WHERE awaits <> '' AND "+ofThisChat, models.OrderOpen, now, s.job.ChatID).Error
}

const ofThisChat = "chat_profile_id IN (SELECT id FROM chat_profiles WHERE chat_id = ?)"

func (s *session) unfinished() (string, bool, error) {
	var found []struct {
		ID     string
		Status string
		Due    bool
	}
	err := s.stand.db.Raw("SELECT id, status, next_at IS NOT NULL AS due FROM dialog_orders WHERE "+ofThisChat+" ORDER BY julianday(created_at) DESC LIMIT 1", s.job.ChatID).Scan(&found).Error
	if err != nil || len(found) == 0 {
		return "", false, err
	}
	return found[0].ID, found[0].Status == models.OrderOpen && found[0].Due, nil
}

func (s *session) orders(since time.Time) ([]Order, error) {
	var rows []struct {
		ID, Status, Task, Said, Needs, Effects, Rejected, LastReason string
		Attempts                                                     int
	}
	err := s.stand.db.Raw("SELECT id, status, COALESCE(task, '') AS task, COALESCE(said, '') AS said, COALESCE(needs, '') AS needs, COALESCE(effects, '') AS effects, "+
		"COALESCE(rejected, '') AS rejected, COALESCE(last_reason, '') AS last_reason, COALESCE(attempts, 0) AS attempts FROM dialog_orders WHERE "+ofThisChat+
		" AND julianday(updated_at) >= julianday(?) ORDER BY julianday(created_at)", s.job.ChatID, since.UTC().Format(time.RFC3339Nano)).Scan(&rows).Error
	var out []Order
	for _, r := range rows {
		out = append(out, Order{
			ID: r.ID, Status: r.Status, Task: r.Task, Said: stored(r.Said), Needs: stored(r.Needs), Calls: stored(r.Effects),
			Rejected: stored(r.Rejected), Attempts: r.Attempts, Reason: r.LastReason,
		})
	}
	return out, err
}

func stored(text string) json.RawMessage {
	if trimmed := strings.TrimSpace(text); trimmed == "" || trimmed == "null" || trimmed == "[]" || trimmed == "{}" {
		return nil
	}
	return asJSON(text)
}

func (s *session) steps(since time.Time) ([]models.AgentStep, error) {
	var steps []models.AgentStep
	err := s.stand.db.Where("julianday(started_at) >= julianday(?)", since.UTC().Format(time.RFC3339Nano)).
		Where("run_id IN (SELECT id FROM agent_runs WHERE thread = ?)", models.ThreadDialog).
		Order("julianday(started_at), run_id, seq").Find(&steps).Error
	return steps, err
}

func (s *session) messages(ctx context.Context, ids []uuid.UUID) ([]Shown, error) {
	history, err := s.stand.client.SearchDialog(ctx, s.job.ChatID, models.DialogQuery{Limit: dialogShown})
	if err != nil {
		return nil, err
	}
	out := []Shown{}
	for _, m := range history {
		if m.Role == models.RoleAssistant && slices.Contains(ids, m.ID) {
			out = append(out, shown(m, s.seen.born))
		}
	}
	return out, nil
}

func shown(m models.DialogMessage, born time.Time) Shown {
	out := Shown{
		Ref: m.Ref(), Role: m.Role, At: m.CreatedAt.In(zone()).Format(momentLayout), Text: m.Text(),
		Attachments: len(m.AttachmentIDs()), Edited: m.EditedAt != nil, Deleted: m.DeletedAt != nil, Older: m.CreatedAt.Before(born),
	}
	if m.OriginalContent != nil {
		out.Original = *m.OriginalContent
	}
	var buttons []models.MessageButton
	if json.Unmarshal(m.Buttons, &buttons) == nil {
		for _, b := range buttons {
			out.Buttons = append(out.Buttons, b.Text)
		}
	}
	if m.Form != nil {
		view, _ := json.Marshal(m.Form.View)
		out.Card = &Card{ID: m.Form.ID.String()[:8], Kind: m.Form.Kind, Status: m.Form.Status, Text: m.Form.Text, Answer: m.Form.Answer, View: view}
	}
	return out
}

func asJSON(text string) json.RawMessage {
	if trimmed := strings.TrimSpace(text); trimmed != "" && json.Valid([]byte(trimmed)) {
		return json.RawMessage(trimmed)
	}
	raw, _ := json.Marshal(text)
	return raw
}

func record(out *TurnResult, steps []models.AgentStep) {
	for position, step := range steps {
		switch step.Kind {
		case models.StepModel:
			out.Usage.ModelCalls++
		case models.StepTool, models.StepSkill:
			out.Usage.ToolCalls++
			call := Call{Step: position, Name: step.Name, Args: asJSON(step.Input), Result: step.Output, Error: step.RawError, Seconds: float64(step.DurationMs) / 1000}
			if step.Kind == models.StepSkill {
				call.Name, call.Result = "навык "+step.Name, ""
			}
			out.Calls = append(out.Calls, call)
		case models.StepCheck:
			out.Checks = append(out.Checks, Check{Step: position, Title: step.Title, Input: step.Input, Verdict: step.Output, Held: strings.HasPrefix(step.Output, rejectedMark)})
		}
	}
}

func (s *session) usage(ctx context.Context) (Usage, error) {
	var out Usage
	if s.job.GatewayURL == "" {
		return out, nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.job.GatewayURL+"/usage", nil)
	if err != nil {
		return out, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return out, err
	}
	defer resp.Body.Close()
	return out, json.NewDecoder(resp.Body).Decode(&out)
}

func photoFile(dir, name string) (string, error) {
	for _, suffix := range []string{"", ".jpg", ".jpeg", ".png"} {
		path := filepath.Join(dir, filepath.Base(name)+suffix)
		if info, err := os.Stat(path); err == nil && !info.IsDir() {
			return path, nil
		}
	}
	return "", fmt.Errorf("нет такого файла в %s", dir)
}

func (s *session) upload(ctx context.Context, name string) (string, error) {
	path, err := photoFile(s.job.Photos, name)
	if err != nil {
		return "", err
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	url := fmt.Sprintf("%s/internal/v1/attachments/%d", s.stand.core.URL, s.job.ChatID)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(raw))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", http.DetectContentType(raw))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", err
	}
	var saved struct {
		ID string `json:"id"`
	}
	if resp.StatusCode >= http.StatusMultipleChoices || json.Unmarshal(body, &saved) != nil || saved.ID == "" {
		return "", fmt.Errorf("core не принял фото: %d %s", resp.StatusCode, body)
	}
	return saved.ID, nil
}
