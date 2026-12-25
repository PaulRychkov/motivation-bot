package main

import (
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWindowLogKeepsWhatWasWritten(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "made")
	was := log.Writer()
	defer log.SetOutput(was)

	keepLog(dir)
	log.Print("first")
	keepLog(dir)
	log.Print("second")

	kept, err := os.ReadFile(filepath.Join(dir, windowLog))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(kept), "first") || !strings.Contains(string(kept), "second") {
		t.Fatalf("kept %q", kept)
	}
}
