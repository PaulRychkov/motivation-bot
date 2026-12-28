package config

import (
	"bufio"
	"fmt"
	"net/url"
	"os"
	"strings"

	"github.com/spf13/viper"
)

type Config struct {
	HTTPPort          int
	DBHost            string
	DBPort            int
	DBUser            string
	DBPassword        string
	DBName            string
	DBSSLMode         string
	KafkaBrokers      []string
	TelegramToken     string
	OpenRouterAPIKey  string
	OpenRouterBaseURL string
	LLMModel          string
	LLMVisionModel    string
	LLMFallbackModel  string
	LLMCheckModel     string
	LLMHelperModel    string
	HelperMaxSteps    int
	HelperTimeoutSec  int
	HelperMaxTokens   int
	HelperTokenBudget int
	HelperCalls       int
	LLMTimeoutSec     int
	LLMMaxTokens      int
	// LLMReasoningEffort is sent as the gateway's reasoning.effort when set (BOT_LLM_REASONING_EFFORT).
	LLMReasoningEffort string
	ReactMaxIter       int
	CoreURL            string
	TasksURL           string
	PomodoroURL        string
	PomodoroReportURL  string
	PomodoroReportKey  string
	StudyURL           string
	StudyToken         string
	TasksMCPURL        string
	PomodoroMCPURL     string
	PromptDir          string
	MigrationsDir      string
	DefaultTimezone    string
	DispatchPeriodSec  int
	WindowWorkerSec    int
	DeadlinePollSec    int
	SchedulerSec       int
	OutboxRelaySec     int

	DBDriver               string
	DBPath                 string
	PhoneIngestToken       string
	DistractionMinutes     int
	DistractionCooldownMin int
	PhoneDailyDistractMin  int
	PhoneRecentWindowMin   int
	PhoneRecentDistractMin int
	PhoneRecentCooldownMin int
	PhoneNowDistractMin    int
	PhoneEffectCheckMin    int
	PhoneEffectWorkedMin   int
	PhoneRestStartMin      int
	PhoneRestEndMin        int

	ProactivePollSec        int
	MeetingLeadMin          int
	MeetingSilenceMin       int
	WorkNudgeCooldownMin    int
	WorkNudgePomodoroGapMin int
	WorkNudgePhoneMin       int
	StallGapMin             int
	StallCooldownMin        int
	LaptopRestNudgeMin      int
	SelfReviewMin           int
	LaptopRestCooldownMin   int
	MeetingMaxDurMin        int
	EventStartRepeatMin     int
	EventStartMaxAsks       int
	EventWorkoutGraceMin    int

	DayReportEnabled          bool
	DayReportMin              int
	DayReportTargetMin        int
	PhoneOpenIntervalMin      int
	PhoneAppSilentMin         int
	DeviceEventsRetentionDays int

	ChatPort   int
	ChatToken  string
	ChatChatID int64
}

func Load() Config {
	loadDotEnv(".env")

	v := viper.New()
	v.SetEnvPrefix("BOT")
	v.AutomaticEnv()

	v.SetDefault("HTTP_PORT", 8083)
	v.SetDefault("DB_DRIVER", "postgres")
	v.SetDefault("DB_PATH", "bot.db")
	v.SetDefault("DB_HOST", "localhost")
	v.SetDefault("DB_PORT", 5435)
	v.SetDefault("DB_USER", "bot")
	v.SetDefault("DB_PASSWORD", "bot")
	v.SetDefault("DB_NAME", "bot")
	v.SetDefault("DB_SSLMODE", "disable")
	v.SetDefault("KAFKA_BROKERS", "localhost:9094")
	v.SetDefault("OPENROUTER_BASE_URL", "https://ai-gateway.vercel.sh/v1")
	v.SetDefault("LLM_MODEL", "zai/glm-5.3")
	v.SetDefault("LLM_VISION_MODEL", "zai/glm-5.3-flash")
	v.SetDefault("LLM_FALLBACK_MODEL", "")
	v.SetDefault("LLM_CHECK_MODEL", "")
	v.SetDefault("LLM_HELPER_MODEL", "zai/glm-5.3-flash")
	v.SetDefault("HELPER_MAX_STEPS", 4)
	v.SetDefault("HELPER_TIMEOUT_SECONDS", 75)
	v.SetDefault("HELPER_MAX_TOKENS", 4096)
	v.SetDefault("HELPER_TOKEN_BUDGET", 40000)
	v.SetDefault("HELPER_CALLS", 3)
	v.SetDefault("LLM_TIMEOUT_SECONDS", 90)
	v.SetDefault("LLM_MAX_TOKENS", 8192)
	v.SetDefault("LLM_REASONING_EFFORT", "high")
	v.SetDefault("REACT_MAX_ITERATIONS", 8)
	v.SetDefault("CORE_URL", "http://localhost:8083")
	v.SetDefault("TASKS_URL", "http://localhost:8081")
	v.SetDefault("POMODORO_URL", "http://localhost:8082")
	v.SetDefault("TASKS_MCP_URL", "http://localhost:8081/mcp")
	v.SetDefault("POMODORO_MCP_URL", "http://localhost:8082/mcp")
	v.SetDefault("PROMPT_DIR", "prompts")
	v.SetDefault("MIGRATIONS_DIR", "migrations")
	v.SetDefault("DEFAULT_TIMEZONE", "Europe/Moscow")
	v.SetDefault("DISPATCH_PERIOD_SECONDS", 5)
	v.SetDefault("WINDOW_WORKER_SECONDS", 300)
	v.SetDefault("DEADLINE_POLL_SECONDS", 900)
	v.SetDefault("SCHEDULER_SECONDS", 60)
	v.SetDefault("OUTBOX_RELAY_SECONDS", 5)
	v.SetDefault("DISTRACTION_MINUTES", 15)
	v.SetDefault("DISTRACTION_COOLDOWN_MINUTES", 60)
	v.SetDefault("PHONE_DAILY_DISTRACT_MINUTES", 90)
	v.SetDefault("PHONE_RECENT_WINDOW_MINUTES", 120)
	v.SetDefault("PHONE_RECENT_DISTRACT_MINUTES", 90)
	v.SetDefault("PHONE_RECENT_COOLDOWN_MINUTES", 240)
	v.SetDefault("PHONE_NOW_DISTRACT_MINUTES", 2)
	v.SetDefault("PHONE_EFFECT_CHECK_MINUTES", 30)
	v.SetDefault("PHONE_EFFECT_WORKED_MINUTES", 8)
	v.SetDefault("PHONE_REST_START_MINUTES", 1200)
	v.SetDefault("PHONE_REST_END_MINUTES", 300)
	v.SetDefault("PROACTIVE_POLL_SECONDS", 120)
	v.SetDefault("MEETING_SILENCE_MINUTES", 7)
	v.SetDefault("MEETING_LEAD_MINUTES", 15)
	v.SetDefault("WORK_NUDGE_COOLDOWN_MINUTES", 240)
	v.SetDefault("WORK_NUDGE_POMODORO_GAP_MINUTES", 90)
	v.SetDefault("WORK_NUDGE_PHONE_MINUTES", 45)
	v.SetDefault("STALL_GAP_MINUTES", 120)
	v.SetDefault("STALL_COOLDOWN_MINUTES", 240)
	v.SetDefault("LAPTOP_REST_NUDGE_MINUTES", 90)
	v.SetDefault("SELF_REVIEW_MINUTES", 60)
	v.SetDefault("LAPTOP_REST_COOLDOWN_MINUTES", 240)
	v.SetDefault("MEETING_MAX_DURATION_MINUTES", 240)
	v.SetDefault("EVENT_START_REPEAT_MINUTES", 10)
	v.SetDefault("EVENT_START_MAX_ASKS", 6)
	v.SetDefault("EVENT_WORKOUT_GRACE_MINUTES", 30)
	v.SetDefault("DAY_REPORT_ENABLED", true)
	v.SetDefault("DAY_REPORT_MINUTES", 1320)
	v.SetDefault("DAY_REPORT_TARGET_MINUTES", 360)
	v.SetDefault("PHONE_OPEN_INTERVAL_MINUTES", 15)
	v.SetDefault("PHONE_APP_SILENT_MINUTES", 60)
	v.SetDefault("DEVICE_EVENTS_RETENTION_DAYS", 90)
	v.SetDefault("CHAT_PORT", 8084)
	v.SetDefault("CHAT_TOKEN", "")
	v.SetDefault("CHAT_CHAT_ID", 0)

	return Config{
		HTTPPort:           v.GetInt("HTTP_PORT"),
		DBHost:             v.GetString("DB_HOST"),
		DBPort:             v.GetInt("DB_PORT"),
		DBUser:             v.GetString("DB_USER"),
		DBPassword:         v.GetString("DB_PASSWORD"),
		DBName:             v.GetString("DB_NAME"),
		DBSSLMode:          v.GetString("DB_SSLMODE"),
		KafkaBrokers:       splitCSV(v.GetString("KAFKA_BROKERS")),
		TelegramToken:      strings.TrimSpace(os.Getenv("TELEGRAM_BOT_TOKEN")),
		OpenRouterAPIKey:   strings.TrimSpace(os.Getenv("OPENROUTER_API_KEY")),
		OpenRouterBaseURL:  strings.TrimRight(v.GetString("OPENROUTER_BASE_URL"), "/"),
		LLMModel:           v.GetString("LLM_MODEL"),
		LLMVisionModel:     v.GetString("LLM_VISION_MODEL"),
		LLMFallbackModel:   v.GetString("LLM_FALLBACK_MODEL"),
		LLMCheckModel:      v.GetString("LLM_CHECK_MODEL"),
		LLMHelperModel:     strings.TrimSpace(v.GetString("LLM_HELPER_MODEL")),
		HelperMaxSteps:     v.GetInt("HELPER_MAX_STEPS"),
		HelperTimeoutSec:   v.GetInt("HELPER_TIMEOUT_SECONDS"),
		HelperMaxTokens:    v.GetInt("HELPER_MAX_TOKENS"),
		HelperTokenBudget:  v.GetInt("HELPER_TOKEN_BUDGET"),
		HelperCalls:        v.GetInt("HELPER_CALLS"),
		LLMTimeoutSec:      v.GetInt("LLM_TIMEOUT_SECONDS"),
		LLMMaxTokens:       v.GetInt("LLM_MAX_TOKENS"),
		LLMReasoningEffort: strings.TrimSpace(v.GetString("LLM_REASONING_EFFORT")),
		ReactMaxIter:       v.GetInt("REACT_MAX_ITERATIONS"),
		CoreURL:            strings.TrimRight(v.GetString("CORE_URL"), "/"),
		TasksURL:           strings.TrimRight(v.GetString("TASKS_URL"), "/"),
		PomodoroURL:        strings.TrimRight(v.GetString("POMODORO_URL"), "/"),
		PomodoroReportURL:  strings.TrimRight(firstNonEmpty(v.GetString("POMODORO_REPORT_URL"), v.GetString("POMODORO_URL")), "/"),
		PomodoroReportKey:  strings.TrimSpace(v.GetString("POMODORO_REPORT_TOKEN")),
		StudyURL:           strings.TrimRight(strings.TrimSpace(v.GetString("STUDY_URL")), "/"),
		StudyToken:         strings.TrimSpace(v.GetString("STUDY_TOKEN")),
		TasksMCPURL:        v.GetString("TASKS_MCP_URL"),
		PomodoroMCPURL:     v.GetString("POMODORO_MCP_URL"),
		PromptDir:          v.GetString("PROMPT_DIR"),
		MigrationsDir:      v.GetString("MIGRATIONS_DIR"),
		DefaultTimezone:    v.GetString("DEFAULT_TIMEZONE"),
		DispatchPeriodSec:  v.GetInt("DISPATCH_PERIOD_SECONDS"),
		WindowWorkerSec:    v.GetInt("WINDOW_WORKER_SECONDS"),
		DeadlinePollSec:    v.GetInt("DEADLINE_POLL_SECONDS"),
		SchedulerSec:       v.GetInt("SCHEDULER_SECONDS"),
		OutboxRelaySec:     v.GetInt("OUTBOX_RELAY_SECONDS"),

		DBDriver:               v.GetString("DB_DRIVER"),
		DBPath:                 v.GetString("DB_PATH"),
		PhoneIngestToken:       strings.TrimSpace(v.GetString("PHONE_INGEST_TOKEN")),
		DistractionMinutes:     v.GetInt("DISTRACTION_MINUTES"),
		DistractionCooldownMin: v.GetInt("DISTRACTION_COOLDOWN_MINUTES"),
		PhoneDailyDistractMin:  v.GetInt("PHONE_DAILY_DISTRACT_MINUTES"),
		PhoneRecentWindowMin:   v.GetInt("PHONE_RECENT_WINDOW_MINUTES"),
		PhoneRecentDistractMin: v.GetInt("PHONE_RECENT_DISTRACT_MINUTES"),
		PhoneRecentCooldownMin: v.GetInt("PHONE_RECENT_COOLDOWN_MINUTES"),
		PhoneNowDistractMin:    v.GetInt("PHONE_NOW_DISTRACT_MINUTES"),
		PhoneEffectCheckMin:    v.GetInt("PHONE_EFFECT_CHECK_MINUTES"),
		PhoneEffectWorkedMin:   v.GetInt("PHONE_EFFECT_WORKED_MINUTES"),
		PhoneRestStartMin:      v.GetInt("PHONE_REST_START_MINUTES"),
		PhoneRestEndMin:        v.GetInt("PHONE_REST_END_MINUTES"),

		ProactivePollSec:        v.GetInt("PROACTIVE_POLL_SECONDS"),
		MeetingLeadMin:          v.GetInt("MEETING_LEAD_MINUTES"),
		MeetingSilenceMin:       v.GetInt("MEETING_SILENCE_MINUTES"),
		WorkNudgeCooldownMin:    v.GetInt("WORK_NUDGE_COOLDOWN_MINUTES"),
		WorkNudgePomodoroGapMin: v.GetInt("WORK_NUDGE_POMODORO_GAP_MINUTES"),
		WorkNudgePhoneMin:       v.GetInt("WORK_NUDGE_PHONE_MINUTES"),
		StallGapMin:             v.GetInt("STALL_GAP_MINUTES"),
		StallCooldownMin:        v.GetInt("STALL_COOLDOWN_MINUTES"),
		LaptopRestNudgeMin:      v.GetInt("LAPTOP_REST_NUDGE_MINUTES"),
		SelfReviewMin:           v.GetInt("SELF_REVIEW_MINUTES"),
		LaptopRestCooldownMin:   v.GetInt("LAPTOP_REST_COOLDOWN_MINUTES"),
		MeetingMaxDurMin:        v.GetInt("MEETING_MAX_DURATION_MINUTES"),
		EventStartRepeatMin:     v.GetInt("EVENT_START_REPEAT_MINUTES"),
		EventStartMaxAsks:       v.GetInt("EVENT_START_MAX_ASKS"),
		EventWorkoutGraceMin:    v.GetInt("EVENT_WORKOUT_GRACE_MINUTES"),

		DayReportEnabled:          v.GetBool("DAY_REPORT_ENABLED"),
		DayReportMin:              v.GetInt("DAY_REPORT_MINUTES"),
		DayReportTargetMin:        v.GetInt("DAY_REPORT_TARGET_MINUTES"),
		PhoneOpenIntervalMin:      v.GetInt("PHONE_OPEN_INTERVAL_MINUTES"),
		PhoneAppSilentMin:         v.GetInt("PHONE_APP_SILENT_MINUTES"),
		DeviceEventsRetentionDays: v.GetInt("DEVICE_EVENTS_RETENTION_DAYS"),

		ChatPort:   v.GetInt("CHAT_PORT"),
		ChatToken:  strings.TrimSpace(v.GetString("CHAT_TOKEN")),
		ChatChatID: v.GetInt64("CHAT_CHAT_ID"),
	}
}

func (c Config) DSN() string {
	return fmt.Sprintf("host=%s port=%d user=%s password=%s dbname=%s sslmode=%s",
		c.DBHost, c.DBPort, c.DBUser, c.DBPassword, c.DBName, c.DBSSLMode)
}

func (c Config) MigrateURL() string {
	return fmt.Sprintf("pgx5://%s:%s@%s:%d/%s?sslmode=%s",
		url.QueryEscape(c.DBUser), url.QueryEscape(c.DBPassword), c.DBHost, c.DBPort, c.DBName, c.DBSSLMode)
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

func splitCSV(s string) []string {
	parts := strings.Split(s, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if t := strings.TrimSpace(p); t != "" {
			out = append(out, t)
		}
	}
	return out
}

func loadDotEnv(path string) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()

	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		eq := strings.IndexByte(line, '=')
		if eq < 0 {
			continue
		}
		key := strings.TrimSpace(line[:eq])
		val := strings.Trim(strings.TrimSpace(line[eq+1:]), `"'`)
		if key == "" {
			continue
		}
		if _, exists := os.LookupEnv(key); !exists {
			_ = os.Setenv(key, val)
		}
	}
}

func (c *Config) DialogModels() []string {
	if c.LLMFallbackModel == "" {
		return nil
	}
	return []string{c.LLMModel, c.LLMFallbackModel}
}
