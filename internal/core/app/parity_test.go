package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/PaulRychkov/motivation-bot/internal/contracts"
	"github.com/PaulRychkov/motivation-bot/internal/core/forms"
	"github.com/PaulRychkov/motivation-bot/internal/core/logic"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
	"github.com/PaulRychkov/motivation-bot/internal/kafkax"
)

type deadTelegram struct{ recordingSender }

func (s *deadTelegram) Send(topic, key string, value []byte) error {
	if topic == kafkax.TopicTgOutgoing {
		return errors.New("telegram is down")
	}
	return s.recordingSender.Send(topic, key, value)
}

func parityApp(t *testing.T, sender kafkax.Sender) (*App, models.ChatProfile) {
	t.Helper()
	a := sqliteApp(t, "")
	a.Prod = sender
	p, err := a.ProfileByChatID(context.Background(), testChatID)
	if err != nil {
		t.Fatal(err)
	}
	return a, p
}

func (a *App) stored(t *testing.T, id any) models.DialogMessage {
	t.Helper()
	var m models.DialogMessage
	if err := a.DB.Where("id = ?", id).First(&m).Error; err != nil {
		t.Fatal(err)
	}
	return m
}

func delivered(t *testing.T, a *App, correlation string, message models.DialogMessage, telegramID int64) {
	t.Helper()
	ack, _ := json.Marshal(contracts.TgSent{CorrelationID: correlation, ChatID: testChatID, MessageID: telegramID, DialogID: message.ID.String()})
	if err := a.HandleTgSent(context.Background(), ack); err != nil {
		t.Fatal(err)
	}
}

func TestEveryAnswerGivenInTheAppAlsoShowsInTelegram(t *testing.T) {
	out := &recordingSender{}
	a, _ := parityApp(t, out)
	ctx := context.Background()
	for _, channel := range []string{contracts.ChannelApp, contracts.ChannelTelegram} {
		card, err := a.OpenForm(ctx, testChatID, channel, models.FormOpening{Kind: forms.KindChoice, Choice: &models.ChoiceRequest{
			Question: "Что тренируем, " + channel + "?", Options: []string{"Грудь " + channel, "Спина"},
		}})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := a.PressForm(ctx, testChatID, card.ID, "o0", channel); err != nil {
			t.Fatal(err)
		}
		q := models.BotQuestion{ChatID: testChatID, Kind: models.QuestionEventStart, TaskID: channel, LocalDate: "2026-12-29", Body: "Начал собираться на «Зал»?", AskedAt: time.Now().UTC()}
		if err := a.DB.Create(&q).Error; err != nil {
			t.Fatal(err)
		}
		press, _ := json.Marshal(contracts.TgUpdate{ChatID: testChatID, Channel: channel, CallbackData: logic.QuestionCallback(q.ID.String(), models.AnswerNo)})
		if err := a.HandleTgUpdate(ctx, press); err != nil {
			t.Fatal(err)
		}
	}
	for said, want := range map[string]int64{"Грудь app": 1, "Грудь telegram": 1, "Ещё нет": 2} {
		var n int64
		a.DB.Model(&models.DialogMessage{}).Where("role = ? AND content = ? AND deleted_at IS NULL", models.RoleUser, said).Count(&n)
		if n != want {
			t.Errorf("%q is in the dialog %d times, want %d", said, n, want)
		}
	}
	var copied []string
	for _, m := range out.outgoing(t) {
		if strings.HasPrefix(m.Text, fromAppPrefix) {
			copied = append(copied, strings.TrimPrefix(m.Text, fromAppPrefix))
		}
	}
	if !slices.Equal(copied, []string{"Грудь app", "Ещё нет"}) {
		t.Errorf("copied to Telegram: %q", copied)
	}
}

func TestOldMessagesStillChangeInTheApp(t *testing.T) {
	out := &recordingSender{}
	a, _ := parityApp(t, out)
	ctx := context.Background()
	for i, inTelegram := range []bool{true, false} {
		sent, err := a.SendMessage(ctx, testChatID, contracts.ChannelApp, models.OutgoingMessage{Text: fmt.Sprintf("Зал в 07:1%d.", i), Origin: models.OriginBackground})
		if err != nil {
			t.Fatal(err)
		}
		if inTelegram {
			delivered(t, a, correlationMessage+sent.ID.String(), sent, 900)
		}
		if err := a.DB.Model(&models.DialogMessage{}).Where("id = ?", sent.ID).Update("created_at", time.Now().UTC().Add(-72*time.Hour)).Error; err != nil {
			t.Fatal(err)
		}
		if _, err := a.EditMessage(ctx, testChatID, sent.Ref(), "Зал в 09:45."); err != nil {
			t.Fatalf("in telegram %v: %v", inTelegram, err)
		}
		if m := a.stored(t, sent.ID); m.Text() != "Зал в 09:45." {
			t.Errorf("not edited: %q", m.Text())
		}
		if _, err := a.DeleteMessage(ctx, testChatID, sent.Ref()); err != nil {
			t.Fatalf("in telegram %v: %v", inTelegram, err)
		}
		if a.stored(t, sent.ID).DeletedAt == nil {
			t.Errorf("not deleted")
		}
	}
	for _, m := range out.outgoing(t) {
		if m.EditMessageID != 0 || m.DeleteMessageID != 0 {
			t.Errorf("Telegram was asked to change an old message: %+v", m)
		}
	}
}

func TestAFailingTelegramChangesNothingInTheApp(t *testing.T) {
	a, _ := parityApp(t, &deadTelegram{})
	ctx := context.Background()
	sent, err := a.SendMessage(ctx, testChatID, contracts.ChannelApp, models.OutgoingMessage{Text: "Доброе утро", Origin: models.OriginBackground})
	if err != nil {
		t.Fatalf("the app did not get the message: %v", err)
	}
	if a.stored(t, sent.ID).DeletedAt != nil {
		t.Fatal("the message is gone from the app")
	}
	delivered(t, a, correlationMessage+sent.ID.String(), sent, 901)
	if _, err := a.EditMessage(ctx, testChatID, sent.Ref(), "Добрый день"); err != nil {
		t.Fatal(err)
	}
	if m := a.stored(t, sent.ID); m.Text() != "Добрый день" {
		t.Errorf("not edited: %q", m.Text())
	}
	if _, err := a.DeleteMessage(ctx, testChatID, sent.Ref()); err != nil {
		t.Fatal(err)
	}
	if a.stored(t, sent.ID).DeletedAt == nil {
		t.Errorf("not deleted")
	}
}

func TestAReplyAnswersTheQuestionFromEitherChannel(t *testing.T) {
	a, p := parityApp(t, &recordingSender{})
	ctx := context.Background()
	ask := func(task string) models.BotQuestion {
		q := models.BotQuestion{ChatID: testChatID, Kind: models.QuestionEventStart, TaskID: task, LocalDate: "2026-12-29", Body: "Начал собираться на «Зал»?", AskedAt: time.Now().UTC()}
		if err := a.DB.Create(&q).Error; err != nil {
			t.Fatal(err)
		}
		a.askQuestion(ctx, p, q, nil, nil)
		if err := a.DB.Model(&models.BotQuestion{}).Where("id = ?", q.ID).Update("asked_at", time.Now().UTC().Add(-time.Hour)).Error; err != nil {
			t.Fatal(err)
		}
		if err := a.DB.Where("id = ?", q.ID).First(&q).Error; err != nil || q.DialogMessageID == nil {
			t.Fatalf("the question has no message: %v %+v", err, q)
		}
		return q
	}
	answered := func(q models.BotQuestion) string {
		if err := a.DB.Where("id = ?", q.ID).First(&q).Error; err != nil {
			t.Fatal(err)
		}
		if q.Answer == nil {
			return ""
		}
		return *q.Answer
	}
	say := func(in models.DialogAppend) models.DialogMessage {
		t.Helper()
		yes := "да"
		in.Role, in.Content, in.Origin = models.RoleUser, &yes, models.OriginDialog
		m, err := a.AppendDialogMessage(ctx, testChatID, in)
		if err != nil {
			t.Fatal(err)
		}
		return m
	}

	fromApp := ask("app")
	other, err := a.SendMessage(ctx, testChatID, contracts.ChannelApp, models.OutgoingMessage{Text: "Доброе утро", Origin: models.OriginBackground})
	if err != nil {
		t.Fatal(err)
	}
	say(models.DialogAppend{ReplyTo: &other.ID, FromApp: true})
	if got := answered(fromApp); got != "" {
		t.Errorf("a reply to something else answered the question: %q", got)
	}
	m := say(models.DialogAppend{ReplyTo: fromApp.DialogMessageID, FromApp: true})
	if answered(fromApp) != models.AnswerYes || m.ReplyToID == nil || *m.ReplyToID != *fromApp.DialogMessageID {
		t.Errorf("app: answer %q, reply to %v", answered(fromApp), m.ReplyToID)
	}

	fromTelegram := ask("telegram")
	delivered(t, a, correlationQuestion+fromTelegram.ID.String(), a.stored(t, *fromTelegram.DialogMessageID), 555)
	telegramID := int64(555)
	m = say(models.DialogAppend{ReplyToTelegramMessageID: &telegramID})
	if answered(fromTelegram) != models.AnswerYes || m.ReplyToID == nil || *m.ReplyToID != *fromTelegram.DialogMessageID {
		t.Errorf("telegram: answer %q, reply to %v", answered(fromTelegram), m.ReplyToID)
	}
}
