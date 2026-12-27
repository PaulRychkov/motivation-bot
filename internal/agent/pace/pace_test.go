package pace

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestCallsOverTheLimitWaitForTheWindow(t *testing.T) {
	p := New(2, 40*time.Millisecond)
	started := time.Now()
	for range 3 {
		if err := p.Wait(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if took := time.Since(started); took < 35*time.Millisecond {
		t.Errorf("the third call started after %s", took)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Millisecond)
	defer cancel()
	p = New(1, time.Minute)
	_ = p.Wait(ctx)
	if err := p.Wait(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("a cancelled wait: %v", err)
	}
}
