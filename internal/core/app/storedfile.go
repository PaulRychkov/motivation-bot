package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

const (
	storedPiece        = 1 << 20
	storedPieceTimeout = 30 * time.Second
)

var errSeekOutside = errors.New("seek outside the file")

type storedContent struct {
	ctx   context.Context
	db    *gorm.DB
	id    uuid.UUID
	size  int64
	at    int64
	piece []byte
	from  int64
}

func (a *App) OpenAttachment(ctx context.Context, id uuid.UUID) (models.StoredFile, error) {
	var row struct {
		Mime      string
		CreatedAt time.Time
		Size      int64
	}
	err := a.DB.WithContext(ctx).Model(&models.Attachment{}).Select("mime, created_at, length(body) AS size").Where("id = ?", id).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return models.StoredFile{}, ErrNotFound
	}
	if err != nil {
		return models.StoredFile{}, fmt.Errorf("open attachment: %w", err)
	}
	return models.StoredFile{
		ID: id, Mime: row.Mime, CreatedAt: row.CreatedAt,
		Content: &storedContent{ctx: ctx, db: a.DB, id: id, size: row.Size},
	}, nil
}

func (s *storedContent) Read(p []byte) (int, error) {
	if s.at >= s.size {
		return 0, io.EOF
	}
	if s.at < s.from || s.at >= s.from+int64(len(s.piece)) {
		if err := s.load(); err != nil {
			return 0, err
		}
	}
	n := copy(p, s.piece[s.at-s.from:])
	s.at += int64(n)
	return n, nil
}

func (s *storedContent) load() error {
	ctx, cancel := context.WithTimeout(s.ctx, storedPieceTimeout)
	defer cancel()
	from := s.at - s.at%storedPiece
	var piece []byte
	err := s.db.WithContext(ctx).Model(&models.Attachment{}).Select("substr(body, ?, ?)", from+1, storedPiece).Where("id = ?", s.id).Row().Scan(&piece)
	if err != nil {
		return fmt.Errorf("read attachment: %w", err)
	}
	if from+int64(len(piece)) <= s.at {
		return io.ErrUnexpectedEOF
	}
	s.piece, s.from = piece, from
	return nil
}

func (s *storedContent) Seek(offset int64, whence int) (int64, error) {
	switch whence {
	case io.SeekCurrent:
		offset += s.at
	case io.SeekEnd:
		offset += s.size
	}
	if offset < 0 {
		return 0, errSeekOutside
	}
	s.at = offset
	return offset, nil
}
