package telegram

import (
	"testing"
	"time"

	tgmodels "github.com/go-telegram/bot/models"

	"github.com/PaulRychkov/motivation-bot/internal/contracts"
)

func TestPickPhotoTakesTheLargestThatIsNotHuge(t *testing.T) {
	sizes := []tgmodels.PhotoSize{{FileID: "s", Width: 90, Height: 60}, {FileID: "m", Width: 1280, Height: 960}, {FileID: "l", Width: 4000, Height: 3000}}
	if got, ok := pickPhoto(sizes); !ok || got != "m" {
		t.Fatalf("got %q %v", got, ok)
	}
	if _, ok := pickPhoto(nil); ok {
		t.Fatal("no sizes, no photo")
	}
}

func TestAnAlbumIsOneMessage(t *testing.T) {
	var a albums
	done := make(chan contracts.TgUpdate, 2)
	flush := func(u contracts.TgUpdate) { done <- u }
	a.add("g", contracts.TgUpdate{Attachments: []string{"1"}}, 30*time.Millisecond, flush)
	a.add("g", contracts.TgUpdate{Attachments: []string{"2"}, Text: "обед"}, 30*time.Millisecond, flush)
	got := <-done
	if len(got.Attachments) != 2 || got.Text != "обед" {
		t.Fatalf("%+v", got)
	}
	select {
	case extra := <-done:
		t.Fatalf("the album was sent twice: %+v", extra)
	case <-time.After(80 * time.Millisecond):
	}
}
