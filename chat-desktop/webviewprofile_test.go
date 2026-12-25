package main

import (
	"errors"
	"io/fs"
	"testing"
	"time"
)

func TestProfileWaitLastsWhileTheOldBrowserHoldsIt(t *testing.T) {
	busy := errors.New("sharing violation")
	calls := 0
	_, free := waitProfileFree("lockfile", time.Second, time.Millisecond, func(string) error {
		calls++
		if calls < 4 {
			return busy
		}
		return nil
	})
	if !free || calls != 4 {
		t.Fatalf("free=%v calls=%d, want free after 4 calls", free, calls)
	}
}

func TestMissingProfileLockIsFreeAtOnce(t *testing.T) {
	calls := 0
	_, free := waitProfileFree("lockfile", time.Second, time.Millisecond, func(string) error {
		calls++
		return fs.ErrNotExist
	})
	if !free || calls != 1 {
		t.Fatalf("free=%v calls=%d, want free at once", free, calls)
	}
}

func TestProfileWaitGivesUpAtItsLimit(t *testing.T) {
	waited, free := waitProfileFree("lockfile", 20*time.Millisecond, time.Millisecond, func(string) error {
		return errors.New("sharing violation")
	})
	if free || waited < 20*time.Millisecond {
		t.Fatalf("free=%v waited=%s, want to give up after 20ms", free, waited)
	}
}
