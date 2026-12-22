package tools

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
)

func NewStudyTools(base, token string, now Clock) *Static {
	c := newRestClient("study", base)
	c.token = token
	s := NewStatic()
	s.Add("study_overview",
		"Учёба Павла из приложения с карточками и уроками за день и его неделю: минуты, ответы, пройденные уроки, сколько карточек осталось в порции (cards), следующий урок (next), неделя (week: учебные дни из цели, запасные дни, недель подряд, long_recalled из long_checks — вспомнил через неделю и позже), просевшие темы (week.weak), карточки, которые не даются (hard).",
		obj(map[string]any{"date": prop("string", "день YYYY-MM-DD, «вчера»; без даты — сегодня")}),
		func(ctx context.Context, args json.RawMessage) (string, error) {
			var in struct {
				Date string `json:"date"`
			}
			if err := decodeArgs(args, &in); err != nil {
				return "", err
			}
			path := "/api/v1/brief"
			if in.Date != "" {
				day, err := ParseDay(in.Date, now())
				if err != nil {
					return "", err
				}
				path += "?date=" + url.QueryEscape(day)
			}
			raw, err := c.do(ctx, http.MethodGet, path, nil)
			if err != nil {
				return "", err
			}
			var brief map[string]any
			if err := json.Unmarshal(raw, &brief); err != nil {
				return "", err
			}
			delete(brief, "links")
			delete(brief, "stale")
			return MustJSON(brief), nil
		})
	return s
}
