package app

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"go.uber.org/zap"
	"gorm.io/gorm"

	"github.com/PaulRychkov/motivation-bot/internal/core/logic"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
	"github.com/PaulRychkov/motivation-bot/internal/core/tasksclient"
	"github.com/PaulRychkov/motivation-bot/internal/texts"
)

const bodyMoment = time.Minute

type bodyMeasure struct{ name, title, unit string }

var bodyMeasures = []bodyMeasure{
	{"weight", "вес", "кг"}, {"height", "рост", "см"}, {"fat", "жир", "%"}, {"lean", "сухая масса", "кг"}, {"water", "вода", "кг"},
	{"bone", "кости", "кг"}, {"bmr", "основной обмен", "ккал"}, {"resting_hr", "пульс покоя", "уд/мин"},
}

type bodyWeighing struct {
	id      uuid.UUID
	at      time.Time
	source  string
	figures map[string]float64
}

func (w bodyWeighing) words() string {
	var parts []string
	for _, m := range bodyMeasures {
		if v, ok := w.figures[m.name]; ok {
			parts = append(parts, fmt.Sprintf("%s %s %s", m.title, strconv.FormatFloat(v, 'f', -1, 64), m.unit))
		}
	}
	return strings.Join(parts, ", ")
}

func (w bodyWeighing) data() map[string]any {
	out := map[string]any{"source": w.source}
	for name, value := range w.figures {
		out[name] = value
	}
	return out
}

func weighings(chatID int64, events []models.DeviceEvent, fresh map[uuid.UUID]bool) []bodyWeighing {
	byID := map[uuid.UUID]*bodyWeighing{}
	for _, ev := range events {
		known := slices.ContainsFunc(bodyMeasures, func(m bodyMeasure) bool { return m.name == ev.Title })
		var detail struct {
			Value float64 `json:"value"`
		}
		if !known || json.Unmarshal(ev.Detail, &detail) != nil || detail.Value <= 0 {
			continue
		}
		at := ev.OccurredAt.UTC()
		id := uuid.NewSHA1(uuid.NameSpaceOID, fmt.Appendf(nil, "body:%d:%s:%d", chatID, ev.Package, at.Truncate(bodyMoment).Unix()))
		w := byID[id]
		if w == nil {
			w = &bodyWeighing{id: id, at: at, source: cmp.Or(ev.Label, ev.Package), figures: map[string]float64{}}
			byID[id] = w
		}
		precision := 10.0
		if ev.Title == "resting_hr" || ev.Title == "bmr" {
			precision = 1
		}
		w.figures[ev.Title] = math.Round(detail.Value*precision) / precision
		if fresh[ev.ID] {
			fresh[id] = true
		}
	}
	var out []bodyWeighing
	for id, w := range byID {
		if fresh[id] {
			out = append(out, *w)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].at.Before(out[j].at) })
	return out
}

func bodySyncedKey(chatID int64) string { return fmt.Sprintf("body_synced:%d", chatID) }

func (a *App) syncBody(ctx context.Context, p models.ChatProfile, loc *time.Location) {
	if a.bodyCurrent.Swap(true) {
		return
	}
	if err := a.copyBody(ctx, p, loc); err != nil {
		a.bodyCurrent.Store(false)
		a.Log.Warn("показатели тела с телефона", zap.Error(err))
	}
}

func (a *App) copyBody(ctx context.Context, p models.ChatProfile, loc *time.Location) error {
	key := bodySyncedKey(p.ChatID)
	var note models.AgentNote
	var since time.Time
	if err := a.DB.WithContext(ctx).Where("key = ?", key).Limit(1).Find(&note).Error; err != nil {
		return err
	}
	if len(note.Value) > 0 {
		if err := json.Unmarshal(note.Value, &since); err != nil {
			return fmt.Errorf("%s: %w", key, err)
		}
	}
	bodyEvents := func() *gorm.DB {
		return a.DB.WithContext(ctx).Where("chat_id = ? AND kind = ?", p.ChatID, logic.PhoneBody).Order("occurred_at")
	}
	var arrived []models.DeviceEvent
	if err := bodyEvents().Where("created_at > ?", since.UTC()).Find(&arrived).Error; err != nil || len(arrived) == 0 {
		return err
	}
	fresh, last := map[uuid.UUID]bool{}, since
	for _, ev := range arrived {
		fresh[ev.ID] = true
		if ev.CreatedAt.After(last) {
			last = ev.CreatedAt
		}
	}
	var around []models.DeviceEvent
	if err := bodyEvents().Where("occurred_at >= ? AND occurred_at < ?",
		arrived[0].OccurredAt.Add(-bodyMoment).UTC(), arrived[len(arrived)-1].OccurredAt.Add(bodyMoment).UTC()).Find(&around).Error; err != nil {
		return err
	}
	var lines []string
	rejected := 0
	for _, w := range weighings(p.ChatID, around, fresh) {
		_, err := a.Tasks.SaveRecord(ctx, tasksclient.RecordBody, w.id.String(), tasksclient.RecordInput{Date: logic.LocalDate(w.at, loc), At: &w.at, Data: w.data()})
		line := fmt.Sprintf("%s, %s: %s", w.at.In(loc).Format("02.01.2006 15:04"), w.source, w.words())
		switch {
		case errors.Is(err, tasksclient.ErrRejected):
			line += " — не принято: " + err.Error()
			rejected++
		case err != nil:
			return err
		}
		lines = append(lines, line)
	}
	value, err := json.Marshal(last.UTC())
	if err != nil {
		return err
	}
	if err := a.UpsertNote(ctx, key, value, nil); err != nil {
		return err
	}
	if len(lines) > 0 {
		status := models.RunDone
		if rejected > 0 {
			status = models.RunFailed
		}
		a.record(ctx, p.ChatID, models.ThreadBody, kindBodyFigures, "Показатели тела с телефона: "+texts.Count(len(lines), "запись", "записи", "записей"), status, strings.Join(lines, "\n"))
	}
	return nil
}
