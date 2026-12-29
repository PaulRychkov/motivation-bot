package models

import (
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
)

var (
	ErrNotFound    = errors.New("not found")
	ErrUnavailable = errors.New("storage unavailable")
	ErrInvalid     = errors.New("invalid request")
)

type DialogAppend struct {
	Role                     string          `json:"role"`
	Content                  *string         `json:"content"`
	ToolCalls                json.RawMessage `json:"tool_calls,omitempty"`
	ToolCallID               *string         `json:"tool_call_id,omitempty"`
	InterventionID           *uuid.UUID      `json:"intervention_id,omitempty"`
	ReplyToTelegramMessageID *int64          `json:"reply_to_telegram_message_id,omitempty"`
	ReplyTo                  *uuid.UUID      `json:"reply_to,omitempty"`
	TelegramMessageID        *int64          `json:"telegram_message_id,omitempty"`
	Origin                   string          `json:"origin,omitempty"`
	RunID                    *uuid.UUID      `json:"run_id,omitempty"`
	FormID                   *uuid.UUID      `json:"form_id,omitempty"`
	Attachments              []uuid.UUID     `json:"attachments,omitempty"`
	FromApp                  bool            `json:"from_app,omitempty"`
	Buttons                  []MessageButton `json:"buttons,omitempty"`
}

type MessageButton struct {
	Text string `json:"text"`
	Data string `json:"data"`
}

type KindStat struct {
	Kind    string `json:"kind"`
	Outcome string `json:"outcome"`
	Count   int64  `json:"count"`
}

type NoteUpsert struct {
	Value     json.RawMessage `json:"value"`
	ExpiresAt *time.Time      `json:"expires_at,omitempty"`
}

type EnsureProfileResult struct {
	Profile ChatProfile `json:"profile"`
	Created bool        `json:"created"`
}

type AgentInterventionRequest struct {
	ChatID         int64          `json:"chat_id"`
	Kind           string         `json:"kind"`
	TaskSource     *string        `json:"task_source,omitempty"`
	TaskExternalID *string        `json:"task_external_id,omitempty"`
	TargetDate     *string        `json:"target_date,omitempty"`
	Context        map[string]any `json:"context,omitempty"`
}

const (
	IngestAccepted = "accepted"
	IngestStored   = "stored"
)

type IngestResult struct {
	Status     string `json:"status"`
	Received   int    `json:"received"`
	Stored     int    `json:"stored"`
	Duplicates int    `json:"duplicates"`
	Skipped    int    `json:"skipped"`
}

type AgentInterventionResult struct {
	Status       string        `json:"status"`
	Intervention *Intervention `json:"intervention,omitempty"`
}

const (
	DayTaskEvent  = "event"
	DayTaskWindow = "window"
	DayTaskEffort = "effort"
)

type DayTask struct {
	TaskID           string `json:"task_id,omitempty"`
	OccurrenceID     string `json:"occurrence_id,omitempty"`
	Title            string `json:"title"`
	Kind             string `json:"kind"`
	Start            string `json:"start,omitempty"`
	End              string `json:"end,omitempty"`
	EffortMinutes    int    `json:"effort_minutes,omitempty"`
	ProgressMinutes  int    `json:"progress_minutes"`
	Status           string `json:"status"`
	RequiresPomodoro bool   `json:"requires_pomodoro"`
	Reschedulable    bool   `json:"reschedulable"`
	Recurrence       string `json:"recurrence"`
	Replaces         string `json:"replaces,omitempty"`
}

type TaskSlots struct {
	Title string `json:"title"`
	Slots int    `json:"slots"`
	Done  int    `json:"done"`
}

type PomodoroSummary struct {
	Planned  int         `json:"planned,omitempty"`
	Total    int         `json:"total"`
	Done     int         `json:"done"`
	Overflow int         `json:"overflow"`
	Credit   float64     `json:"credit"`
	Phase    string      `json:"phase,omitempty"`
	ByTask   []TaskSlots `json:"by_task"`
	Slots    []PlanSlot  `json:"slots,omitempty"`
	PlanLost bool        `json:"plan_lost,omitempty"`
}

// PlanSlot is one slot of the pomodoro day plan as the agent sees it: its index for set_plan_slot / start_slot.
type PlanSlot struct {
	Idx          int    `json:"idx"`
	Start        string `json:"start,omitempty"`
	End          string `json:"end,omitempty"`
	Title        string `json:"title"`
	TaskID       string `json:"task_id,omitempty"`
	FocusMinutes int    `json:"focus_minutes,omitempty"`
	Window       string `json:"window,omitempty"`
	Pinned       bool   `json:"pinned,omitempty"`
	Done         bool   `json:"done,omitempty"`
	Overflow     bool   `json:"overflow,omitempty"`
	State        string `json:"state,omitempty"`
}

type DaySnapshot struct {
	Date      string    `json:"date"`
	StartedAt time.Time `json:"started_at,omitzero"`

	Now      string           `json:"now"`
	Tasks    []DayTask        `json:"tasks"`
	Pomodoro *PomodoroSummary `json:"pomodoro,omitempty"`

	Facts      []string `json:"facts,omitempty"`
	DataStatus []string `json:"data_status,omitempty"`
	MutedUntil string   `json:"muted_until,omitempty"`
}

// EventStartRequest is what the user said about a timed event of the day, by task id or by title: when
// it started, when it ended, or that it did not happen.
type EventStartRequest struct {
	TaskID    string     `json:"task_id,omitempty"`
	Title     string     `json:"title,omitempty"`
	StartedAt *time.Time `json:"started_at,omitempty"`
	EndedAt   *time.Time `json:"ended_at,omitempty"`
	Cancelled bool       `json:"cancelled,omitempty"`
	JustNow   bool       `json:"just_now,omitempty"`
	Still     bool       `json:"-"`
}

type BotMessageKind struct {
	Kind    string `json:"kind"`
	When    string `json:"when,omitempty"`
	Off     bool   `json:"off,omitempty"`
	NotSent string `json:"not_sent,omitempty"`
}

type BotMessages struct {
	Kinds     []BotMessageKind `json:"kinds"`
	SilentNow string           `json:"silent_now,omitempty"`
	Snoozed   []Snooze         `json:"snoozed,omitempty"`
	Once      []OnceTimes      `json:"once,omitempty"`
}

type SnoozeRequest struct {
	Event  string    `json:"event"`
	TaskID string    `json:"task_id,omitempty"`
	Until  time.Time `json:"until"`
}

type OnceRequest struct {
	Date  string          `json:"date"`
	Times map[string]*int `json:"times"`
}

type OnceTimes struct {
	Date  string         `json:"date"`
	Times map[string]int `json:"times"`
}

type Snooze struct {
	TaskID string    `json:"task_id"`
	Title  string    `json:"title"`
	Until  time.Time `json:"until"`
	Asked  bool      `json:"asked,omitempty"`
}
