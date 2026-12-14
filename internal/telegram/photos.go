package telegram

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	tgbot "github.com/go-telegram/bot"
	tgmodels "github.com/go-telegram/bot/models"
	"go.uber.org/zap"

	"github.com/PaulRychkov/motivation-bot/internal/contracts"
)

const (
	photoLimit   = 12 << 20
	photoMaxSide = 1600
	albumPause   = 1500 * time.Millisecond
)

type Storage interface {
	SaveAttachment(ctx context.Context, chatID int64, mime string, body []byte) (string, error)
}

type album struct {
	update contracts.TgUpdate
	timer  *time.Timer
}

type albums struct {
	mu   sync.Mutex
	open map[string]*album
}

func (a *albums) add(group string, upd contracts.TgUpdate, pause time.Duration, flush func(contracts.TgUpdate)) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.open == nil {
		a.open = map[string]*album{}
	}
	cur, ok := a.open[group]
	if !ok {
		cur = &album{update: upd}
		a.open[group] = cur
		cur.timer = time.AfterFunc(pause, func() {
			a.mu.Lock()
			done := cur.update
			delete(a.open, group)
			a.mu.Unlock()
			flush(done)
		})
		return
	}
	cur.update.Attachments = append(cur.update.Attachments, upd.Attachments...)
	if cur.update.Text == "" {
		cur.update.Text = upd.Text
	}
	cur.timer.Reset(pause)
}

func pickPhoto(sizes []tgmodels.PhotoSize) (string, bool) {
	best, bestSide := "", 0
	for _, p := range sizes {
		side := max(p.Width, p.Height)
		if side > photoMaxSide && best != "" {
			continue
		}
		if side > bestSide || best == "" {
			best, bestSide = p.FileID, side
		}
	}
	return best, best != ""
}

func photoFile(m *tgmodels.Message) (string, bool) {
	if len(m.Photo) > 0 {
		return pickPhoto(m.Photo)
	}
	if m.Document != nil && strings.HasPrefix(m.Document.MimeType, "image/") {
		return m.Document.FileID, true
	}
	return "", false
}

func (s *Service) storePhoto(ctx context.Context, chatID int64, fileID string) (string, error) {
	var body []byte
	err := s.retry().do(ctx, func(ctx context.Context) error {
		file, err := s.Bot.GetFile(ctx, &tgbot.GetFileParams{FileID: fileID})
		if err != nil {
			return err
		}
		body, err = download(ctx, s.Bot.FileDownloadLink(file))
		return err
	}, nil)
	if err != nil {
		return "", err
	}
	mime := http.DetectContentType(body)
	if !strings.HasPrefix(mime, "image/") {
		return "", fmt.Errorf("файл не картинка: %s", mime)
	}
	return s.Files.SaveAttachment(ctx, chatID, mime, body)
}

func download(ctx context.Context, link string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, link, nil)
	if err != nil {
		return nil, fmt.Errorf("адрес файла telegram не собрался")
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, io.ErrUnexpectedEOF
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("файл telegram: %s", resp.Status)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, photoLimit+1))
	if err != nil {
		return nil, io.ErrUnexpectedEOF
	}
	if len(body) > photoLimit {
		return nil, fmt.Errorf("файл больше %d МБ", photoLimit>>20)
	}
	return body, nil
}

func (s *Service) attach(ctx context.Context, m *tgmodels.Message, upd *contracts.TgUpdate) bool {
	fileID, ok := photoFile(m)
	if !ok || s.Files == nil {
		return false
	}
	id, err := s.storePhoto(ctx, m.Chat.ID, fileID)
	if err != nil {
		s.Log.Error("фото не сохранено", zap.Error(err))
		return false
	}
	upd.Attachments = append(upd.Attachments, id)
	return true
}
