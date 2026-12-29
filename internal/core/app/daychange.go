package app

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"go.uber.org/zap"
	"gorm.io/gorm"

	"github.com/PaulRychkov/motivation-bot/internal/core/logic"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
	"github.com/PaulRychkov/motivation-bot/internal/core/tasksclient"
)

type changedDays map[string]map[string]any

func (a *App) changedDays(ctx context.Context) (changedDays, error) {
	tasks, err := a.Tasks.Tasks(ctx)
	if err != nil {
		return nil, fmt.Errorf("задачи для разовых изменений: %w", err)
	}
	out := changedDays{}
	for _, t := range tasks {
		source, _ := t["source"].(string)
		externalID, _ := t["external_id"].(string)
		if ruleID, date, ok := tasksclient.ChangedDay(source, externalID); ok {
			out[tasksclient.DayChangeID(ruleID, date)] = t
		}
	}
	return out, nil
}

func (c changedDays) of(evt logic.Event) (copyID, movedTo string, ok bool) {
	ref, found := evt.TaskRef()
	if !found {
		return "", "", false
	}
	changed, ok := c[tasksclient.DayChangeID(ref.ExternalID, evt.Date())]
	if !ok {
		return "", "", false
	}
	copyID, _ = changed["id"].(string)
	if start, _ := changed["start_date"].(string); !strings.HasPrefix(start, evt.Date()) {
		movedTo = start
	}
	return copyID, movedTo, true
}

func (a *App) followDayChange(ctx context.Context, evt *logic.Event) (bool, error) {
	if evt.Source != models.SourceTasks || evt.Type != logic.EventOccurrenceSkipped {
		return false, nil
	}
	changes, err := a.changedDays(ctx)
	if err != nil {
		return false, err
	}
	copyID, movedTo, ok := changes.of(*evt)
	switch {
	case !ok:
		return false, nil
	case movedTo != "":
		evt.Type = logic.EventOccurrenceMoved
		return false, nil
	}
	ref, _ := evt.TaskRef()
	return true, a.retargetDay(ctx, ref.ExternalID, copyID, evt.Date())
}

func (a *App) retargetDay(ctx context.Context, from, to, date string) error {
	return a.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		err := tx.Model(&models.Intervention{}).
			Where("task_source = ? AND task_external_id = ? AND local_date = ? AND outcome IN ?",
				models.SourceTasks, from, date, []string{models.OutcomePending, models.OutcomePartial}).
			Updates(map[string]any{"task_external_id": to, "updated_at": time.Now().UTC()}).Error
		if err != nil {
			return fmt.Errorf("перевести напоминания на задачу дня: %w", err)
		}
		err = tx.Model(&models.EventRun{}).Where("task_id = ? AND local_date = ? AND cancelled = ?", from, date, false).
			Update("task_id", to).Error
		if err != nil {
			return fmt.Errorf("перевести отметки о старте на задачу дня: %w", err)
		}
		return nil
	})
}

func (a *App) withoutDayCopies(ctx context.Context, praises []logic.PraiseTask) []logic.PraiseTask {
	if len(praises) == 0 {
		return praises
	}
	changes, err := a.changedDays(ctx)
	if err != nil {
		a.Log.Warn("похвала без проверки разовых изменений", zap.Error(err))
		return praises
	}
	copies := map[string]bool{}
	for _, t := range changes {
		if id, _ := t["id"].(string); id != "" {
			copies[id] = true
		}
	}
	out := praises[:0]
	for _, p := range praises {
		if !copies[p.Ref.ExternalID] {
			out = append(out, p)
		}
	}
	return out
}

func (a *App) changedDaysFor(ctx context.Context, events []models.InboxEvent) changedDays {
	if !slices.ContainsFunc(events, func(ev models.InboxEvent) bool { return ev.Type == logic.EventOccurrenceSkipped }) {
		return nil
	}
	changes, err := a.changedDays(ctx)
	if err != nil {
		a.Log.Warn("журнал без разовых изменений", zap.Error(err))
	}
	return changes
}

func (c changedDays) title(eventType string, payload map[string]any) string {
	if eventType == logic.EventOccurrenceSkipped {
		evt := logic.Event{Source: models.SourceTasks, Type: eventType, Payload: payload}
		switch _, movedTo, ok := c.of(evt); {
		case !ok:
		case movedTo == "":
			return "Изменена только на этот день"
		default:
			return "Перенесена на " + movedTo[:min(len(movedTo), len("2006-01-02"))]
		}
	}
	return taskEventTitles[eventType]
}
