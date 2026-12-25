package main

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"time"
)

const (
	profileWaitMax  = 90 * time.Second
	profileWaitStep = 200 * time.Millisecond
)

func awaitWebViewProfile(owner string, report func(waited time.Duration, free bool)) {
	if claimWebViewProfile(owner) {
		return
	}
	exe, err := os.Executable()
	if err != nil {
		return
	}
	lock := filepath.Join(os.Getenv("AppData"), filepath.Base(exe), "EBWebView", "lockfile")
	waited, free := waitProfileFree(lock, profileWaitMax, profileWaitStep, os.Remove)
	if waited >= profileWaitStep || !free {
		report(waited.Round(100*time.Millisecond), free)
	}
}

func waitProfileFree(lock string, limit, step time.Duration, remove func(string) error) (time.Duration, bool) {
	start := time.Now()
	for {
		err := remove(lock)
		if err == nil || errors.Is(err, fs.ErrNotExist) {
			return time.Since(start), true
		}
		if time.Since(start) >= limit {
			return time.Since(start), false
		}
		time.Sleep(step)
	}
}
