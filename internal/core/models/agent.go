package models

import (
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
	CostUSD          float64 `gorm:"column:cost_usd;not null" json:"cost_usd"`
}

type AgentRun struct {
	ID         uuid.UUID  `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	ChatID     int64      `gorm:"not null" json:"chat_id"`
	Thread     string     `gorm:"not null" json:"thread"`
	Kind       string     `gorm:"not null" json:"kind"`
	Title      string     `gorm:"not null" json:"title"`
	Status     string     `gorm:"not null" json:"status"`
	Result     string     `gorm:"not null" json:"result"`
	Model      string     `gorm:"not null" json:"model"`
	Tokens     `gorm:"embedded"`
	ModelCalls int         `gorm:"not null" json:"model_calls"`
	ToolCalls  int         `gorm:"not null" json:"tool_calls"`
	StartedAt  time.Time   `gorm:"not null" json:"started_at"`
	FinishedAt *time.Time  `json:"finished_at"`
	CreatedAt  time.Time   `json:"-"`
	Steps      []AgentStep `gorm:"foreignKey:RunID" json:"steps,omitempty"`
}

type AgentStep struct {
	ID         uuid.UUID `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	RunID      uuid.UUID `gorm:"type:uuid;not null" json:"run_id"`
	Seq        int       `gorm:"not null" json:"seq"`
	Kind       string    `gorm:"not null" json:"kind"`
	Name       string    `gorm:"not null" json:"name"`
	Input      string    `gorm:"not null" json:"input"`
	Output     string    `gorm:"not null" json:"output"`
	Thinking   string    `gorm:"not null" json:"thinking"`
	Error      string    `gorm:"not null" json:"error"`
	Tokens     `gorm:"embedded"`
	StartedAt  time.Time `gorm:"not null" json:"started_at"`
	DurationMs int       `gorm:"column:duration_ms;not null" json:"duration_ms"`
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

func (AgentRun) TableName() string   { return "agent_runs" }
func (AgentStep) TableName() string  { return "agent_steps" }
func (Form) TableName() string       { return "forms" }
func (Attachment) TableName() string { return "attachments" }
func (DayStart) TableName() string   { return "day_starts" }

func (m *AgentRun) BeforeCreate(*gorm.DB) error   { ensureUUID(&m.ID); return nil }
func (m *AgentStep) BeforeCreate(*gorm.DB) error  { ensureUUID(&m.ID); return nil }
func (m *Form) BeforeCreate(*gorm.DB) error       { ensureUUID(&m.ID); return nil }
func (m *Attachment) BeforeCreate(*gorm.DB) error { ensureUUID(&m.ID); return nil }

type RunFinish struct {
	Status string `json:"status"`
	Result string `json:"result"`
}

type RunQuery struct {
	ChatID int64
	Thread string
	Before time.Time
	Limit  int
}

type ThreadSummary struct {
	Thread
	LastAt *time.Time `json:"last_at"`
	Runs   int        `json:"runs"`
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
	Kind   string     `json:"kind"`
	At     time.Time  `json:"at"`
	End    *time.Time `json:"end,omitempty"`
	Open   bool       `json:"open,omitempty"`
	Title  string     `json:"title"`
	Detail string     `json:"detail,omitempty"`
	Source string     `json:"source,omitempty"`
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
}

type OutgoingMessage struct {
	Text        string      `json:"text"`
	RunID       *uuid.UUID  `json:"run_id,omitempty"`
	ReplyTo     *int64      `json:"reply_to,omitempty"`
	Origin      string      `json:"origin,omitempty"`
	Attachments []uuid.UUID `json:"attachments,omitempty"`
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
