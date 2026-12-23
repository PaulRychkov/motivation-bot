package run

import (
	"context"
	"time"

	"go.uber.org/zap"

	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

const auditPatience = 30 * time.Second

type audit struct {
	done chan struct{}
	gaps []string
}

func (t *turn) audit(ctx context.Context, lines []models.MealLine) *audit {
	a := &audit{done: make(chan struct{})}
	go func() {
		defer close(a.done)
		faults, err := t.checkMeal(ctx, lines)
		switch {
		case err == nil:
			t.service.Log.Info("запись о еде сверена со словами", zap.Stringer("run", t.attempt.run.ID()), zap.Int("gaps", len(faults.Wrong)), zap.Int("unseen", len(faults.Unseen)))
		case ctx.Err() == nil:
			t.service.Log.Warn("запись о еде не сверена со словами", zap.Error(err))
		}
		t.desk.Suspect(faults.Foreign)
		a.gaps = faults.Wrong
	}()
	return a
}

func (a *audit) found(ctx context.Context) []string {
	if a == nil {
		return nil
	}
	patience := time.NewTimer(auditPatience)
	defer patience.Stop()
	select {
	case <-a.done:
		return a.gaps
	case <-patience.C:
	case <-ctx.Done():
	}
	return nil
}

func (t *turn) unsettled(ctx context.Context) []string {
	if t.fed {
		return nil
	}
	return t.recordAudit.found(ctx)
}
