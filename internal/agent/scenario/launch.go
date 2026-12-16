package scenario

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"time"
)

// LaunchOptions say where the service programs come from: a built binary, or the source checkout to build it from.
type LaunchOptions struct {
	TasksBin    string // tasks backend binary
	TasksSrc    string // or the task-planner checkout (its backend module is built)
	PomodoroBin string // pomodoro uitest-server binary
	PomodoroSrc string // or the pomodoro checkout
	Log         io.Writer
}

// Services are the tasks backend and the pomodoro uitest-server started for the scenarios, on free local ports
// with throwaway SQLite databases, so no real data is touched.
type Services struct {
	TasksURL    string
	PomodoroURL string
	dir         string
	procs       []*exec.Cmd
}

// Launch builds (if needed) and starts both services and waits until they answer.
func Launch(ctx context.Context, o LaunchOptions) (*Services, error) {
	dir, err := os.MkdirTemp("", "bot-scenario-services-*")
	if err != nil {
		return nil, err
	}
	s := &Services{dir: dir}
	fail := func(err error) (*Services, error) {
		s.Close()
		return nil, err
	}
	logw := o.Log
	if logw == nil {
		logw = io.Discard
	}

	// The services run with their temp dir as working directory, where a relative path would not resolve.
	for _, p := range []*string{&o.TasksBin, &o.PomodoroBin, &o.TasksSrc, &o.PomodoroSrc} {
		if *p != "" {
			abs, err := filepath.Abs(*p)
			if err != nil {
				return fail(err)
			}
			*p = abs
		}
	}
	tasksBin := o.TasksBin
	if tasksBin == "" {
		src := o.TasksSrc
		if _, err := os.Stat(filepath.Join(src, "backend", "go.mod")); err == nil {
			src = filepath.Join(src, "backend")
		}
		tasksBin = filepath.Join(dir, program("tasks"))
		if err := goBuild(ctx, src, "./cmd/tasks", tasksBin, logw); err != nil {
			return fail(fmt.Errorf("сборка tasks: %w", err))
		}
	}
	pomoBin := o.PomodoroBin
	pomoDir := ""
	if pomoBin == "" {
		pomoDir = o.PomodoroSrc
		pomoBin = filepath.Join(dir, program("pomodoro-uitest"))
		if err := goBuild(ctx, o.PomodoroSrc, "./cmd/uitest-server", pomoBin, logw); err != nil {
			return fail(fmt.Errorf("сборка pomodoro: %w", err))
		}
	}
	if pomoDir == "" {
		pomoDir = dir
	}

	tasksPort, err := freePort()
	if err != nil {
		return fail(err)
	}
	pomoPort, err := freePort()
	if err != nil {
		return fail(err)
	}

	tasks := exec.Command(tasksBin)
	tasks.Dir = dir
	tasks.Env = append(os.Environ(),
		"TASKS_DB_DRIVER=sqlite",
		"TASKS_DB_PATH="+filepath.Join(dir, "tasks.db"),
		"TASKS_HTTP_HOST=127.0.0.1",
		"TASKS_HTTP_PORT="+strconv.Itoa(tasksPort),
		"TASKS_TIMEZONE="+Timezone,
		"TASKS_KAFKA_BROKERS="+nowhere,
	)
	tasks.Stdout, tasks.Stderr = logw, logw
	if err := tasks.Start(); err != nil {
		return fail(fmt.Errorf("запуск tasks: %w", err))
	}
	s.procs = append(s.procs, tasks)

	pomoData := filepath.Join(dir, "pomodoro")
	pomo := exec.Command(pomoBin, "-addr", "127.0.0.1:"+strconv.Itoa(pomoPort), "-tz", Timezone, "-data", pomoData)
	pomo.Dir = pomoDir
	pomo.Stdout, pomo.Stderr = logw, logw
	if err := pomo.Start(); err != nil {
		return fail(fmt.Errorf("запуск pomodoro: %w", err))
	}
	s.procs = append(s.procs, pomo)

	s.TasksURL = "http://127.0.0.1:" + strconv.Itoa(tasksPort)
	s.PomodoroURL = "http://127.0.0.1:" + strconv.Itoa(pomoPort)
	if err := waitUp(ctx, s.TasksURL+"/api/v1/tasks"); err != nil {
		return fail(fmt.Errorf("tasks не поднялся: %w", err))
	}
	if err := waitUp(ctx, s.PomodoroURL+"/api/v1/state"); err != nil {
		return fail(fmt.Errorf("pomodoro не поднялся: %w", err))
	}
	return s, nil
}

// Close stops the services and removes their data.
func (s *Services) Close() {
	for _, p := range s.procs {
		if p.Process != nil {
			_ = p.Process.Kill()
			_ = p.Wait()
		}
	}
	_ = os.RemoveAll(s.dir)
}

func program(name string) string {
	if runtime.GOOS == "windows" {
		return name + ".exe"
	}
	return name
}

func goBuild(ctx context.Context, dir, pkg, out string, logw io.Writer) error {
	if dir == "" {
		return fmt.Errorf("не указан ни бинарник, ни исходники")
	}
	cmd := exec.CommandContext(ctx, "go", "build", "-o", out, pkg)
	cmd.Dir = dir
	cmd.Stdout, cmd.Stderr = logw, logw
	return cmd.Run()
}

func freePort() (int, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port, nil
}

func waitUp(ctx context.Context, url string) error {
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		resp, err := http.DefaultClient.Do(req)
		if err == nil {
			resp.Body.Close()
			if resp.StatusCode < 500 {
				return nil
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(200 * time.Millisecond):
		}
	}
	return fmt.Errorf("нет ответа от %s", url)
}
