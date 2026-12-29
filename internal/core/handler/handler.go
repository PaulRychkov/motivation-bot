package handler

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"go.uber.org/zap"

	"github.com/PaulRychkov/motivation-bot/internal/core/logic"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

const maxIngestBytes = 4 << 20

type Service interface {
	EnsureProfile(ctx context.Context, chatID int64) (models.ChatProfile, bool, error)
	ProfileByChatID(ctx context.Context, chatID int64) (models.ChatProfile, error)
	UpdateProfile(ctx context.Context, chatID int64, patch map[string]any) (models.ChatProfile, error)
	Interventions(ctx context.Context, chatID int64, limit int) ([]models.Intervention, error)
	PendingInterventions(ctx context.Context, chatID int64) ([]models.Intervention, error)
	SetInterventionOutcome(ctx context.Context, id uuid.UUID, outcome string) error
	CreateAgentIntervention(ctx context.Context, in models.AgentInterventionRequest) (*models.Intervention, error)
	DialogHistory(ctx context.Context, chatID int64, limit int) ([]models.DialogMessage, error)
	AppendDialogMessage(ctx context.Context, chatID int64, in models.DialogAppend) (models.DialogMessage, error)
	Notes(ctx context.Context) ([]models.AgentNote, error)
	UpsertNote(ctx context.Context, key string, value json.RawMessage, expiresAt *time.Time) error
	EffectivenessStats(ctx context.Context, chatID int64) ([]models.KindStat, error)
	IngestPhoneUsage(ctx context.Context, raw []byte) (models.IngestResult, error)
	PhoneActivity(ctx context.Context, chatID int64) (models.PhoneActivity, error)
	PhoneLink(ctx context.Context, chatID int64, since string) (models.PhoneLink, error)
	PhoneTimeline(ctx context.Context, chatID int64, date string) (logic.PhoneTimeline, error)
	PhoneAppStatus(ctx context.Context, chatID int64) *logic.PhoneAppState
	DaySnapshot(ctx context.Context, chatID int64) (models.DaySnapshot, error)
	DayReport(ctx context.Context, chatID int64, date string) (logic.DayReportView, error)
	MarkEventStarted(ctx context.Context, chatID int64, in models.EventStartRequest) (models.EventRun, error)
	BotMessages(ctx context.Context, chatID int64) (models.BotMessages, error)
	Snooze(ctx context.Context, chatID int64, in models.SnoozeRequest) (models.Snooze, error)
	SetOnce(ctx context.Context, chatID int64, in models.OnceRequest) (models.OnceTimes, error)

	AgentStore
}

var allowedOutcomes = map[string]bool{
	models.OutcomeActivated:   true,
	models.OutcomePartial:     true,
	models.OutcomeIgnored:     true,
	models.OutcomeRefused:     true,
	models.OutcomeRescheduled: true,
}

var allowedRoles = map[string]bool{
	models.RoleUser:      true,
	models.RoleAssistant: true,
	models.RoleTool:      true,
}

type Handler struct {
	svc         Service
	log         *zap.Logger
	ingestToken string
}

func New(svc Service, log *zap.Logger, ingestToken string) *gin.Engine {
	gin.SetMode(gin.ReleaseMode)
	h := &Handler{svc: svc, log: log, ingestToken: ingestToken}
	r := gin.New()
	r.Use(gin.Recovery())

	r.GET("/healthz", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"status": "ok"})
	})

	api := r.Group("/api/v1")
	api.GET("/profiles/:chat_id", h.getProfile)
	api.PATCH("/profiles/:chat_id", h.patchProfile)
	api.GET("/interventions", h.listInterventions)

	in := r.Group("/internal/v1")
	in.POST("/profiles/ensure", h.ensureProfile)
	in.GET("/dialog/:chat_id", h.getDialog)
	in.POST("/dialog/:chat_id", h.postDialog)
	in.GET("/interventions/pending", h.pendingInterventions)
	in.POST("/interventions", h.createIntervention)
	in.POST("/interventions/:id/outcome", h.setOutcome)
	in.GET("/notes", h.listNotes)
	in.PUT("/notes/:key", h.putNote)
	in.GET("/stats/effectiveness", h.stats)
	in.GET("/phone/activity/:chat_id", h.phoneActivity)
	in.GET("/phone/link/:chat_id", h.phoneLink)
	in.GET("/phone/app/:chat_id", h.phoneAppStatus)
	in.GET("/day/:chat_id", h.daySnapshot)
	in.GET("/activity/:chat_id/phone", h.phoneTimeline)
	in.GET("/day-report/:chat_id", h.dayReport)
	in.POST("/events/:chat_id/start", h.markEventStarted)
	in.GET("/own-messages/:chat_id", h.botMessages)
	in.POST("/snooze/:chat_id", h.snooze)
	in.POST("/once/:chat_id", h.setOnce)
	h.agentRoutes(in)

	ingest := r.Group("/ingest/v1")
	ingest.POST("/phone-usage", h.ingestPhoneUsage)

	return r
}

func (h *Handler) ingestPhoneUsage(c *gin.Context) {
	if h.ingestToken != "" && !h.authorized(c) {
		errResp(c, http.StatusUnauthorized, "unauthorized", "неверный токен")
		return
	}
	raw, err := io.ReadAll(io.LimitReader(c.Request.Body, maxIngestBytes+1))
	if err != nil {
		errResp(c, http.StatusBadRequest, "bad_body", err.Error())
		return
	}
	if len(raw) > maxIngestBytes {
		errResp(c, http.StatusRequestEntityTooLarge, "too_large", "тело запроса больше 4 МБ")
		return
	}
	if len(raw) == 0 {
		errResp(c, http.StatusBadRequest, "empty_body", "пустое тело запроса")
		return
	}
	res, err := h.svc.IngestPhoneUsage(c.Request.Context(), raw)
	if err != nil {
		h.log.Warn("приём данных телефона", zap.Error(err))
		if errors.Is(err, models.ErrInvalid) {
			errResp(c, http.StatusBadRequest, "bad_event", err.Error())
			return
		}
		errResp(c, http.StatusServiceUnavailable, "unavailable", err.Error())
		return
	}
	if res.Status == models.IngestStored {
		c.JSON(http.StatusOK, res)
		return
	}
	c.JSON(http.StatusAccepted, gin.H{"status": "accepted"})
}

func (h *Handler) authorized(c *gin.Context) bool {
	header := strings.TrimSpace(c.GetHeader("Authorization"))
	if !strings.HasPrefix(header, "Bearer ") {
		return false
	}
	return strings.TrimSpace(strings.TrimPrefix(header, "Bearer ")) == h.ingestToken
}

func errResp(c *gin.Context, status int, code, message string) {
	c.JSON(status, gin.H{"error": gin.H{"code": code, "message": message}})
}

func (h *Handler) fail(c *gin.Context, err error) {
	if errors.Is(err, models.ErrNotFound) {
		errResp(c, http.StatusNotFound, "not_found", "объект не найден")
		return
	}
	h.log.Error("internal error", zap.Error(err))
	errResp(c, http.StatusInternalServerError, "internal", err.Error())
}

func chatIDParam(c *gin.Context) (int64, bool) {
	id, err := strconv.ParseInt(c.Param("chat_id"), 10, 64)
	if err != nil {
		errResp(c, http.StatusBadRequest, "bad_chat_id", "chat_id должен быть целым числом")
		return 0, false
	}
	return id, true
}

func chatIDQuery(c *gin.Context) (int64, bool) {
	raw := c.Query("chat_id")
	if raw == "" {
		return 0, true
	}
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		errResp(c, http.StatusBadRequest, "bad_chat_id", "chat_id должен быть целым числом")
		return 0, false
	}
	return id, true
}

func (h *Handler) getProfile(c *gin.Context) {
	chatID, ok := chatIDParam(c)
	if !ok {
		return
	}
	p, err := h.svc.ProfileByChatID(c.Request.Context(), chatID)
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, p)
}

func (h *Handler) patchProfile(c *gin.Context) {
	chatID, ok := chatIDParam(c)
	if !ok {
		return
	}
	var patch map[string]any
	if err := c.ShouldBindJSON(&patch); err != nil {
		errResp(c, http.StatusBadRequest, "bad_json", err.Error())
		return
	}
	p, err := h.svc.UpdateProfile(c.Request.Context(), chatID, patch)
	if err != nil {
		if errors.Is(err, models.ErrNotFound) {
			errResp(c, http.StatusNotFound, "not_found", "профиль не найден")
			return
		}
		errResp(c, http.StatusBadRequest, "bad_patch", err.Error())
		return
	}
	c.JSON(http.StatusOK, p)
}

func (h *Handler) ensureProfile(c *gin.Context) {
	var body struct {
		ChatID int64 `json:"chat_id"`
	}
	if err := c.ShouldBindJSON(&body); err != nil || body.ChatID == 0 {
		errResp(c, http.StatusBadRequest, "bad_json", "нужен chat_id")
		return
	}
	p, created, err := h.svc.EnsureProfile(c.Request.Context(), body.ChatID)
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, models.EnsureProfileResult{Profile: p, Created: created})
}

func (h *Handler) listInterventions(c *gin.Context) {
	chatID, ok := chatIDQuery(c)
	if !ok {
		return
	}
	limit, _ := strconv.Atoi(c.Query("limit"))
	out, err := h.svc.Interventions(c.Request.Context(), chatID, limit)
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"interventions": out})
}

func (h *Handler) pendingInterventions(c *gin.Context) {
	chatID, ok := chatIDQuery(c)
	if !ok {
		return
	}
	out, err := h.svc.PendingInterventions(c.Request.Context(), chatID)
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"interventions": out})
}

func (h *Handler) createIntervention(c *gin.Context) {
	var in models.AgentInterventionRequest
	if err := c.ShouldBindJSON(&in); err != nil {
		errResp(c, http.StatusBadRequest, "bad_json", err.Error())
		return
	}
	if in.ChatID == 0 {
		errResp(c, http.StatusBadRequest, "bad_chat_id", "нужен chat_id")
		return
	}
	iv, err := h.svc.CreateAgentIntervention(c.Request.Context(), in)
	if err != nil {
		if errors.Is(err, models.ErrNotFound) {
			errResp(c, http.StatusNotFound, "not_found", "профиль не найден")
			return
		}
		errResp(c, http.StatusBadRequest, "bad_intervention", err.Error())
		return
	}
	if iv == nil {
		c.JSON(http.StatusOK, models.AgentInterventionResult{Status: "suppressed"})
		return
	}
	c.JSON(http.StatusCreated, models.AgentInterventionResult{Status: "created", Intervention: iv})
}

func (h *Handler) setOutcome(c *gin.Context) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		errResp(c, http.StatusBadRequest, "bad_id", "id должен быть UUID")
		return
	}
	var body struct {
		Outcome string `json:"outcome"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		errResp(c, http.StatusBadRequest, "bad_json", err.Error())
		return
	}
	if !allowedOutcomes[body.Outcome] {
		errResp(c, http.StatusBadRequest, "bad_outcome", "недопустимый outcome: "+body.Outcome)
		return
	}
	if err := h.svc.SetInterventionOutcome(c.Request.Context(), id, body.Outcome); err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": "ok"})
}

func (h *Handler) getDialog(c *gin.Context) {
	chatID, ok := chatIDParam(c)
	if !ok {
		return
	}
	limit, _ := strconv.Atoi(c.Query("limit"))
	msgs, err := h.svc.DialogHistory(c.Request.Context(), chatID, limit)
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"messages": msgs})
}

func (h *Handler) postDialog(c *gin.Context) {
	chatID, ok := chatIDParam(c)
	if !ok {
		return
	}
	var in models.DialogAppend
	if err := c.ShouldBindJSON(&in); err != nil {
		errResp(c, http.StatusBadRequest, "bad_json", err.Error())
		return
	}
	if !allowedRoles[in.Role] {
		errResp(c, http.StatusBadRequest, "bad_role", "недопустимая роль: "+in.Role)
		return
	}
	if in.Content == nil && len(in.ToolCalls) == 0 {
		errResp(c, http.StatusBadRequest, "empty_message", "нужен content или tool_calls")
		return
	}
	if (in.Role == models.RoleTool) != (in.ToolCallID != nil) {
		errResp(c, http.StatusBadRequest, "bad_tool_call_id", "tool_call_id обязателен для role=tool и запрещён иначе")
		return
	}
	if len(in.ToolCalls) > 0 && in.Role != models.RoleAssistant {
		errResp(c, http.StatusBadRequest, "bad_tool_calls", "tool_calls допустимы только у assistant")
		return
	}
	msg, err := h.svc.AppendDialogMessage(c.Request.Context(), chatID, in)
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusCreated, msg)
}

func (h *Handler) listNotes(c *gin.Context) {
	notes, err := h.svc.Notes(c.Request.Context())
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"notes": notes})
}

func (h *Handler) putNote(c *gin.Context) {
	key := c.Param("key")
	var body models.NoteUpsert
	if err := c.ShouldBindJSON(&body); err != nil {
		errResp(c, http.StatusBadRequest, "bad_json", err.Error())
		return
	}
	if len(body.Value) == 0 {
		errResp(c, http.StatusBadRequest, "empty_value", "нужно поле value")
		return
	}
	if err := h.svc.UpsertNote(c.Request.Context(), key, body.Value, body.ExpiresAt); err != nil {
		errResp(c, http.StatusBadRequest, "bad_note", err.Error())
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": "ok"})
}

func (h *Handler) phoneActivity(c *gin.Context) {
	chatID, ok := chatIDParam(c)
	if !ok {
		return
	}
	activity, err := h.svc.PhoneActivity(c.Request.Context(), chatID)
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, activity)
}

func (h *Handler) phoneLink(c *gin.Context) {
	chatID, ok := chatIDParam(c)
	if !ok {
		return
	}
	link, err := h.svc.PhoneLink(c.Request.Context(), chatID, c.Query("since"))
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, link)
}

func (h *Handler) phoneAppStatus(c *gin.Context) {
	chatID, ok := chatIDParam(c)
	if !ok {
		return
	}
	st := h.svc.PhoneAppStatus(c.Request.Context(), chatID)
	if st == nil {
		errResp(c, http.StatusNotFound, "not_found", "приложение телефона ещё не присылало сигнал")
		return
	}
	c.JSON(http.StatusOK, st)
}

func (h *Handler) botMessages(c *gin.Context) {
	chatID, ok := chatIDParam(c)
	if !ok {
		return
	}
	list, err := h.svc.BotMessages(c.Request.Context(), chatID)
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, list)
}

func (h *Handler) snooze(c *gin.Context) {
	chatID, ok := chatIDParam(c)
	if !ok {
		return
	}
	var in models.SnoozeRequest
	if err := c.ShouldBindJSON(&in); err != nil {
		errResp(c, http.StatusBadRequest, "bad_json", err.Error())
		return
	}
	snooze, err := h.svc.Snooze(c.Request.Context(), chatID, in)
	if err != nil {
		if errors.Is(err, models.ErrInvalid) {
			errResp(c, http.StatusBadRequest, "bad_snooze", err.Error())
			return
		}
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, snooze)
}

func (h *Handler) setOnce(c *gin.Context) {
	chatID, ok := chatIDParam(c)
	if !ok {
		return
	}
	var in models.OnceRequest
	if err := c.ShouldBindJSON(&in); err != nil {
		errResp(c, http.StatusBadRequest, "bad_json", err.Error())
		return
	}
	times, err := h.svc.SetOnce(c.Request.Context(), chatID, in)
	if err != nil {
		if errors.Is(err, models.ErrInvalid) {
			errResp(c, http.StatusBadRequest, "bad_once", err.Error())
			return
		}
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, times)
}

func dateQuery(c *gin.Context) (string, bool) {
	date := c.Query("date")
	if date == "" {
		return "", true
	}
	if _, err := time.Parse("2006-01-02", date); err != nil {
		errResp(c, http.StatusBadRequest, "bad_date", "date должна быть в формате YYYY-MM-DD")
		return "", false
	}
	return date, true
}

func (h *Handler) phoneTimeline(c *gin.Context) {
	chatID, ok := chatIDParam(c)
	if !ok {
		return
	}
	date, ok := dateQuery(c)
	if !ok {
		return
	}
	timeline, err := h.svc.PhoneTimeline(c.Request.Context(), chatID, date)
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, timeline)
}

func (h *Handler) dayReport(c *gin.Context) {
	chatID, ok := chatIDParam(c)
	if !ok {
		return
	}
	date, ok := dateQuery(c)
	if !ok {
		return
	}
	view, err := h.svc.DayReport(c.Request.Context(), chatID, date)
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, view)
}

func (h *Handler) markEventStarted(c *gin.Context) {
	chatID, ok := chatIDParam(c)
	if !ok {
		return
	}
	var in models.EventStartRequest
	if err := c.ShouldBindJSON(&in); err != nil {
		errResp(c, http.StatusBadRequest, "bad_json", err.Error())
		return
	}
	run, err := h.svc.MarkEventStarted(c.Request.Context(), chatID, in)
	if err != nil {
		if errors.Is(err, models.ErrInvalid) {
			errResp(c, http.StatusBadRequest, "bad_event", err.Error())
			return
		}
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, run)
}

func (h *Handler) daySnapshot(c *gin.Context) {
	chatID, ok := chatIDParam(c)
	if !ok {
		return
	}
	snap, err := h.svc.DaySnapshot(c.Request.Context(), chatID)
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, snap)
}

func (h *Handler) stats(c *gin.Context) {
	chatID, ok := chatIDQuery(c)
	if !ok {
		return
	}
	stats, err := h.svc.EffectivenessStats(c.Request.Context(), chatID)
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"stats": stats})
}
