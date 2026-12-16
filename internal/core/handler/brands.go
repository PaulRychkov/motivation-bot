package handler

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

func (h *Handler) brandFood(c *gin.Context) {
	key := strings.TrimSpace(c.Query("key"))
	if key == "" {
		errResp(c, http.StatusBadRequest, "bad_key", "нужен параметр key")
		return
	}
	food, found, err := h.svc.BrandFood(c.Request.Context(), key)
	if err == nil && !found {
		errResp(c, http.StatusNotFound, "not_found", "продукт бренда не найден")
		return
	}
	h.answer(c, http.StatusOK, food, err)
}

func (h *Handler) saveBrandFood(c *gin.Context) {
	in, ok := body[models.BrandFood](c)
	if !ok {
		return
	}
	food, err := h.svc.SaveBrandFood(c.Request.Context(), in)
	h.answer(c, http.StatusOK, food, err)
}
