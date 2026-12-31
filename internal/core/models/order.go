package models

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/datatypes"
)

const (
	OrderOpen     = "open"
	OrderAnswered = "answered"
	OrderDropped  = "dropped"
)

const (
	AwaitsBand  = "band"
	AwaitsPhone = "phone"
)

const (
	NeedChange = "change"
	NeedText   = "text"
)

type OrderNeed struct {
	ID    int    `json:"id"`
	Must  string `json:"must"`
	Check string `json:"check"`
	Tool  string `json:"tool,omitempty"`
}

type OrderFormat struct {
	OnlyNumbers int  `json:"only_numbers,omitempty"`
	MaxWords    int  `json:"max_words,omitempty"`
	NoQuestions bool `json:"no_questions,omitempty"`
}

type ToolCall struct {
	Tool   string    `json:"tool"`
	Input  string    `json:"input,omitempty"`
	Output string    `json:"output,omitempty"`
	Failed bool      `json:"failed,omitempty"`
	Read   bool      `json:"read,omitempty"`
	At     time.Time `json:"at"`
}

type Order struct {
	ID            uuid.UUID                       `gorm:"type:uuid;primaryKey" json:"id"`
	ChatProfileID uuid.UUID                       `gorm:"type:uuid;not null;index" json:"chat_profile_id"`
	Status        string                          `gorm:"not null" json:"status"`
	Task          string                          `json:"task"`
	Said          datatypes.JSONSlice[string]     `json:"said"`
	Needs         datatypes.JSONSlice[OrderNeed]  `json:"needs"`
	Format        datatypes.JSONType[OrderFormat] `json:"format"`
	Complaint     bool                            `json:"complaint"`
	Calls         datatypes.JSONSlice[ToolCall]   `gorm:"column:effects" json:"calls"`
	Rejected      datatypes.JSONSlice[string]     `json:"rejected"`
	Attachments   datatypes.JSONSlice[string]     `json:"attachments"`
	Channel       string                          `json:"channel"`
	ReplyTo       *int64                          `json:"reply_to,omitempty"`
	MessageID     int64                           `json:"message_id,omitempty"`
	Attempts      int                             `json:"attempts"`
	LastReason    string                          `json:"last_reason,omitempty"`
	Awaits        string                          `json:"awaits,omitempty"`
	NextAt        *time.Time                      `json:"next_at,omitempty"`
	CreatedAt     time.Time                       `json:"created_at"`
	UpdatedAt     time.Time                       `json:"updated_at"`
	ClosedAt      *time.Time                      `json:"closed_at,omitempty"`
}

func (Order) TableName() string { return "dialog_orders" }

type Proof struct {
	Need  string `json:"need"`
	Quote string `json:"quote"`
}

type Permit struct {
	Order  uuid.UUID `json:"order"`
	Digest string    `json:"digest"`
	Proofs []Proof   `json:"proofs"`
}

func TextDigest(text string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(text)))
	return hex.EncodeToString(sum[:])
}

func (p *Permit) Covers(text string) bool {
	return p != nil && p.Order != uuid.Nil && len(p.Proofs) > 0 && p.Digest == TextDigest(text)
}
