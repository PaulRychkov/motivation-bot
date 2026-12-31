package run

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"go.uber.org/zap"

	"github.com/PaulRychkov/motivation-bot/internal/agent/gate"
	"github.com/PaulRychkov/motivation-bot/internal/agent/openrouter"
	"github.com/PaulRychkov/motivation-bot/internal/agent/react"
	"github.com/PaulRychkov/motivation-bot/internal/agent/trace"
	"github.com/PaulRychkov/motivation-bot/internal/agent/worklog"
	"github.com/PaulRychkov/motivation-bot/internal/contracts"
	"github.com/PaulRychkov/motivation-bot/internal/core/logic"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

const (
	turnTimeout  = 8 * time.Minute
	orderLease   = turnTimeout + 2*time.Minute
	resumeSoon   = 30 * time.Second
	outageLasts  = 24 * time.Hour
	limitSettles = 5 * time.Second
	sendTries    = 3
	corePatience = 10 * time.Minute
	titleLength  = 80

	reactionWorking = "✍"
	reactionGaveUp  = "🤷"

	waitsForPavel = "жду ответа Павла"
	againTitle    = "Повторная попытка"
	lateTitle     = "Дошли данные, которых не хватило для ответа"
	mergedResult  = "Пришло новое сообщение, отвечаю на всё вместе"
	restartResult = "Сервис перезапускается, отвечу сразу после запуска"

	noticeAfter = 2
	longWait    = 10 * time.Minute
	outageText  = "Модель, которая готовит ответы, сейчас не отвечает. Твоё сообщение у меня, отвечу сам, следующая попытка в %s."
	brokeText   = "На модель, которая готовит ответы, закончились деньги, поэтому сейчас ответить не могу. Пополнить счёт — в Vercel, раздел AI Gateway. Твоё сообщение сохранено: отвечу сам, как только модель снова заработает."
	gaveUpText  = "Ответить так и не получилось: модель не отвечала сутки. Напиши мне что угодно, и я вернусь к этому сообщению."
	outageNeed  = "честно сказано, что ответа пока нет"
	heldNeed    = "честно сказано, что не сделано"
	timeRanOut  = "Не хватило времени."
)

var errNotTaken = errors.New("ответ готов, но чат его не принял")

var retryAfter = []time.Duration{time.Minute, 3 * time.Minute, 10 * time.Minute, 30 * time.Minute}

type attempt struct {
	chatID   int64
	order    models.Order
	previous *models.Order
	profile  models.ChatProfile
	created  bool
	run      *trace.Run
}

func (a *attempt) late() bool { return a.order.Awaits != "" }

type reply struct {
	text    string
	permit  *models.Permit
	waiting bool
}

func (s *Service) accept(ctx context.Context, upd contracts.TgUpdate, profile models.ChatProfile, created bool) error {
	next := s.now().Add(orderLease)
	t := task{profile: profile, created: created}
	err := s.patiently(ctx, func() error {
		before, found, err := s.Core.LatestOrder(ctx, upd.ChatID)
		if found {
			t.before = before.ID
		}
		return err
	})
	if err != nil {
		return err
	}
	in := models.Order{
		Status: models.OrderOpen, Said: []string{upd.Text}, Attachments: upd.Attachments,
		Channel: upd.Channel, ReplyTo: upd.ReplyToMessageID, MessageID: upd.MessageID, NextAt: &next,
	}
	err = s.patiently(ctx, func() error {
		t.order, err = s.Core.SaveOrder(ctx, upd.ChatID, in)
		return err
	})
	if err != nil {
		return err
	}
	if s.lanes.said(upd.ChatID, t) {
		go s.converse(upd.ChatID)
	}
	return nil
}

func (s *Service) patiently(ctx context.Context, do func() error) error {
	patience := s.Patience
	if patience <= 0 {
		patience = corePatience
	}
	give, delay := time.Now().Add(patience), time.Second
	for {
		err := do()
		if err == nil || time.Now().Add(delay).After(give) {
			return err
		}
		s.Log.Warn("core недоступен, повторю", zap.Duration("через", delay), zap.Error(err))
		select {
		case <-ctx.Done():
			return err
		case <-time.After(delay):
		}
		delay = min(delay*2, 30*time.Second)
	}
}

func cutShort(o models.Order) bool {
	return o.Status == models.OrderOpen && o.Attempts == 0 && o.LastReason == ""
}

func absorb(o, older models.Order) models.Order {
	o.Said = append(slices.Clone(older.Said), o.Said...)
	o.Calls = append(slices.Clone(older.Calls), o.Calls...)
	o.Attachments = append(slices.Clone(older.Attachments), o.Attachments...)
	o.Rejected = append(slices.Clone(older.Rejected), o.Rejected...)
	if o.ReplyTo == nil {
		o.ReplyTo = older.ReplyTo
	}
	return o
}

func (s *Service) take(ctx context.Context, chatID int64, said []task) {
	last := said[len(said)-1]
	a := &attempt{chatID: chatID, order: last.order, profile: last.profile, created: last.created}
	var absorbed []models.Order
	for i := len(said) - 2; i >= 0; i-- {
		absorbed = append(absorbed, said[i].order)
	}
	if before := said[0].before; before != uuid.Nil {
		previous, err := s.Core.Order(ctx, chatID, before)
		if err != nil {
			s.Log.Warn("прошлое задание недоступно", zap.Error(err))
		} else {
			a.previous = &previous
			if cutShort(previous) {
				absorbed = append(absorbed, previous)
			}
		}
	}
	s.merge(ctx, a, absorbed...)
	s.try(ctx, a)
}

func (s *Service) resume(ctx context.Context, chatID int64, id uuid.UUID) {
	order, err := s.Core.Order(ctx, chatID, id)
	if err != nil {
		s.Log.Warn("задание недоступно", zap.String("order", id.String()), zap.Error(err))
		return
	}
	if order.Status != models.OrderOpen {
		return
	}
	profile, err := s.Core.Profile(ctx, chatID)
	if err != nil {
		s.Log.Warn("профиль недоступен", zap.Error(err))
		return
	}
	s.try(ctx, &attempt{chatID: chatID, order: order, profile: profile})
}

func (s *Service) merge(ctx context.Context, a *attempt, older ...models.Order) {
	if len(older) == 0 {
		return
	}
	for _, o := range older {
		a.order = absorb(a.order, o)
	}
	s.keep(ctx, a)
	for _, o := range older {
		o.Status = models.OrderDropped
		if _, err := s.Core.SaveOrder(ctx, a.chatID, o); err != nil {
			s.Log.Warn("задание не закрыто", zap.String("order", o.ID.String()), zap.Error(err))
		}
	}
}

func (s *Service) keep(ctx context.Context, a *attempt) {
	saved, err := s.Core.SaveOrder(ctx, a.chatID, a.order)
	if err != nil {
		s.Log.Error("задание не сохранено", zap.String("order", a.order.ID.String()), zap.Error(err))
		return
	}
	a.order = saved
}

func orderTitle(o models.Order) string {
	for i := len(o.Said) - 1; i >= 0; i-- {
		if title := logic.ShortText(o.Said[i], titleLength); title != "" {
			return title
		}
	}
	return "Фото"
}

func (s *Service) try(ctx context.Context, a *attempt) {
	a.run = s.tracer().Start(models.AgentRun{ChatID: a.chatID, Thread: models.ThreadDialog, Kind: "dialog", Title: orderTitle(a.order)})
	if a.late() {
		a.run.Log(lateTitle, awaitedData[a.order.Awaits], "")
	}
	if a.order.Attempts > 0 {
		a.run.Log(againTitle, fmt.Sprintf("попытка %d", a.order.Attempts+1), a.order.LastReason)
	}
	stopTyping := s.typing(ctx, a.chatID)
	turn, cancel := context.WithTimeout(ctx, turnTimeout)
	done, err := s.fulfil(turn, a)
	cancel()
	if err == nil && done.text != "" {
		err = s.send(ctx, a, done)
	}
	stopTyping()
	s.conclude(ctx, a, done, err)
}

func (s *Service) send(ctx context.Context, a *attempt, done reply) error {
	out := models.OutgoingMessage{Text: done.text, RunID: a.run.ID(), Origin: models.OriginDialog, Permit: done.permit}
	var err error
	for i := range sendTries {
		if i > 0 {
			time.Sleep(time.Second)
		}
		if _, err = s.Core.SendMessage(context.WithoutCancel(ctx), a.chatID, a.order.Channel, out); err == nil {
			return nil
		}
	}
	return fmt.Errorf("%w: %v", errNotTaken, err)
}

func (s *Service) conclude(ctx context.Context, a *attempt, done reply, err error) {
	order, now := &a.order, s.now()
	after := func(d time.Duration) *time.Time { at := now.Add(d); return &at }
	switch {
	case err == nil:
		if order.Attempts > 0 {
			s.react(a, "")
		}
		order.Status, order.NextAt, order.Attempts, order.LastReason = models.OrderAnswered, nil, 0, ""
		if done.waiting {
			order.Status, order.LastReason = models.OrderOpen, waitsForPavel
		}
		a.run.Finish(models.RunDone, done.text)
	case errors.Is(err, react.ErrStale):
		if order.Attempts > 0 {
			order.NextAt = after(resumeSoon)
		}
		a.run.Finish(models.RunSkipped, mergedResult)
	case ctx.Err() != nil:
		order.NextAt = after(resumeSoon)
		a.run.Finish(models.RunFailed, restartResult)
	default:
		s.Log.Warn("задание не выполнено, ответ не отправлен", zap.String("order", order.ID.String()), zap.Int("попытка", order.Attempts+1), zap.Error(err))
		order.LastReason, order.NextAt = whyHeld(err), nil
		if wait, again := nextTry(order.Attempts, err, now.Sub(order.CreatedAt)); again {
			order.NextAt = after(wait)
		}
		order.Attempts++
		if a.late() {
			order.NextAt = after(retryAfter[min(order.Attempts, len(retryAfter))-1])
			if order.Attempts > len(retryAfter) {
				order.Status, order.NextAt, order.Awaits = models.OrderAnswered, nil, ""
			}
			a.run.Finish(models.RunFailed, heldResult(order, location(a.profile.Timezone)))
			break
		}
		a.run.Finish(models.RunFailed, heldResult(order, location(a.profile.Timezone)))
		s.tellOutage(ctx, a)
	}
	s.keep(context.WithoutCancel(ctx), a)
}

func nextTry(failed int, err error, age time.Duration) (time.Duration, bool) {
	var limited *openrouter.HTTPError
	if errors.As(err, &limited) && limited.Again > retryAfter[0] && age <= outageLasts {
		return min(limited.Again+limitSettles, outageLasts), true
	}
	if age > outageLasts {
		return 0, false
	}
	return retryAfter[min(failed, len(retryAfter)-1)], true
}

func (s *Service) tellOutage(ctx context.Context, a *attempt) {
	order, text := &a.order, ""
	broke := order.LastReason == worklog.NoMoney
	switch {
	case order.NextAt == nil:
		s.react(a, reactionGaveUp)
		text = gaveUpText
	case broke:
		if order.Attempts == 1 {
			text = brokeText
		}
	case order.Attempts == noticeAfter || order.NextAt.Sub(s.now()) > longWait && order.Attempts < noticeAfter:
		text = fmt.Sprintf(outageText, order.NextAt.In(location(a.profile.Timezone)).Format("15:04"))
	}
	if order.NextAt != nil {
		s.react(a, reactionWorking)
	}
	if text == "" {
		return
	}
	notice := gate.Pass(*order, text, outageNeed)
	if err := s.send(ctx, a, reply{text: notice.Text, permit: notice.Permit}); err != nil {
		s.Log.Warn("не сказано, что ответа пока нет", zap.Error(err))
	}
}

func whyHeld(err error) string {
	var unfulfilled *react.Unfulfilled
	if errors.As(err, &unfulfilled) {
		return strings.Join(append(unfulfilled.Reasons, timeRanOut), " ")
	}
	if errors.Is(err, errNotTaken) {
		return errNotTaken.Error()
	}
	return worklog.LLMError(err.Error())
}

func heldResult(o *models.Order, loc *time.Location) string {
	text := "Ответ не отправлен: " + strings.TrimRight(o.LastReason, ". ") + "."
	if o.NextAt != nil {
		return text + " Следующая попытка в " + o.NextAt.In(loc).Format("15:04") + "."
	}
	return text + " Попытки закончились, вернусь к заданию с твоим следующим сообщением."
}

func (s *Service) react(a *attempt, reaction string) {
	if a.order.MessageID == 0 || a.order.Channel == contracts.ChannelApp {
		return
	}
	s.out(contracts.TgOutgoing{CorrelationID: "react-" + uuid.NewString(), ChatID: a.chatID, ReactTo: a.order.MessageID, Reaction: reaction})
}
