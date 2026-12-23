package app

import (
	"bytes"
	"context"
	"errors"
	"io"
	"math/rand/v2"
	"testing"

	"github.com/google/uuid"

	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

func TestAStoredFileIsReadInPiecesFromAnyPlace(t *testing.T) {
	a := sqliteApp(t, "")
	ctx := context.Background()
	body := make([]byte, 2*storedPiece+storedPiece/2+7)
	source := rand.New(rand.NewPCG(1, 2))
	for i := range body {
		body[i] = byte(source.Uint32())
	}
	saved, err := a.SaveAttachment(ctx, models.Attachment{ChatID: testChatID, Mime: "application/vnd.android.package-archive", Body: body})
	if err != nil {
		t.Fatal(err)
	}
	file, err := a.OpenAttachment(ctx, saved.ID)
	if err != nil || file.ID != saved.ID || file.Mime != saved.Mime || file.CreatedAt.IsZero() {
		t.Fatalf("opened %+v, %v", file, err)
	}
	whole, err := io.ReadAll(file.Content)
	if err != nil || !bytes.Equal(whole, body) {
		t.Fatalf("read %d of %d bytes, %v", len(whole), len(body), err)
	}
	if held := cap(file.Content.(*storedContent).piece); held > 2*storedPiece {
		t.Errorf("%d bytes are held at once", held)
	}
	if size, err := file.Content.Seek(0, io.SeekEnd); err != nil || size != int64(len(body)) {
		t.Errorf("the size is %d, %v", size, err)
	}
	for _, from := range []int64{0, 5, storedPiece - 1, storedPiece, 2*storedPiece + 3, int64(len(body)) - 1} {
		if _, err := file.Content.Seek(from, io.SeekStart); err != nil {
			t.Fatal(err)
		}
		if rest, err := io.ReadAll(file.Content); err != nil || !bytes.Equal(rest, body[from:]) {
			t.Errorf("from %d: %d bytes, %v", from, len(rest), err)
		}
	}
	if _, err := file.Content.Seek(-1, io.SeekStart); err == nil {
		t.Error("a place before the file was accepted")
	}
	if _, err := a.OpenAttachment(ctx, uuid.New()); !errors.Is(err, ErrNotFound) {
		t.Errorf("a missing file: %v", err)
	}
}
