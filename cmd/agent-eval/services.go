package main

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const (
	upLimit = 90 * time.Second
	logTail = 4000
)

type process struct {
	cmd *exec.Cmd
	log *os.File
}

func startProcess(dir, name string, env []string, binary string, args ...string) (*process, error) {
	log, err := os.Create(filepath.Join(dir, name+".log"))
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(binary, args...)
	cmd.Dir, cmd.Env, cmd.Stdout, cmd.Stderr = dir, env, log, log
	if err := cmd.Start(); err != nil {
		_ = log.Close()
		return nil, fmt.Errorf("%s не запустился: %w", name, err)
	}
	return &process{cmd: cmd, log: log}, nil
}

func (p *process) stop() {
	if p == nil {
		return
	}
	_ = p.cmd.Process.Kill()
	_ = p.cmd.Wait()
	_ = p.log.Close()
}

func freeAddress() (string, int, error) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", 0, err
	}
	defer listener.Close()
	port := listener.Addr().(*net.TCPAddr).Port
	return "127.0.0.1:" + strconv.Itoa(port), port, nil
}

func waitUp(ctx context.Context, url string) error {
	ctx, cancel := context.WithTimeout(ctx, upLimit)
	defer cancel()
	for {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			return err
		}
		if resp, err := http.DefaultClient.Do(req); err == nil {
			resp.Body.Close()
			if resp.StatusCode < http.StatusInternalServerError {
				return nil
			}
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("нет ответа от %s", url)
		case <-time.After(150 * time.Millisecond):
		}
	}
}

func tail(path string) string {
	raw, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	if len(raw) > logTail {
		raw = raw[len(raw)-logTail:]
	}
	return strings.ToValidUTF8(strings.TrimSpace(string(raw)), "")
}

var passedPrefixes = []string{"BOT_LLM_", "BOT_HELPER_", "BOT_REACT_", "BOT_DAY_REPORT_", "BOT_MEETING_", "BOT_PHONE_"}

func botSetting(name string) bool {
	for _, secret := range []string{"_URL", "_TOKEN", "_KEY", "PASSWORD"} {
		if strings.HasSuffix(name, secret) {
			return false
		}
	}
	for _, prefix := range passedPrefixes {
		if strings.HasPrefix(name, prefix) {
			return true
		}
	}
	return false
}

func childEnv(dir string, shift int64, keep func(string) bool, extra ...string) []string {
	var env []string
	for _, pair := range os.Environ() {
		name, _, _ := strings.Cut(pair, "=")
		switch {
		case name == "PATH", name == "SystemRoot", name == "SSL_CERT_FILE", keep != nil && keep(name):
			env = append(env, pair)
		}
	}
	env = append(env, "HOME="+dir, "TMPDIR="+dir, "TMP="+dir, "TEMP="+dir, "EVAL_CLOCK_SHIFT="+strconv.FormatInt(shift, 10))
	return append(env, extra...)
}

func workerSetting(name string) bool {
	switch name {
	case "HTTPS_PROXY", "HTTP_PROXY", "NO_PROXY", "OPENROUTER_BASE_URL":
		return true
	}
	return botSetting(name)
}
