package telegram

import (
	"context"
	"errors"
	"io"
	"net/url"
	"strings"
	"time"

	tgbot "github.com/go-telegram/bot"
	tgmodels "github.com/go-telegram/bot/models"
	"go.uber.org/zap"
)

const deliverFor = 15 * time.Minute

var deliverDelays = []time.Duration{time.Second, 3 * time.Second, 10 * time.Second, 30 * time.Second}

type sendFunc func(ctx context.Context, params *tgbot.SendMessageParams) (*tgmodels.Message, error)

func transient(err error) bool {
	var limited *tgbot.TooManyRequestsError
	var network *url.Error
	if errors.As(err, &limited) || errors.As(err, &network) || errors.Is(err, io.ErrUnexpectedEOF) {
		return true
	}
	for _, text := range []string{"error response from telegram", "error decode response body", "error read response body"} {
		if strings.Contains(err.Error(), text) {
			return true
		}
	}
	return false
}

func deliver(ctx context.Context, send sendFunc, params *tgbot.SendMessageParams, delays []time.Duration, limit time.Duration, log *zap.Logger) (*tgmodels.Message, error) {
	started := time.Now()
	for attempt := 0; ; attempt++ {
		sent, err := send(ctx, params)
		if err == nil {
			return sent, nil
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if !transient(err) {
			if params.ReplyParameters == nil {
				return nil, err
			}
			params.ReplyParameters = nil
			continue
		}
		wait := delays[min(attempt, len(delays)-1)]
		var limited *tgbot.TooManyRequestsError
		if errors.As(err, &limited) {
			wait = max(wait, time.Duration(limited.RetryAfter)*time.Second)
		}
		if time.Since(started)+wait > limit {
			return nil, err
		}
		log.Warn("сообщение не ушло, повторяю", zap.Int("попытка", attempt+1), zap.Duration("пауза", wait), zap.Error(err))
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(wait):
		}
	}
}
