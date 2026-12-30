package models

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"
	"gorm.io/datatypes"
	"gorm.io/gorm"
)

const (
	OriginDialog     = "dialog"
	OriginBackground = "background"
	OriginButton     = "button"
	OriginForm       = "form"

	ThreadDialog = "dialog"
	ThreadPlan   = "plan"
	ThreadWatch  = "watch"
	ThreadBody   = "body"
	ThreadData   = "data"

	RunRunning = "running"
	RunDone    = "done"
	RunSkipped = "skipped"
	RunFailed  = "failed"

	StepModel   = "model"
	StepTool    = "tool"
	StepSkill   = "skill"
	StepCheck   = "check"
	StepMessage = "message"
	StepForm    = "form"
	StepLog     = "log"

	FormOpen      = "open"
	FormDone      = "done"
	FormCancelled = "cancelled"
)

type Thread struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	About    string `json:"about"`
	Writable bool   `json:"writable"`
}

var Threads = []Thread{
	{ID: ThreadDialog, Title: "Чат", About: "Диалог с ботом, общий с Telegram", Writable: true},
	{ID: ThreadPlan, Title: "План дня", About: "Утренний план, напоминания, вечерний итог, отчёт о дне"},
	{ID: ThreadWatch, Title: "Наблюдение", About: "Что бот видит на ноутбуке и телефоне, когда решает написать и как исправляет свои сообщения"},
	{ID: ThreadBody, Title: "Спорт и питание", About: "Тренировки, опросы после них, еда, вес и цели"},
	{ID: ThreadData, Title: "Данные", About: "Обмен с телефоном, браслетом, помидором и задачами"},
}

func KindThread(kind string) string {
	switch kind {
	case KindMorningPlan, KindEveningReview, KindDayReport, KindDeadlineReminder, KindPraise:
		return ThreadPlan
	case KindOrder:
		return ThreadDialog
	}
	return ThreadWatch
}

func KnownOrigin(origin string) bool {
	switch origin {
	case OriginDialog, OriginBackground, OriginButton, OriginForm:
		return true
	}
	return false
}

func KnownThread(id string) bool {
	for _, t := range Threads {
		if t.ID == id {
			return true
		}
	}
	return false
}

type Tokens struct {
	PromptTokens     int     `gorm:"not null" json:"prompt_tokens"`
	CompletionTokens int     `gorm:"not null" json:"completion_tokens"`
	CachedTokens     int     `gorm:"not null" json:"cached_tokens"`
	ReasoningTokens  int     `gorm:"not null" json:"reasoning_tokens"`
	CostUSD          float64 `gorm:"column:cost_usd;not null" json:"cost_usd"`
}

type AgentRun struct {
	ID         uuid.UUID `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	ChatID     int64     `gorm:"not null" json:"chat_id"`
	Thread     string    `gorm:"not null" json:"thread"`
	Kind       string    `gorm:"not null" json:"kind"`
	Title      string    `gorm:"not null" json:"title"`
	Status     string    `gorm:"not null" json:"status"`
	Result     string    `gorm:"not null" json:"result"`
	Model      string    `gorm:"not null" json:"model"`
	Tokens     `gorm:"embedded"`
	ModelCalls int            `gorm:"not null" json:"model_calls"`
	ToolCalls  int            `gorm:"not null" json:"tool_calls"`
	StartedAt  time.Time      `gorm:"not null" json:"started_at"`
	FinishedAt *time.Time     `json:"finished_at"`
	Repeats    int            `gorm:"not null" json:"repeats"`
	LastAt     time.Time      `gorm:"not null" json:"last_at"`
	Data       datatypes.JSON `json:"data"`
	CreatedAt  time.Time      `json:"-"`
	Steps      []AgentStep    `gorm:"foreignKey:RunID" json:"steps,omitempty"`
}

type Field struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

type AgentStep struct {
	ID         uuid.UUID `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	RunID      uuid.UUID `gorm:"type:uuid;not null" json:"run_id"`
	Seq        int       `gorm:"not null" json:"seq"`
	Kind       string    `gorm:"not null" json:"kind"`
	Name       string    `gorm:"not null" json:"name"`
	Title      string    `gorm:"not null" json:"title"`
	Summary    string    `gorm:"not null" json:"summary"`
	Model      string    `gorm:"not null" json:"model"`
	Attempts   int       `gorm:"not null" json:"attempts"`
	SideEffect bool      `gorm:"not null" json:"side_effect"`
	Error      string    `gorm:"not null" json:"error"`
	Tokens     `gorm:"embedded"`
	StartedAt  time.Time      `gorm:"not null" json:"started_at"`
	DurationMs int            `gorm:"column:duration_ms;not null" json:"duration_ms"`
	Details    bool           `gorm:"->" json:"details"`
	Request    datatypes.JSON `json:"request,omitempty"`
	Response   datatypes.JSON `json:"response,omitempty"`
	Input      string         `gorm:"not null" json:"input,omitempty"`
	Output     string         `gorm:"not null" json:"output,omitempty"`
	Thinking   string         `gorm:"not null" json:"thinking,omitempty"`
	RawError   string         `gorm:"not null" json:"raw_error,omitempty"`
	Truncated  bool           `gorm:"not null" json:"truncated,omitempty"`
}

const StepDetailsExpr = "(input <> '' OR output <> '' OR thinking <> '' OR raw_error <> '' OR request IS NOT NULL OR response IS NOT NULL) AS details"

var StepLightColumns = []string{
	"id", "run_id", "seq", "kind", "name", "title", "summary", "model", "attempts", "side_effect", "error",
	"prompt_tokens", "completion_tokens", "cached_tokens", "reasoning_tokens", "cost_usd", "started_at", "duration_ms",
	StepDetailsExpr,
}

func (s AgentStep) HasDetails() bool {
	return s.Input != "" || s.Output != "" || s.Thinking != "" || s.RawError != "" || len(s.Request) > 0 || len(s.Response) > 0
}

func (s AgentStep) Light() AgentStep {
	s.Details = s.Details || s.HasDetails()
	s.Input, s.Output, s.Thinking, s.RawError, s.Truncated = "", "", "", "", false
	s.Request, s.Response = nil, nil
	return s
}

func PackFields(fields []Field) datatypes.JSON {
	if len(fields) == 0 {
		return nil
	}
	b, err := json.Marshal(fields)
	if err != nil {
		return nil
	}
	return b
}

func UnpackFields(raw datatypes.JSON) []Field {
	if len(raw) == 0 {
		return nil
	}
	var fields []Field
	if err := json.Unmarshal(raw, &fields); err != nil {
		return nil
	}
	return fields
}

type Form struct {
	ID              uuid.UUID      `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	ChatID          int64          `gorm:"not null" json:"chat_id"`
	Kind            string         `gorm:"not null" json:"kind"`
	Title           string         `gorm:"not null" json:"title"`
	State           datatypes.JSON `gorm:"not null" json:"-"`
	Status          string         `gorm:"not null" json:"status"`
	Subject         string         `gorm:"not null" json:"subject"`
	DialogMessageID *uuid.UUID     `gorm:"type:uuid" json:"dialog_message_id"`
	CreatedAt       time.Time      `json:"created_at"`
	UpdatedAt       time.Time      `json:"updated_at"`
}

type Attachment struct {
	ID        uuid.UUID `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	ChatID    int64     `gorm:"not null" json:"chat_id"`
	Mime      string    `gorm:"not null" json:"mime"`
	Body      []byte    `gorm:"not null" json:"-"`
	Thumb     []byte    `json:"-"`
	CreatedAt time.Time `json:"created_at"`
}

type DayStart struct {
	ChatID    int64     `gorm:"primaryKey;autoIncrement:false" json:"-"`
	Date      string    `gorm:"primaryKey" json:"date"`
	StartsAt  time.Time `gorm:"not null" json:"starts_at"`
	Source    string    `gorm:"not null" json:"source"`
	UpdatedAt time.Time `json:"-"`
}

type DayPlan struct {
	ChatID    int64          `gorm:"primaryKey;autoIncrement:false"`
	Date      string         `gorm:"primaryKey"`
	Slots     int            `gorm:"not null"`
	Tasks     datatypes.JSON `gorm:"not null"`
	UpdatedAt time.Time
}

func (AgentRun) TableName() string   { return "agent_runs" }
func (AgentStep) TableName() string  { return "agent_steps" }
func (Form) TableName() string       { return "forms" }
func (Attachment) TableName() string { return "attachments" }
func (DayStart) TableName() string   { return "day_starts" }
func (DayPlan) TableName() string    { return "day_plans" }

func (m *AgentRun) BeforeCreate(*gorm.DB) error {
	ensureUUID(&m.ID)
	if m.Repeats == 0 {
		m.Repeats = 1
	}
	if m.LastAt.IsZero() {
		m.LastAt = m.StartedAt
	}
	return nil
}

func (m *AgentStep) BeforeCreate(*gorm.DB) error  { ensureUUID(&m.ID); return nil }
func (m *Form) BeforeCreate(*gorm.DB) error       { ensureUUID(&m.ID); return nil }
func (m *Attachment) BeforeCreate(*gorm.DB) error { ensureUUID(&m.ID); return nil }

type RunFinish struct {
	Status string         `json:"status"`
	Result string         `json:"result"`
	Data   datatypes.JSON `json:"data,omitempty"`
}

type RunQuery struct {
	ChatID int64
	Thread string
	Before time.Time
	Limit  int
}

type ThreadSummary struct {
	Thread
	LastAt     *time.Time `json:"last_at"`
	LastTitle  string     `json:"last_title"`
	LastStatus string     `json:"last_status"`
	Running    bool       `json:"running"`
	Runs       int        `json:"runs"`
	Tokens
}

type UsagePeriod struct {
	Since      time.Time `json:"since"`
	ModelCalls int       `json:"model_calls"`
	Tokens
}

type UsageByModel struct {
	Model      string `json:"model"`
	ModelCalls int    `json:"model_calls"`
	Tokens
}

type UsageSummary struct {
	Today  UsagePeriod    `json:"today"`
	Month  UsagePeriod    `json:"month"`
	Models []UsageByModel `json:"models"`
}

type DialogQuery struct {
	From   time.Time
	To     time.Time
	Before time.Time
	Text   string
	Limit  int
}

type JournalEntry struct {
	Kind     string     `json:"kind"`
	Exercise string     `json:"exercise,omitempty"`
	At       time.Time  `json:"at"`
	End      *time.Time `json:"end,omitempty"`
	Open     bool       `json:"open,omitempty"`
	Title    string     `json:"title"`
	Detail   string     `json:"detail,omitempty"`
	Source   string     `json:"source,omitempty"`

	Sleep *SleepFigures `json:"sleep,omitempty"`
}

type SleepFigures struct {
	Asleep int `json:"asleep"`
	Deep   int `json:"deep"`
	Light  int `json:"light"`
	Rem    int `json:"rem"`
	Awake  int `json:"awake"`

	Cut     bool       `json:"cut,omitempty"`
	AwakeAt *time.Time `json:"awake_at,omitempty"`
}

type Journal struct {
	From     time.Time      `json:"from"`
	To       time.Time      `json:"to"`
	Timezone string         `json:"timezone"`
	Entries  []JournalEntry `json:"entries"`
	Text     string         `json:"text"`
	Missing  []string       `json:"missing,omitempty"`
}

type JournalQuery struct {
	Date         string
	From         time.Time
	To           time.Time
	Kinds        []string
	LeastMinutes int
	Last         int
}

type OutgoingMessage struct {
	Text        string      `json:"text"`
	RunID       *uuid.UUID  `json:"run_id,omitempty"`
	ReplyTo     *int64      `json:"reply_to,omitempty"`
	Origin      string      `json:"origin,omitempty"`
	Attachments []uuid.UUID `json:"attachments,omitempty"`
	Permit      *Permit     `json:"permit,omitempty"`
}

type ChatEvent struct {
	Type    string         `json:"type"`
	ChatID  int64          `json:"chat_id"`
	Message *DialogMessage `json:"message,omitempty"`
	Run     *AgentRun      `json:"run,omitempty"`
	Step    *AgentStep     `json:"step,omitempty"`
	Form    *FormCard      `json:"form,omitempty"`
}

const (
	ChatEventMessage = "message"
	ChatEventRun     = "run"
	ChatEventStep    = "step"
	ChatEventForm    = "form"
)
