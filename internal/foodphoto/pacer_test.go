package foodphoto

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

func TestThePacerLetsTheLimitThroughAtOnceAndHoldsTheRest(t *testing.T) {
	const window = 200 * time.Millisecond
	pacer := NewPacer(2, window)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	started := time.Now()
	for i := 0; i < 2; i++ {
		if err := pacer.Wait(ctx, Live); err != nil {
			t.Fatal(err)
		}
	}
	if elapsed := time.Since(started); elapsed > window/2 {
		t.Fatalf("the first two requests waited %v", elapsed)
	}
	if err := pacer.Wait(ctx, Live); err != nil {
		t.Fatal(err)
	}
	if elapsed := time.Since(started); elapsed < window-20*time.Millisecond {
		t.Fatalf("the third request went through after %v", elapsed)
	}
}

func TestALiveMessageOvertakesQueuedBackgroundWork(t *testing.T) {
	pacer := NewPacer(1, 150*time.Millisecond)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := pacer.Wait(ctx, Background); err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var order []string
	var wg sync.WaitGroup
	wait := func(name string, priority Priority) {
		defer wg.Done()
		if err := pacer.Wait(ctx, priority); err != nil {
			t.Error(err)
			return
		}
		mu.Lock()
		order = append(order, name)
		mu.Unlock()
	}
	wg.Add(2)
	go wait("background", Background)
	time.Sleep(30 * time.Millisecond)
	go wait("live", Live)
	wg.Wait()
	if len(order) != 2 || order[0] != "live" || order[1] != "background" {
		t.Fatalf("order %v", order)
	}
}

func TestEqualPrioritiesAreServedInTheOrderOfArrival(t *testing.T) {
	pacer := NewPacer(1, 100*time.Millisecond)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := pacer.Wait(ctx, Bench); err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var order []int
	var wg sync.WaitGroup
	for i := 0; i < 3; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := pacer.Wait(ctx, Bench); err != nil {
				t.Error(err)
				return
			}
			mu.Lock()
			order = append(order, i)
			mu.Unlock()
		}()
		time.Sleep(20 * time.Millisecond)
	}
	wg.Wait()
	if len(order) != 3 || order[0] != 0 || order[1] != 1 || order[2] != 2 {
		t.Fatalf("order %v", order)
	}
}

func TestAWaitEndsWithItsContext(t *testing.T) {
	pacer := NewPacer(1, time.Hour)
	if err := pacer.Wait(context.Background(), Live); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if err := pacer.Wait(ctx, Live); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("error %v", err)
	}
	if pacer.Queued() != 0 {
		t.Errorf("%d requests are still queued", pacer.Queued())
	}
}

func TestBusyShowsAFullWindow(t *testing.T) {
	pacer := NewPacer(1, time.Hour)
	if pacer.Busy(Live) {
		t.Fatal("a fresh pacer is busy")
	}
	if err := pacer.Wait(context.Background(), Live); err != nil {
		t.Fatal(err)
	}
	if !pacer.Busy(Live) {
		t.Fatal("a full window is not busy")
	}
}
