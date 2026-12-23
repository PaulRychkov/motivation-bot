package models

import (
	"io"
	"time"

	"github.com/google/uuid"
)

type StoredFile struct {
	ID        uuid.UUID
	Mime      string
	CreatedAt time.Time
	Content   io.ReadSeeker
}
