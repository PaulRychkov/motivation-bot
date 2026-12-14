package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestConfigComesFromTheFileNextToTheProgram(t *testing.T) {
	t.Setenv(addressKey, "")
	t.Setenv(tokenKey, "")
	dir := t.TempDir()
	if got := loadConfig(dir); got != (config{address: defaultAddress}) {
		t.Errorf("without a file: %+v", got)
	}
	text := "\ufeff# chat\r\nCHAT_API_URL = http://10.0.0.2:1\r\nCHAT_TOKEN=\"a=b\"\r\n"
	if err := os.WriteFile(filepath.Join(dir, configFile), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := loadConfig(dir); got != (config{address: "http://10.0.0.2:1", token: "a=b"}) {
		t.Errorf("from the file: %+v", got)
	}
	t.Setenv(tokenKey, "other")
	if got := loadConfig(dir); got.token != "other" {
		t.Errorf("the environment must win: %+v", got)
	}
}

func TestOnlyWebLinksAreOpened(t *testing.T) {
	for link, want := range map[string]bool{
		"https://example.com/a": true, "http://example.com": true, "file:///C:/Windows": false, "calc.exe": false, "https://": false,
	} {
		if webLink(link) != want {
			t.Errorf("%s: want %v", link, want)
		}
	}
}
