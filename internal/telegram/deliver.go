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

type retrier struct {
	delays []time.Duration
	limit  time.Duration
	log    *zap.Logger
}

func (r retrier) do(ctx context.Context, call func(context.Context) error, relax func() bool) error {
	started := time.Now()
	for attempt := 0; ; attempt++ {
		err := call(ctx)
		if err == nil {
			return nil
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if !transient(err) {
			if relax == nil || !relax() {
				return err
			}
			continue
		}
		wait := r.delays[min(attempt, len(r.delays)-1)]
		var limited *tgbot.TooManyRequestsError
		if errors.As(err, &limited) {
			wait = max(wait, time.Duration(limited.RetryAfter)*time.Second)
		}
		if time.Since(started)+wait > r.limit {
			return err
		}
		r.log.Warn("запрос к telegram не прошёл, повторяю", zap.Int("попытка", attempt+1), zap.Duration("пауза", wait), zap.Error(err))
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(wait):
		}
	}
}

func deliver(ctx context.Context, send sendFunc, params *tgbot.SendMessageParams, r retrier) (*tgmodels.Message, error) {
	var sent *tgmodels.Message
	err := r.do(ctx, func(ctx context.Context) error {
		var err error
		sent, err = send(ctx, params)
		return err
	}, func() bool {
		if params.ReplyParameters == nil {
			return false
		}
		params.ReplyParameters = nil
		return true
	})
	if err != nil {
		return nil, err
	}
	return sent, nil
}
