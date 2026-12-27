package handler

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

const maxAttachmentBytes = 50 << 20

type AgentStore interface {
	StartRun(ctx context.Context, run models.AgentRun) (models.AgentRun, error)
	AddStep(ctx context.Context, runID uuid.UUID, step models.AgentStep) (models.AgentStep, error)
	FinishRun(ctx context.Context, runID uuid.UUID, in models.RunFinish) (models.AgentRun, error)
	Runs(ctx context.Context, q models.RunQuery) ([]models.AgentRun, error)
	Run(ctx context.Context, chatID int64, id uuid.UUID) (models.AgentRun, error)
	ThreadList(ctx context.Context, chatID int64) ([]models.ThreadSummary, error)
	Usage(ctx context.Context, chatID int64) (models.UsageSummary, error)
	SendMessage(ctx context.Context, chatID int64, channel string, in models.OutgoingMessage) (models.DialogMessage, error)
	EditMessage(ctx context.Context, chatID int64, ref, text string) (models.DialogMessage, error)
	DeleteMessage(ctx context.Context, chatID int64, ref string) (models.DialogMessage, error)
	SearchDialog(ctx context.Context, chatID int64, q models.DialogQuery) ([]models.DialogMessage, error)
	SaveAttachment(ctx context.Context, in models.Attachment) (models.Attachment, error)
	OpenAttachment(ctx context.Context, id uuid.UUID) (models.StoredFile, error)
	AttachmentThumb(ctx context.Context, id uuid.UUID) (models.Attachment, error)
	Journal(ctx context.Context, chatID int64, q models.JournalQuery) (models.Journal, error)
	OpenForm(ctx context.Context, chatID int64, channel string, in models.FormOpening) (models.FormCard, error)
	PressForm(ctx context.Context, chatID int64, id uuid.UUID, act, channel string) (models.FormCard, error)
	FormByID(ctx context.Context, chatID int64, id uuid.UUID) (models.FormCard, error)
	ReviseMeal(ctx context.Context, chatID int64, in models.MealRevise) (models.MealRevision, error)
	DraftMeal(ctx context.Context, chatID int64, in models.FormOpening) (models.MealDraft, error)
	OpenEstimate(ctx context.Context, chatID int64, record string) (models.OpenEstimate, bool, error)
	SaveWorkout(ctx context.Context, chatID int64, in models.WorkoutTold) (models.WorkoutSaved, error)
	MoveWorkout(ctx context.Context, chatID int64, in models.WorkoutMove) (models.WorkoutSaved, error)
	LatestOrder(ctx context.Context, chatID int64) (models.Order, bool, error)
	RecentOrders(ctx context.Context, chatID int64, limit int) ([]models.Order, error)
	GetOrder(ctx context.Context, chatID int64, id uuid.UUID) (models.Order, error)
	SaveOrder(ctx context.Context, chatID int64, in models.Order) (models.Order, error)
	BrandFood(ctx context.Context, key string) (models.BrandFood, bool, error)
	SaveBrandFood(ctx context.Context, in models.BrandFood) (models.BrandFood, error)
}

func (h *Handler) agentRoutes(in *gin.RouterGroup) {
	in.POST("/runs", h.startRun)
	in.POST("/runs/:id/steps", h.addStep)
	in.POST("/runs/:id/finish", h.finishRun)
	in.GET("/runs/:chat_id", h.listRuns)
	in.GET("/runs/:chat_id/:id", h.run)
	in.GET("/threads/:chat_id", h.threads)
	in.GET("/usage/:chat_id", h.usage)
	in.GET("/messages/:chat_id", h.searchMessages)
	in.POST("/messages/:chat_id", h.sendMessage)
	in.PATCH("/messages/:chat_id/:ref", h.editMessage)
	in.DELETE("/messages/:chat_id/:ref", h.deleteMessage)
	in.POST("/attachments/:chat_id", h.saveAttachment)
	in.GET("/attachments/:id", h.attachment)
	in.GET("/journal/:chat_id", h.journal)
	in.POST("/forms/:chat_id", h.openForm)
	in.GET("/forms/:chat_id/:id", h.form)
	in.POST("/forms/:chat_id/:id/press", h.pressForm)
	in.POST("/meals/:chat_id/revise", h.reviseMeal)
	in.POST("/meals/:chat_id/draft", h.draftMeal)
	in.GET("/estimates/:chat_id/open", h.openEstimate)
	in.POST("/workouts/:chat_id", h.saveWorkout)
	in.POST("/workouts/:chat_id/move", h.moveWorkout)
	in.GET("/orders/:chat_id/latest", h.latestOrder)
	in.GET("/orders/:chat_id/recent", h.recentOrders)
	in.GET("/orders/:chat_id/:id", h.order)
	in.PUT("/orders/:chat_id", h.saveOrder)
	in.GET("/brands", h.brandFood)
	in.PUT("/brands", h.saveBrandFood)
}

func (h *Handler) answer(c *gin.Context, status int, body any, err error) {
	switch {
	case err == nil:
		c.JSON(status, body)
	case errors.Is(err, models.ErrInvalid):
		errResp(c, http.StatusBadRequest, "invalid", err.Error())
	default:
		h.fail(c, err)
	}
}

func idParam(c *gin.Context) (uuid.UUID, bool) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		errResp(c, http.StatusBadRequest, "bad_id", "id должен быть UUID")
		return uuid.Nil, false
	}
	return id, true
}

func body[T any](c *gin.Context) (T, bool) {
	var in T
	if err := c.ShouldBindJSON(&in); err != nil {
		errResp(c, http.StatusBadRequest, "bad_json", err.Error())
		return in, false
	}
	return in, true
}

func momentQuery(c *gin.Context, name string) (time.Time, bool) {
	raw := c.Query(name)
	if raw == "" {
		return time.Time{}, true
	}
	at, err := time.Parse(time.RFC3339Nano, raw)
	if err != nil {
		errResp(c, http.StatusBadRequest, "bad_time", name+" должно быть в формате RFC3339")
		return time.Time{}, false
	}
	return at, true
}

func (h *Handler) startRun(c *gin.Context) {
	in, ok := body[models.AgentRun](c)
	if !ok {
		return
	}
	run, err := h.svc.StartRun(c.Request.Context(), in)
	h.answer(c, http.StatusCreated, run, err)
}

func (h *Handler) addStep(c *gin.Context) {
	id, ok := idParam(c)
	if !ok {
		return
	}
	in, ok := body[models.AgentStep](c)
	if !ok {
		return
	}
	step, err := h.svc.AddStep(c.Request.Context(), id, in)
	h.answer(c, http.StatusCreated, step, err)
}

func (h *Handler) finishRun(c *gin.Context) {
	id, ok := idParam(c)
	if !ok {
		return
	}
	in, ok := body[models.RunFinish](c)
	if !ok {
		return
	}
	run, err := h.svc.FinishRun(c.Request.Context(), id, in)
	h.answer(c, http.StatusOK, run, err)
}

func (h *Handler) listRuns(c *gin.Context) {
	chatID, ok := chatIDParam(c)
	if !ok {
		return
	}
	before, ok := momentQuery(c, "before")
	if !ok {
		return
	}
	limit, _ := strconv.Atoi(c.Query("limit"))
	runs, err := h.svc.Runs(c.Request.Context(), models.RunQuery{ChatID: chatID, Thread: c.Query("thread"), Before: before, Limit: limit})
	h.answer(c, http.StatusOK, gin.H{"runs": runs}, err)
}

func (h *Handler) run(c *gin.Context) {
	chatID, ok := chatIDParam(c)
	if !ok {
		return
	}
	id, ok := idParam(c)
	if !ok {
		return
	}
	run, err := h.svc.Run(c.Request.Context(), chatID, id)
	h.answer(c, http.StatusOK, run, err)
}

func (h *Handler) threads(c *gin.Context) {
	chatID, ok := chatIDParam(c)
	if !ok {
		return
	}
	threads, err := h.svc.ThreadList(c.Request.Context(), chatID)
	h.answer(c, http.StatusOK, gin.H{"threads": threads}, err)
}

func (h *Handler) usage(c *gin.Context) {
	chatID, ok := chatIDParam(c)
	if !ok {
		return
	}
	usage, err := h.svc.Usage(c.Request.Context(), chatID)
	h.answer(c, http.StatusOK, usage, err)
}

func (h *Handler) searchMessages(c *gin.Context) {
	chatID, ok := chatIDParam(c)
	if !ok {
		return
	}
	q := models.DialogQuery{Text: c.Query("text")}
	for name, at := range map[string]*time.Time{"from": &q.From, "to": &q.To, "before": &q.Before} {
		if *at, ok = momentQuery(c, name); !ok {
			return
		}
	}
	q.Limit, _ = strconv.Atoi(c.Query("limit"))
	msgs, err := h.svc.SearchDialog(c.Request.Context(), chatID, q)
	h.answer(c, http.StatusOK, gin.H{"messages": msgs}, err)
}

func (h *Handler) sendMessage(c *gin.Context) {
	chatID, ok := chatIDParam(c)
	if !ok {
		return
	}
	in, ok := body[models.OutgoingMessage](c)
	if !ok {
		return
	}
	msg, err := h.svc.SendMessage(c.Request.Context(), chatID, c.Query("channel"), in)
	h.answer(c, http.StatusCreated, msg, err)
}

func (h *Handler) editMessage(c *gin.Context) {
	chatID, ok := chatIDParam(c)
	if !ok {
		return
	}
	in, ok := body[struct {
		Text string `json:"text"`
	}](c)
	if !ok {
		return
	}
	msg, err := h.svc.EditMessage(c.Request.Context(), chatID, c.Param("ref"), in.Text)
	h.answer(c, http.StatusOK, msg, err)
}

func (h *Handler) deleteMessage(c *gin.Context) {
	chatID, ok := chatIDParam(c)
	if !ok {
		return
	}
	msg, err := h.svc.DeleteMessage(c.Request.Context(), chatID, c.Param("ref"))
	h.answer(c, http.StatusOK, msg, err)
}

func (h *Handler) draftMeal(c *gin.Context) {
	chatID, ok := chatIDParam(c)
	if !ok {
		return
	}
	in, ok := body[models.FormOpening](c)
	if !ok {
		return
	}
	draft, err := h.svc.DraftMeal(c.Request.Context(), chatID, in)
	h.answer(c, http.StatusOK, draft, err)
}

func (h *Handler) saveWorkout(c *gin.Context) {
	chatID, ok := chatIDParam(c)
	if !ok {
		return
	}
	in, ok := body[models.WorkoutTold](c)
	if !ok {
		return
	}
	saved, err := h.svc.SaveWorkout(c.Request.Context(), chatID, in)
	h.answer(c, http.StatusOK, saved, err)
}

func (h *Handler) moveWorkout(c *gin.Context) {
	chatID, ok := chatIDParam(c)
	if !ok {
		return
	}
	in, ok := body[models.WorkoutMove](c)
	if !ok {
		return
	}
	saved, err := h.svc.MoveWorkout(c.Request.Context(), chatID, in)
	h.answer(c, http.StatusOK, saved, err)
}

func (h *Handler) openForm(c *gin.Context) {
	chatID, ok := chatIDParam(c)
	if !ok {
		return
	}
	in, ok := body[models.FormOpening](c)
	if !ok {
		return
	}
	card, err := h.svc.OpenForm(c.Request.Context(), chatID, c.Query("channel"), in)
	h.answer(c, http.StatusCreated, card, err)
}

func (h *Handler) form(c *gin.Context) {
	chatID, ok := chatIDParam(c)
	if !ok {
		return
	}
	id, ok := idParam(c)
	if !ok {
		return
	}
	card, err := h.svc.FormByID(c.Request.Context(), chatID, id)
	h.answer(c, http.StatusOK, card, err)
}

func (h *Handler) pressForm(c *gin.Context) {
	chatID, ok := chatIDParam(c)
	if !ok {
		return
	}
	id, ok := idParam(c)
	if !ok {
		return
	}
	in, ok := body[struct {
		Act string `json:"act"`
	}](c)
	if !ok {
		return
	}
	card, err := h.svc.PressForm(c.Request.Context(), chatID, id, in.Act, c.Query("channel"))
	h.answer(c, http.StatusOK, card, err)
}

func (h *Handler) saveAttachment(c *gin.Context) {
	chatID, ok := chatIDParam(c)
	if !ok {
		return
	}
	raw, err := io.ReadAll(io.LimitReader(c.Request.Body, maxAttachmentBytes+1))
	if err != nil {
		errResp(c, http.StatusBadRequest, "bad_body", err.Error())
		return
	}
	if len(raw) > maxAttachmentBytes {
		errResp(c, http.StatusRequestEntityTooLarge, "too_large", "файл больше 50 МБ")
		return
	}
	saved, err := h.svc.SaveAttachment(c.Request.Context(), models.Attachment{ChatID: chatID, Mime: c.ContentType(), Body: raw})
	h.answer(c, http.StatusCreated, saved, err)
}

func (h *Handler) attachment(c *gin.Context) {
	id, ok := idParam(c)
	if !ok {
		return
	}
	const keep = "private, max-age=31536000, immutable"
	if c.Query("size") == "thumb" {
		thumb, err := h.svc.AttachmentThumb(c.Request.Context(), id)
		if err != nil {
			h.fail(c, err)
			return
		}
		c.Header("Cache-Control", keep)
		c.Data(http.StatusOK, thumb.Mime, thumb.Body)
		return
	}
	file, err := h.svc.OpenAttachment(c.Request.Context(), id)
	if err != nil {
		h.fail(c, err)
		return
	}
	c.Header("Cache-Control", keep)
	c.Header("Content-Type", file.Mime)
	c.Header("ETag", `"`+file.ID.String()+`"`)
	http.ServeContent(c.Writer, c.Request, "", file.CreatedAt, file.Content)
}

func (h *Handler) journal(c *gin.Context) {
	chatID, ok := chatIDParam(c)
	if !ok {
		return
	}
	date, ok := dateQuery(c)
	if !ok {
		return
	}
	q := models.JournalQuery{Date: date}
	for name, at := range map[string]*time.Time{"from": &q.From, "to": &q.To} {
		if *at, ok = momentQuery(c, name); !ok {
			return
		}
	}
	if kinds := strings.TrimSpace(c.Query("kinds")); kinds != "" {
		q.Kinds = strings.Split(kinds, ",")
	}
	q.LeastMinutes, _ = strconv.Atoi(c.Query("least_minutes"))
	q.Last, _ = strconv.Atoi(c.Query("last"))
	journal, err := h.svc.Journal(c.Request.Context(), chatID, q)
	h.answer(c, http.StatusOK, journal, err)
}

func (h *Handler) reviseMeal(c *gin.Context) {
	chatID, ok := chatIDParam(c)
	if !ok {
		return
	}
	in, ok := body[models.MealRevise](c)
	if !ok {
		return
	}
	out, err := h.svc.ReviseMeal(c.Request.Context(), chatID, in)
	h.answer(c, http.StatusOK, out, err)
}

func (h *Handler) openEstimate(c *gin.Context) {
	chatID, ok := chatIDParam(c)
	if !ok {
		return
	}
	est, found, err := h.svc.OpenEstimate(c.Request.Context(), chatID, c.Query("record"))
	h.answer(c, http.StatusOK, gin.H{"found": found, "estimate": est}, err)
}

func (h *Handler) latestOrder(c *gin.Context) {
	chatID, ok := chatIDParam(c)
	if !ok {
		return
	}
	order, found, err := h.svc.LatestOrder(c.Request.Context(), chatID)
	var shown *models.Order
	if found {
		shown = &order
	}
	h.answer(c, http.StatusOK, gin.H{"order": shown}, err)
}

const (
	recentOrdersShown = 5
	recentOrdersMax   = 20
)

func (h *Handler) recentOrders(c *gin.Context) {
	chatID, ok := chatIDParam(c)
	if !ok {
		return
	}
	limit, err := strconv.Atoi(c.DefaultQuery("limit", strconv.Itoa(recentOrdersShown)))
	if err != nil || limit < 1 {
		limit = recentOrdersShown
	}
	orders, err := h.svc.RecentOrders(c.Request.Context(), chatID, min(limit, recentOrdersMax))
	h.answer(c, http.StatusOK, gin.H{"orders": orders}, err)
}

func (h *Handler) order(c *gin.Context) {
	chatID, ok := chatIDParam(c)
	if !ok {
		return
	}
	id, ok := idParam(c)
	if !ok {
		return
	}
	order, err := h.svc.GetOrder(c.Request.Context(), chatID, id)
	h.answer(c, http.StatusOK, order, err)
}

func (h *Handler) saveOrder(c *gin.Context) {
	chatID, ok := chatIDParam(c)
	if !ok {
		return
	}
	in, ok := body[models.Order](c)
	if !ok {
		return
	}
	order, err := h.svc.SaveOrder(c.Request.Context(), chatID, in)
	h.answer(c, http.StatusOK, order, err)
}
