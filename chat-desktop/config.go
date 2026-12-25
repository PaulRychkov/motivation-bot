package main

import (
	"bufio"
	"os"
	"path/filepath"
	"strings"
)

const (
	configFile     = ".env"
	dataName       = "motivator-chat"
	addressKey     = "CHAT_API_URL"
	tokenKey       = "CHAT_TOKEN"
	defaultAddress = "http://localhost:18084"
)

type config struct {
	address string
	token   string
}

func loadConfig(dir string) config {
	kept := readPairs(filepath.Join(dir, configFile))
	pick := func(key, otherwise string) string {
		for _, v := range []string{os.Getenv(key), kept[key]} {
			if v = strings.TrimSpace(v); v != "" {
				return v
			}
		}
		return otherwise
	}
	return config{address: pick(addressKey, defaultAddress), token: pick(tokenKey, "")}
}

func readPairs(path string) map[string]string {
	out := map[string]string{}
	f, err := os.Open(path)
	if err != nil {
		return out
	}
	defer f.Close()
	lines := bufio.NewScanner(f)
	for lines.Scan() {
		line := strings.TrimPrefix(strings.TrimSpace(lines.Text()), "\ufeff")
		if key, value, ok := strings.Cut(line, "="); ok && !strings.HasPrefix(line, "#") {
			out[strings.TrimSpace(key)] = strings.Trim(strings.TrimSpace(value), `"`)
		}
	}
	return out
}

func dataDir() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		return programDir()
	}
	return filepath.Join(dir, dataName)
}

func programDir() string {
	exe, err := os.Executable()
	if err != nil {
		return "."
	}
	return filepath.Dir(exe)
}
