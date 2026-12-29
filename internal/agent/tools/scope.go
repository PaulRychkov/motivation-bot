package tools

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"go.uber.org/zap"

	"github.com/PaulRychkov/motivation-bot/internal/agent/appraise"
	"github.com/PaulRychkov/motivation-bot/internal/agent/brand"
	"github.com/PaulRychkov/motivation-bot/internal/agent/coreclient"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
	"github.com/PaulRychkov/motivation-bot/internal/core/tasksclient"
)

const (
	mealToldAhead = time.Hour
	answeredLate  = 10 * time.Minute
	isoDay        = "2006-01-02"
	monthsTold    = 6
	refLeast      = 4
)

type Brands interface {
	FindAll(ctx context.Context, queries []brand.Query) []brand.Found
}

type Scope struct {
	Core    *coreclient.Client
	Tasks   string
	ChatID  int64
	Channel string
	RunID   *uuid.UUID
	Order   uuid.UUID
	Now     Clock
	Told    time.Time
	Today   string
	Place   string
	Log     *zap.Logger

	Said       string
	Asked      string
	JustBefore string
	Lately     string
	Earlier    string
	Attached   []string
	Recognized func() string

	Undo         *MealUndo
	Brands       Brands
	BrandTimeout time.Duration
	Page         PageReader
	Appraise     func(ctx context.Context, sheet appraise.Sheet) ([]appraise.Portion, error)
	MayAsk       func(ctx context.Context, question string) error
}

func (s Scope) logger() *zap.Logger {
	if s.Log != nil {
		return s.Log
	}
	return zap.NewNop()
}

func (s Scope) records() *tasksclient.Client { return tasksclient.New(s.Tasks) }

func (s Scope) told() time.Time {
	if s.Told.IsZero() {
		return s.Now()
	}
	return s.Told
}

func (s Scope) today() time.Time { return LivedClock(s.told, s.Today)() }

func (s Scope) late() bool {
	return !s.Told.IsZero() && s.Now().Sub(s.Told) > answeredLate
}

func (s Scope) pastDay(date string) (string, error) {
	told, lived, date := s.told(), s.today(), strings.TrimSpace(date)
	if date == told.Format(isoDay) {
		date = lived.Format(isoDay)
	}
	if today := lived.Format(isoDay); s.late() && date > today {
		if _, err := time.Parse(isoDay, date); err == nil {
			return "", fmt.Errorf("Павел написал это %s в %s, позже этого дня он рассказать не мог: «сегодня» в его словах — %s; передай верный день и поправь title", dayWords(today), told.Format("15:04"), today)
		}
	}
	day, err := parsePastDay(date, lived)
	return s.inLivedYear(day, lived), err
}

func (s Scope) inLivedYear(day string, lived time.Time) string {
	at, err := time.Parse(isoDay, day)
	if err != nil || strings.Contains(s.Said, day[:len("2006")]) {
		return day
	}
	for oldest := lived.AddDate(0, -monthsTold, 0); at.Before(oldest); {
		at = at.AddDate(1, 0, 0)
	}
	if moved := at.Format(isoDay); moved <= lived.Format(isoDay) {
		return moved
	}
	return day
}

func (s Scope) moment(date, clock string) (*time.Time, error) {
	if strings.TrimSpace(clock) == "" {
		return nil, nil
	}
	day, err := s.pastDay(date)
	if err != nil {
		return nil, err
	}
	midnight, err := time.ParseInLocation(isoDay, day, s.told().Location())
	if err != nil {
		return nil, err
	}
	at, err := momentOn(clock, midnight, midnight)
	if err != nil {
		return nil, err
	}
	if _, notClock := ParseClock(clock); notClock == nil && day == s.today().Format(isoDay) && day != s.told().Format(isoDay) {
		if next := at.AddDate(0, 0, 1); !next.After(s.told().Add(mealToldAhead)) {
			at = next
		}
	}
	return &at, nil
}

func (s Scope) mealMoment(date, clock string) (*time.Time, error) {
	at, err := s.moment(date, clock)
	if err == nil && at == nil && strings.TrimSpace(date) == "" && s.late() {
		told := s.Told
		return &told, nil
	}
	if err != nil || at == nil || strings.TrimSpace(date) != "" {
		return at, err
	}
	if _, notClock := ParseClock(clock); notClock != nil || !at.After(s.told().Add(mealToldAhead)) {
		return at, nil
	}
	earlier := at.AddDate(0, 0, -1)
	return &earlier, nil
}

func (s Scope) day(said string) (string, error) {
	if strings.TrimSpace(said) == "" {
		return "", nil
	}
	return s.pastDay(said)
}

func (s Scope) token(tool string, args json.RawMessage) string {
	sum := sha1.Sum(append([]byte(s.Order.String()+":"+tool+":"), args...))
	return hex.EncodeToString(sum[:])
}

func (s Scope) open(ctx context.Context, in models.FormOpening) (models.FormCard, error) {
	in.RunID = s.RunID
	return s.Core.OpenForm(ctx, s.ChatID, s.Channel, in)
}

func (s Scope) record(ctx context.Context, kind, ref string) (tasksclient.Record, error) {
	return findRecord(ctx, s.records(), kind, ref, s.Now())
}

func findRecord(ctx context.Context, tasks *tasksclient.Client, kind, ref string, now time.Time) (tasksclient.Record, error) {
	ref = strings.ToLower(strings.Trim(strings.TrimSpace(ref), "#№"))
	if len(ref) < refLeast {
		return tasksclient.Record{}, fmt.Errorf("номер записи слишком короткий: %q", ref)
	}
	records, err := tasks.Records(ctx, kind, "2000-01-01", now.AddDate(1, 0, 0).Format(isoDay))
	if err != nil {
		return tasksclient.Record{}, err
	}
	for _, r := range records {
		if strings.HasPrefix(r.ID, ref) {
			return r, nil
		}
	}
	return tasksclient.Record{}, fmt.Errorf("записи #%s нет", ref)
}

func answerJSON(body map[string]any) (string, error) {
	raw, err := json.Marshal(body)
	if err != nil {
		return "", fmt.Errorf("ответ инструмента: %w", err)
	}
	return string(raw), nil
}

func listOf(item map[string]any, description string) map[string]any {
	out := map[string]any{"type": "array", "items": item}
	if description != "" {
		out["description"] = description
	}
	return out
}
