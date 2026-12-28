package main

import (
	"encoding/json"
	"time"
)

const (
	statusOK     = "ok"
	statusFailed = "failed"
)

type Job struct {
	Case        Case          `json:"case"`
	Now         time.Time     `json:"now"`
	ChatID      int64         `json:"chat_id"`
	CoreDB      string        `json:"core_db"`
	TasksDB     string        `json:"tasks_db"`
	PomodoroDB  string        `json:"pomodoro_db"`
	TasksURL    string        `json:"tasks_url"`
	PomodoroURL string        `json:"pomodoro_url"`
	GatewayURL  string        `json:"gateway_url,omitempty"`
	Photos      string        `json:"photos"`
	Retries     int           `json:"retries"`
	Dry         bool          `json:"dry,omitempty"`
	TurnTimeout time.Duration `json:"turn_timeout"`
}

type Card struct {
	ID     string          `json:"id"`
	Kind   string          `json:"kind"`
	Status string          `json:"status"`
	Text   string          `json:"text,omitempty"`
	Answer string          `json:"answer,omitempty"`
	View   json.RawMessage `json:"view,omitempty"`
}

type Shown struct {
	Ref         string   `json:"ref"`
	Role        string   `json:"role"`
	At          string   `json:"at"`
	Text        string   `json:"text"`
	Buttons     []string `json:"buttons,omitempty"`
	Attachments int      `json:"attachments,omitempty"`
	Card        *Card    `json:"card,omitempty"`
	Original    string   `json:"original,omitempty"`
	Edited      bool     `json:"edited,omitempty"`
	Deleted     bool     `json:"deleted,omitempty"`
	Older       bool     `json:"older,omitempty"`
}

type Event struct {
	Seconds float64 `json:"seconds"`
	Type    string  `json:"type"`
	Ref     string  `json:"ref"`
	Role    string  `json:"role,omitempty"`
	Before  string  `json:"before,omitempty"`
	Text    string  `json:"text,omitempty"`
}

type Call struct {
	Step    int             `json:"step"`
	Name    string          `json:"name"`
	Args    json.RawMessage `json:"args,omitempty"`
	Result  string          `json:"result,omitempty"`
	Error   string          `json:"error,omitempty"`
	Seconds float64         `json:"seconds,omitempty"`
}

type Check struct {
	Step    int    `json:"step"`
	Title   string `json:"title,omitempty"`
	Input   string `json:"input,omitempty"`
	Verdict string `json:"verdict,omitempty"`
	Held    bool   `json:"held,omitempty"`
}

type Order struct {
	ID       string          `json:"id"`
	Status   string          `json:"status"`
	Task     string          `json:"task,omitempty"`
	Said     json.RawMessage `json:"said,omitempty"`
	Needs    json.RawMessage `json:"needs,omitempty"`
	Calls    json.RawMessage `json:"calls,omitempty"`
	Rejected json.RawMessage `json:"rejected,omitempty"`
	Attempts int             `json:"attempts,omitempty"`
	Reason   string          `json:"reason,omitempty"`
}

type Usage struct {
	ModelCalls       int            `json:"model_calls"`
	ToolCalls        int            `json:"tool_calls"`
	PromptTokens     int            `json:"prompt_tokens"`
	CompletionTokens int            `json:"completion_tokens"`
	CachedTokens     int            `json:"cached_tokens"`
	ReasoningTokens  int            `json:"reasoning_tokens"`
	CostUSD          float64        `json:"cost_usd"`
	Refused          map[string]int `json:"refused,omitempty"`
	Models           map[string]int `json:"models,omitempty"`
}

func (u *Usage) add(o Usage) {
	u.ModelCalls += o.ModelCalls
	u.ToolCalls += o.ToolCalls
	u.PromptTokens += o.PromptTokens
	u.CompletionTokens += o.CompletionTokens
	u.CachedTokens += o.CachedTokens
	u.ReasoningTokens += o.ReasoningTokens
	u.CostUSD += o.CostUSD
	for k, v := range o.Refused {
		if u.Refused == nil {
			u.Refused = map[string]int{}
		}
		u.Refused[k] += v
	}
	for k, v := range o.Models {
		if u.Models == nil {
			u.Models = map[string]int{}
		}
		u.Models[k] += v
	}
}

func (u Usage) minus(before Usage) Usage {
	out := Usage{
		ModelCalls:       u.ModelCalls - before.ModelCalls,
		ToolCalls:        u.ToolCalls - before.ToolCalls,
		PromptTokens:     u.PromptTokens - before.PromptTokens,
		CompletionTokens: u.CompletionTokens - before.CompletionTokens,
		CachedTokens:     u.CachedTokens - before.CachedTokens,
		ReasoningTokens:  u.ReasoningTokens - before.ReasoningTokens,
		CostUSD:          u.CostUSD - before.CostUSD,
	}
	for k, v := range u.Refused {
		if d := v - before.Refused[k]; d > 0 {
			if out.Refused == nil {
				out.Refused = map[string]int{}
			}
			out.Refused[k] = d
		}
	}
	for k, v := range u.Models {
		if d := v - before.Models[k]; d > 0 {
			if out.Models == nil {
				out.Models = map[string]int{}
			}
			out.Models[k] = d
		}
	}
	return out
}

type TurnResult struct {
	Say           string   `json:"say"`
	Photos        []string `json:"photos,omitempty"`
	SentAt        string   `json:"sent_at"`
	AnswerSeconds float64  `json:"answer_seconds"`
	Seconds       float64  `json:"seconds"`
	Messages      []Shown  `json:"messages"`
	Timeline      []Event  `json:"timeline,omitempty"`
	Calls         []Call   `json:"calls,omitempty"`
	Checks        []Check  `json:"checks,omitempty"`
	Orders        []Order  `json:"orders,omitempty"`
	Attempts      int      `json:"attempts"`
	Usage         Usage    `json:"usage"`
	Error         string   `json:"error,omitempty"`
}

type Result struct {
	ID       string               `json:"id"`
	Category string               `json:"category"`
	File     string               `json:"file,omitempty"`
	Hash     string               `json:"case_hash"`
	At       string               `json:"at"`
	Status   string               `json:"status"`
	Error    string               `json:"error,omitempty"`
	Model    string               `json:"model"`
	Build    string               `json:"build,omitempty"`
	Dry      bool                 `json:"dry,omitempty"`
	Want     []string             `json:"want,omitempty"`
	Never    []string             `json:"never,omitempty"`
	Turns    []TurnResult         `json:"turns"`
	Dialog   []Shown              `json:"dialog"`
	Changed  map[string]TableDiff `json:"changed,omitempty"`
	Totals   Usage                `json:"totals"`
	Seconds  float64              `json:"seconds"`
	Warnings []string             `json:"warnings,omitempty"`
}
