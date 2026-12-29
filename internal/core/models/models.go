package models

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"
	"gorm.io/datatypes"
	"gorm.io/gorm"
)

const (
	KindMorningPlan      = "morning_plan"
	KindEveningReview    = "evening_review"
	KindDeadlineReminder = "deadline_reminder"
	KindFreePing         = "free_ping"
	KindQuestion         = "question"
	KindPraise           = "praise"
	KindDayReport        = "day_report"
	KindSelfReview       = "self_review"
	KindOrder            = "order"

	TriggerSchedule = "schedule"
	TriggerAgent    = "agent"

	OutcomePending     = "pending"
	OutcomeActivated   = "activated"
	OutcomePartial     = "partial"
	OutcomeIgnored     = "ignored"
	OutcomeRefused     = "refused"
	OutcomeRescheduled = "rescheduled"

	RoleUser      = "user"
	RoleAssistant = "assistant"
	RoleTool      = "tool"

	ToneNeutral = "neutral"

	SourceTasks    = "tasks"
	SourcePomodoro = "pomodoro"
	SourceBot      = "bot"
	SourcePhone    = "phone"

	TypePhoneUsageSnapshot  = "phone.usage.snapshot"
	TypePhoneActivityEvents = "phone.activity.events"
	TypePhoneAppHeartbeat   = "phone.app.heartbeat"
	TypePhoneChatSync       = "phone.chat.sync"

	DefaultMorningPlanMin      = 540
	DefaultEveningReviewMin    = 1290
	DefaultFreePingDailyBudget = 3
)

type ChatProfile struct {
	ID                  uuid.UUID                   `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	ChatID              int64                       `gorm:"uniqueIndex;not null" json:"chat_id"`
	Timezone            string                      `gorm:"not null" json:"timezone"`
	QuietStartMin       *int                        `json:"quiet_start_min"`
	QuietEndMin         *int                        `json:"quiet_end_min"`
	MorningPlanMin      int                         `gorm:"not null;default:540" json:"morning_plan_min"`
	EveningReviewMin    int                         `gorm:"not null;default:1290" json:"evening_review_min"`
	DayReportMin        *int                        `json:"day_report_min"`
	FreePingDailyBudget int                         `gorm:"not null;default:3" json:"free_ping_daily_budget"`
	DefaultTone         string                      `gorm:"type:tone;not null;default:'neutral'" json:"default_tone"`
	PhoneLimitMin       *int                        `json:"phone_limit_min"`
	Persona             *string                     `json:"persona"`
	PausedUntil         *Date                       `gorm:"type:date" json:"paused_until"`
	MutedUntil          *time.Time                  `json:"muted_until"`
	MessagesOff         datatypes.JSONSlice[string] `gorm:"not null;default:'[]'" json:"messages_off"`
	CreatedAt           time.Time                   `json:"created_at"`
	UpdatedAt           time.Time                   `json:"updated_at"`
}

type Intervention struct {
	ID                uuid.UUID      `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	ChatProfileID     uuid.UUID      `gorm:"type:uuid;not null" json:"chat_profile_id"`
	Kind              string         `gorm:"type:intervention_kind;not null" json:"kind"`
	TriggeredBy       string         `gorm:"type:intervention_trigger;not null" json:"triggered_by"`
	TaskSource        *string        `json:"task_source"`
	TaskExternalID    *string        `json:"task_external_id"`
	TargetDate        *Date          `gorm:"type:date" json:"target_date"`
	Stage             *string        `json:"stage"`
	Topic             string         `gorm:"not null;default:''" json:"topic,omitempty"`
	SnoozeUntil       *time.Time     `json:"snooze_until"`
	Body              string         `gorm:"not null" json:"body"`
	Tone              string         `gorm:"type:tone;not null" json:"tone"`
	TelegramMessageID *int64         `json:"telegram_message_id"`
	SentAt            time.Time      `gorm:"not null" json:"sent_at"`
	WindowEndsAt      time.Time      `gorm:"not null" json:"window_ends_at"`
	Outcome           string         `gorm:"type:intervention_outcome;not null;default:'pending'" json:"outcome"`
	Evidence          datatypes.JSON `gorm:"not null;default:'[]'" json:"evidence"`
	OutcomeAt         *time.Time     `json:"outcome_at"`
	LocalDate         Date           `gorm:"type:date;not null" json:"local_date"`
	CreatedAt         time.Time      `json:"created_at"`
	UpdatedAt         time.Time      `json:"updated_at"`
}

type InboxEvent struct {
	ID            uuid.UUID      `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	EventID       string         `gorm:"not null" json:"event_id"`
	Source        string         `gorm:"not null" json:"source"`
	Type          string         `gorm:"not null" json:"type"`
	Subject       *string        `json:"subject"`
	OccurredAt    time.Time      `gorm:"not null" json:"occurred_at"`
	Payload       datatypes.JSON `gorm:"not null" json:"payload"`
	ProcessedAt   *time.Time     `json:"processed_at"`
	Attempts      int            `gorm:"not null;default:0" json:"attempts"`
	LastError     *string        `json:"last_error"`
	NextAttemptAt *time.Time     `json:"next_attempt_at"`
	CreatedAt     time.Time      `json:"created_at"`
}

type DialogMessage struct {
	ID             uuid.UUID      `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	ChatProfileID  uuid.UUID      `gorm:"type:uuid;not null" json:"chat_profile_id"`
	Role           string         `gorm:"type:message_role;not null" json:"role"`
	Content        *string        `json:"content"`
	ToolCalls      datatypes.JSON `json:"tool_calls"`
	ToolCallID     *string        `json:"tool_call_id"`
	InterventionID *uuid.UUID     `gorm:"type:uuid" json:"intervention_id"`

	Origin            string         `gorm:"not null;default:'dialog'" json:"origin"`
	RunID             *uuid.UUID     `gorm:"type:uuid" json:"run_id"`
	FormID            *uuid.UUID     `gorm:"type:uuid" json:"form_id"`
	Attachments       datatypes.JSON `json:"attachments,omitempty"`
	Buttons           datatypes.JSON `json:"buttons,omitempty"`
	TelegramMessageID *int64         `json:"telegram_message_id"`
	ReplyToID         *uuid.UUID     `gorm:"type:uuid" json:"reply_to_id,omitempty"`
	OriginalContent   *string        `json:"original_content,omitempty"`
	EditedAt          *time.Time     `json:"edited_at,omitempty"`
	DeletedAt         *time.Time     `json:"deleted_at,omitempty"`
	Form              *FormCard      `gorm:"-" json:"form,omitempty"`

	CreatedAt time.Time `json:"created_at"`
}

func (m DialogMessage) Text() string {
	if m.Content == nil {
		return ""
	}
	return *m.Content
}

func (m DialogMessage) Ref() string {
	return m.ID.String()[:8]
}

func (m DialogMessage) AttachmentIDs() []uuid.UUID {
	var ids []uuid.UUID
	_ = json.Unmarshal(m.Attachments, &ids)
	return ids
}

type AgentNote struct {
	ID        uuid.UUID      `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	Key       string         `gorm:"uniqueIndex;not null" json:"key"`
	Value     datatypes.JSON `gorm:"not null" json:"value"`
	ExpiresAt *time.Time     `json:"expires_at"`
	CreatedAt time.Time      `json:"created_at"`
	UpdatedAt time.Time      `json:"updated_at"`
}

type OutboxEvent struct {
	ID            uuid.UUID      `gorm:"type:uuid;primaryKey;default:gen_random_uuid()"`
	EventType     string         `gorm:"not null"`
	AggregateType string         `gorm:"not null"`
	AggregateID   uuid.UUID      `gorm:"type:uuid;not null"`
	Payload       datatypes.JSON `gorm:"not null"`
	CreatedAt     time.Time
	PublishedAt   *time.Time
	Attempts      int `gorm:"not null;default:0"`
	LastError     *string
}

type DeviceEvent struct {
	ID         uuid.UUID      `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	ChatID     int64          `gorm:"not null" json:"chat_id"`
	DeviceID   string         `gorm:"not null" json:"device_id"`
	Source     string         `gorm:"not null" json:"source"`
	Kind       string         `gorm:"not null" json:"kind"`
	Package    string         `gorm:"not null" json:"package"`
	Label      string         `gorm:"not null" json:"label"`
	Category   string         `gorm:"not null" json:"category"`
	State      string         `gorm:"not null" json:"state"`
	Title      string         `gorm:"not null" json:"title"`
	Artist     string         `gorm:"not null" json:"artist"`
	Detail     datatypes.JSON `gorm:"not null" json:"detail"`
	OccurredAt time.Time      `gorm:"not null" json:"occurred_at"`
	CreatedAt  time.Time      `json:"created_at"`
}

type PhoneActivity struct {
	UpdatedAt                  *time.Time        `json:"updated_at"`
	TodayMinutes               int               `json:"today_minutes"`
	TodayDistractingMinutes    int               `json:"today_distracting_minutes"`
	LastHourDistractingMinutes int               `json:"last_hour_distracting_minutes"`
	NowDistractingMinutes      int               `json:"now_distracting_minutes"`
	ForegroundApp              string            `json:"foreground_app"`
	ByCategory                 map[string]int    `json:"by_category"`
	TopApps                    []PhoneAppMinutes `json:"top_apps"`
}

type PhoneAppMinutes struct {
	Label    string `json:"label"`
	Category string `json:"category"`
	Minutes  int    `json:"minutes"`
}

func (ChatProfile) TableName() string   { return "chat_profiles" }
func (Intervention) TableName() string  { return "interventions" }
func (InboxEvent) TableName() string    { return "inbox_events" }
func (DialogMessage) TableName() string { return "dialog_messages" }
func (AgentNote) TableName() string     { return "agent_notes" }
func (OutboxEvent) TableName() string   { return "events_outbox" }
func (DeviceEvent) TableName() string   { return "device_events" }

func (EventRun) TableName() string    { return "event_runs" }
func (BotQuestion) TableName() string { return "bot_questions" }
func (NudgeClaim) TableName() string  { return "nudge_claims" }

func ensureUUID(id *uuid.UUID) {
	if *id == uuid.Nil {
		*id = uuid.New()
	}
}

func (m *ChatProfile) BeforeCreate(*gorm.DB) error  { ensureUUID(&m.ID); return nil }
func (m *Intervention) BeforeCreate(*gorm.DB) error { ensureUUID(&m.ID); return nil }
func (m *InboxEvent) BeforeCreate(*gorm.DB) error   { ensureUUID(&m.ID); return nil }
func (m *DialogMessage) BeforeCreate(*gorm.DB) error {
	ensureUUID(&m.ID)
	if m.Origin == "" {
		m.Origin = OriginDialog
	}
	return nil
}
func (m *AgentNote) BeforeCreate(*gorm.DB) error   { ensureUUID(&m.ID); return nil }
func (m *EventRun) BeforeCreate(*gorm.DB) error    { ensureUUID(&m.ID); return nil }
func (m *BotQuestion) BeforeCreate(*gorm.DB) error { ensureUUID(&m.ID); return nil }
func (m *NudgeClaim) BeforeCreate(*gorm.DB) error  { ensureUUID(&m.ID); return nil }
func (m *OutboxEvent) BeforeCreate(*gorm.DB) error { ensureUUID(&m.ID); return nil }
func (m *DeviceEvent) BeforeCreate(*gorm.DB) error { ensureUUID(&m.ID); return nil }

const (
	EventRunSourceButton = "button"
	EventRunSourceChat   = "chat"

	QuestionEventStart = "event_start"

	AnswerYes = "yes"
	AnswerNo  = "no"
)

type EventRun struct {
	ID          uuid.UUID  `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	ChatID      int64      `gorm:"not null" json:"chat_id"`
	TaskID      string     `gorm:"not null" json:"task_id"`
	LocalDate   string     `gorm:"not null" json:"local_date"`
	StartedAt   time.Time  `gorm:"not null" json:"started_at"`
	EndedAt     *time.Time `json:"ended_at,omitempty"`
	Cancelled   bool       `gorm:"not null" json:"cancelled,omitempty"`
	Source      string     `gorm:"not null" json:"source"`
	StartByPlan bool       `gorm:"not null" json:"start_by_plan,omitempty"`
	EndByPlan   bool       `gorm:"not null" json:"end_by_plan,omitempty"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
}

type BotQuestion struct {
	ID                uuid.UUID  `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	ChatID            int64      `gorm:"not null" json:"chat_id"`
	Kind              string     `gorm:"not null" json:"kind"`
	TaskID            string     `gorm:"not null" json:"task_id"`
	LocalDate         string     `gorm:"not null" json:"local_date"`
	Body              string     `gorm:"not null" json:"body"`
	TelegramMessageID *int64     `json:"telegram_message_id,omitempty"`
	DialogMessageID   *uuid.UUID `gorm:"type:uuid" json:"dialog_message_id,omitempty"`
	AskedAt           time.Time  `gorm:"not null" json:"asked_at"`
	Answer            *string    `json:"answer,omitempty"`
	AnsweredAt        *time.Time `json:"answered_at,omitempty"`
	CreatedAt         time.Time  `json:"created_at"`
}

type NudgeClaim struct {
	ID             uuid.UUID  `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	InterventionID uuid.UUID  `gorm:"type:uuid;not null" json:"intervention_id"`
	Reason         string     `gorm:"not null" json:"reason"`
	ClaimFrom      time.Time  `gorm:"not null" json:"claim_from"`
	ClaimTo        time.Time  `gorm:"not null" json:"claim_to"`
	CorrectedAt    *time.Time `json:"corrected_at,omitempty"`
	Correction     *string    `json:"correction,omitempty"`
	CreatedAt      time.Time  `json:"created_at"`
}

type PhoneSilence struct {
	From     string `json:"from"`
	To       string `json:"to,omitempty"`
	Minutes  int    `json:"minutes"`
	Duration string `json:"duration"`
}

type PhoneLink struct {
	Since         string         `json:"since"`
	Rule          string         `json:"rule"`
	Count         int            `json:"count"`
	Total         string         `json:"total"`
	Silences      []PhoneSilence `json:"silences,omitempty"`
	Open          *PhoneSilence  `json:"open_now,omitempty"`
	TotalWithOpen string         `json:"total_with_open,omitempty"`
	LastContact   string         `json:"last_contact"`
	Version       string         `json:"app_version,omitempty"`
	Checks        []string       `json:"checks_at_last_contact,omitempty"`
	Exits         []string       `json:"app_stops,omitempty"`
}
