package main

import (
	"bufio"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/PaulRychkov/motivation-bot/internal/config"
)

type options struct {
	world       string
	cases       string
	category    string
	id          string
	limit       int
	out         string
	photos      string
	tasksBin    string
	pomodoroBin string
	build       string
	parallel    int
	retries     int
	dry         bool
	keep        bool
	turnTimeout time.Duration
	limits      limits
}

type runner struct {
	options
	meta    Meta
	cutoff  time.Time
	model   string
	self    string
	gateway *gateway

	mu      sync.Mutex
	results *os.File
}

type summary struct {
	Model        string   `json:"model"`
	Build        string   `json:"build,omitempty"`
	Dry          bool     `json:"dry,omitempty"`
	Selected     int      `json:"selected"`
	DoneBefore   int      `json:"done_before"`
	Played       int      `json:"played"`
	Failed       []string `json:"failed,omitempty"`
	NotStarted   int      `json:"not_started"`
	Stopped      string   `json:"stopped,omitempty"`
	Turns        int      `json:"turns"`
	Unanswered   int      `json:"turns_without_answer"`
	Seconds      float64  `json:"wall_seconds"`
	TurnSeconds  float64  `json:"mean_turn_seconds"`
	Usage        Usage    `json:"usage"`
	Before       *credits `json:"credits_before,omitempty"`
	After        *credits `json:"credits_after,omitempty"`
	Spent        float64  `json:"token_pass_spent"`
	SpentPerTurn float64  `json:"token_pass_per_turn"`
	MemoryPeakMB int64    `json:"memory_peak_mb,omitempty"`
}

func memoryPeakMB() int64 {
	raw, err := os.ReadFile("/sys/fs/cgroup/memory.peak")
	if err != nil {
		return 0
	}
	bytes, err := strconv.ParseInt(strings.TrimSpace(string(raw)), 10, 64)
	if err != nil {
		return 0
	}
	return bytes >> 20
}

func runCases(args []string) error {
	o := options{}
	flags := flag.NewFlagSet("run", flag.ExitOnError)
	flags.StringVar(&o.world, "world", "", "snapshot directory (bot.db, tasks.db, pomodoro.db, meta.json)")
	flags.StringVar(&o.cases, "cases", "", "case files or directories, comma separated")
	flags.StringVar(&o.category, "category", "", "only these categories or case file names, comma separated")
	flags.StringVar(&o.id, "id", "", "only these ids, comma separated, a trailing * matches a prefix")
	flags.IntVar(&o.limit, "limit", 0, "at most this many cases")
	flags.StringVar(&o.out, "out", "", "results directory; finished cases in it are not played again")
	flags.StringVar(&o.photos, "photos", "", "directory with the photos of the cases")
	flags.StringVar(&o.tasksBin, "tasks-bin", "", "tasks backend built with the clock overlay")
	flags.StringVar(&o.pomodoroBin, "pomodoro-bin", "", "pomodoro stand server built with the clock overlay")
	flags.IntVar(&o.parallel, "parallel", 3, "cases played at once")
	flags.IntVar(&o.retries, "retries", 1, "times a held answer is asked again, as core does later")
	flags.StringVar(&o.build, "build", "", "label of the sources the programs were built from, kept with every result")
	flags.BoolVar(&o.dry, "dry", false, "no model: a scripted answer, to check the stand itself")
	flags.BoolVar(&o.keep, "keep", false, "keep the working copy of every case")
	flags.DurationVar(&o.turnTimeout, "turn-timeout", 8*time.Minute, "limit of one turn")
	flags.Float64Var(&o.limits.budget, "budget", 0.1, "stop after the run spent this much of the Token Pass")
	flags.Float64Var(&o.limits.reserve, "reserve", 0.5, "never go below this Token Pass remainder")
	flags.Float64Var(&o.limits.windowReserve, "window-reserve", 0.25, "leave this much of the 5 hour window to the live bot")
	if err := flags.Parse(args); err != nil {
		return err
	}
	for name, value := range map[string]string{"world": o.world, "cases": o.cases, "out": o.out, "tasks-bin": o.tasksBin, "pomodoro-bin": o.pomodoroBin} {
		if value == "" {
			return fmt.Errorf("нужен -%s", name)
		}
	}
	for _, p := range []*string{&o.world, &o.out, &o.photos, &o.tasksBin, &o.pomodoroBin} {
		if *p != "" {
			abs, err := filepath.Abs(*p)
			if err != nil {
				return err
			}
			*p = abs
		}
	}

	r := &runner{options: o}
	if err := readJSON(filepath.Join(o.world, "meta.json"), &r.meta); err != nil {
		return fmt.Errorf("снимок: %w", err)
	}
	var err error
	if r.cutoff, err = parseMoment(r.meta.Cutoff); err != nil {
		return err
	}
	if r.self, err = os.Executable(); err != nil {
		return err
	}
	all, err := loadCases(splitList(o.cases))
	if err != nil {
		return err
	}
	picked := pickCases(all, o.category, o.id, o.limit)
	if len(picked) == 0 {
		return fmt.Errorf("под отбор не попал ни один случай из %d", len(all))
	}
	if err := os.MkdirAll(filepath.Join(o.out, "text"), 0o755); err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	cfg := config.Load()
	r.model = "dry"
	if !o.dry {
		r.model = cfg.LLMModel
	}
	done, err := finished(filepath.Join(o.out, "results.jsonl"), r.model)
	if err != nil {
		return err
	}
	var queue []Case
	stale := 0
	for _, c := range picked {
		before, ok := done[c.ID]
		if !ok || before.hash != c.hash() {
			queue = append(queue, c)
		} else if before.build != o.build {
			stale++
		}
	}
	if stale > 0 {
		fmt.Printf("внимание: %d готовых случаев сыграны другой сборкой и не повторяются; сыграть заново: --fresh или другое --name\n", stale)
	}

	if !o.dry && len(queue) > 0 && cfg.OpenRouterAPIKey == "" {
		return fmt.Errorf("нет OPENROUTER_API_KEY в окружении (или -dry)")
	}
	r.gateway = newGateway(cfg.OpenRouterBaseURL, cfg.OpenRouterAPIKey, o.limits)
	r.gateway.dry = o.dry || len(queue) == 0
	if r.gateway.tape, err = openTape(filepath.Join(o.out, "judge.jsonl")); err != nil {
		return err
	}
	defer r.gateway.tape.close()
	if err := r.gateway.start(ctx); err != nil {
		return err
	}
	defer r.gateway.close()
	if !r.gateway.dry {
		fmt.Printf("Token Pass до прогона: %.4f, окно %.3f из %.3f, предел прогона %.4f\n",
			r.gateway.before.Remaining, r.gateway.before.WindowUsed, r.gateway.before.WindowLimit, o.limits.budget)
	}
	if r.results, err = openResults(filepath.Join(o.out, "results.jsonl")); err != nil {
		return err
	}
	defer r.results.Close()

	fmt.Printf("модель %s, снимок на %s, случаев %d, уже готово %d, параллельно %d\n", r.model, r.meta.Cutoff, len(picked), len(picked)-len(queue), o.parallel)
	sum := summary{Model: r.model, Build: o.build, Dry: o.dry, Selected: len(picked), DoneBefore: len(picked) - len(queue)}
	started := time.Now()
	var turnSeconds float64
	var wait sync.WaitGroup
	var count sync.Mutex
	slots := make(chan struct{}, max(1, o.parallel))
	number := 0
	for _, c := range queue {
		slots <- struct{}{}
		if ctx.Err() != nil || r.stopReason() != "" {
			<-slots
			break
		}
		wait.Add(1)
		go func(c Case) {
			defer wait.Done()
			defer func() { <-slots }()
			res := r.playIsolated(ctx, c)
			if ctx.Err() != nil && res.Status != statusOK {
				return
			}
			if err := r.save(res); err != nil {
				fmt.Fprintln(os.Stderr, "результат не записан:", err)
			}
			count.Lock()
			defer count.Unlock()
			number++
			sum.Played++
			if res.Status != statusOK {
				sum.Failed = append(sum.Failed, res.ID)
			}
			sum.Usage.add(res.Totals)
			for _, t := range res.Turns {
				sum.Turns++
				turnSeconds += t.Seconds
				if !answered(t) {
					sum.Unanswered++
				}
			}
			fmt.Printf("[%d/%d] %-16s %-6s ходов %d, %.0f с, вызовов %d, $%.4f %s\n", number, len(queue), res.ID, res.Status, len(res.Turns), res.Seconds, res.Totals.ModelCalls, res.Totals.CostUSD, oneLine(res.Error, 200))
		}(c)
	}
	wait.Wait()

	sum.NotStarted = len(queue) - sum.Played
	sum.Seconds = time.Since(started).Seconds()
	sum.MemoryPeakMB = memoryPeakMB()
	if sum.Turns > 0 {
		sum.TurnSeconds = turnSeconds / float64(sum.Turns)
	}
	if !r.gateway.dry {
		time.Sleep(creditsStale)
		r.gateway.refresh(context.Background())
		before, after, _ := r.gateway.spent()
		sum.Before, sum.After, sum.Stopped = &before, &after, r.gateway.stopped()
		sum.Spent = before.Remaining - after.Remaining
		if sum.Turns > 0 {
			sum.SpentPerTurn = sum.Spent / float64(sum.Turns)
		}
		fmt.Printf("Token Pass после: %.4f, потрачено за прогон %.4f (по ответам модели $%.4f)\n", after.Remaining, sum.Spent, sum.Usage.CostUSD)
		if sum.Stopped != "" {
			fmt.Println("остановлено:", sum.Stopped)
		}
	}
	if err := writeJSON(filepath.Join(o.out, "summary.json"), sum); err != nil {
		return err
	}
	if err := collectText(o.out, all); err != nil {
		return err
	}
	fmt.Printf("сыграно %d, не удалось %d, не начато %d, ходов %d (без ответа %d), %.0f с, память до %d МБ\n",
		sum.Played, len(sum.Failed), sum.NotStarted, sum.Turns, sum.Unanswered, sum.Seconds, sum.MemoryPeakMB)
	return nil
}

func answered(t TurnResult) bool {
	for _, m := range t.Messages {
		if m.Role == "assistant" && !m.Deleted {
			return true
		}
	}
	return false
}

func (r *runner) stopReason() string {
	return r.gateway.stopped()
}

type earlier struct {
	hash  string
	build string
}

func finished(path, model string) (map[string]earlier, error) {
	done := map[string]earlier{}
	file, err := os.Open(path)
	if os.IsNotExist(err) {
		return done, nil
	}
	if err != nil {
		return nil, err
	}
	defer file.Close()
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 1<<20), 64<<20)
	for scanner.Scan() {
		var res struct {
			ID     string `json:"id"`
			Status string `json:"status"`
			Model  string `json:"model"`
			Hash   string `json:"case_hash"`
			Build  string `json:"build"`
		}
		if json.Unmarshal(scanner.Bytes(), &res) == nil && res.Status == statusOK && res.Model == model {
			done[res.ID] = earlier{hash: res.Hash, build: res.Build}
		}
	}
	return done, scanner.Err()
}

func openResults(path string) (*os.File, error) {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR|os.O_APPEND, 0o644)
	if err != nil {
		return nil, err
	}
	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if info.Size() > 0 {
		last := make([]byte, 1)
		if _, err := file.ReadAt(last, info.Size()-1); err != nil {
			return nil, err
		}
		if last[0] != '\n' {
			if _, err := file.WriteString("\n"); err != nil {
				return nil, err
			}
		}
	}
	return file, nil
}

func (r *runner) save(res Result) error {
	line, err := json.Marshal(res)
	if err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, err := r.results.Write(append(line, '\n')); err != nil {
		return err
	}
	if err := r.results.Sync(); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(r.out, "text", res.ID+".txt"), []byte(render(res)), 0o644)
}

func collectText(out string, all []Case) error {
	byFile := map[string][]string{}
	for _, c := range all {
		raw, err := os.ReadFile(filepath.Join(out, "text", c.ID+".txt"))
		if err != nil {
			continue
		}
		byFile[c.File] = append(byFile[c.File], string(raw))
	}
	names := make([]string, 0, len(byFile))
	for name := range byFile {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if err := os.WriteFile(filepath.Join(out, "read-"+name+".txt"), []byte(strings.Join(byFile[name], "\n")), 0o644); err != nil {
			return err
		}
	}
	return nil
}

func (r *runner) playIsolated(ctx context.Context, c Case) (res Result) {
	started := time.Now()
	at := r.cutoff
	if c.At != "" {
		at, _ = parseMoment(c.At)
	}
	res = Result{ID: c.ID, Hash: c.hash(), Category: c.Category, File: c.File, At: at.Format(momentLayout), Status: statusFailed, Model: r.model, Build: r.build, Dry: r.dry, Want: c.Want, Never: c.Never}
	defer func() {
		res.Seconds = time.Since(started).Seconds()
		res.Totals = r.gateway.usageOf(c.ID)
		tools := 0
		for _, t := range res.Turns {
			tools += t.Usage.ToolCalls
		}
		res.Totals.ToolCalls = tools
	}()
	fail := func(err error) Result {
		res.Error = err.Error()
		return res
	}

	root := filepath.Join(r.out, "work")
	if err := os.MkdirAll(root, 0o755); err != nil {
		return fail(err)
	}
	dir, err := os.MkdirTemp(root, c.ID+"-")
	if err != nil {
		return fail(err)
	}
	if !r.keep {
		defer os.RemoveAll(dir)
	}
	core, tasks, pomodoro := filepath.Join(dir, "bot.db"), filepath.Join(dir, "tasks.db"), filepath.Join(dir, "pomodoro.db")
	for _, path := range []string{core, tasks, pomodoro} {
		if err := copyFile(filepath.Join(r.world, filepath.Base(path)), path); err != nil {
			return fail(err)
		}
	}
	if at.Before(r.cutoff) {
		if err := trimWorld(core, tasks, pomodoro, at); err != nil {
			return fail(err)
		}
	}

	shift := int64(time.Until(at).Round(time.Second).Seconds())
	tasksAddr, tasksPort, err := freeAddress()
	if err != nil {
		return fail(err)
	}
	tasksProc, err := startProcess(dir, "tasks", childEnv(dir, shift, nil,
		"TASKS_DB_DRIVER=sqlite", "TASKS_DB_PATH="+tasks, "TASKS_HTTP_HOST=127.0.0.1", fmt.Sprintf("TASKS_HTTP_PORT=%d", tasksPort),
		"TASKS_TIMEZONE="+r.meta.Zone, "TASKS_KAFKA_BROKERS=127.0.0.1:1", "TASKS_SYNC_URL="), r.tasksBin)
	if err != nil {
		return fail(err)
	}
	defer tasksProc.stop()
	tasksURL := "http://" + tasksAddr
	if err := waitUp(ctx, tasksURL+"/api/v1/tasks"); err != nil {
		return fail(fmt.Errorf("tasks: %w\n%s", err, tail(filepath.Join(dir, "tasks.log"))))
	}
	pomodoroAddr, _, err := freeAddress()
	if err != nil {
		return fail(err)
	}
	pomodoroProc, err := startProcess(dir, "pomodoro", childEnv(dir, shift, nil), r.pomodoroBin,
		"-addr", pomodoroAddr, "-db", pomodoro, "-tasks", tasksURL, "-tz", r.meta.Zone)
	if err != nil {
		return fail(err)
	}
	defer pomodoroProc.stop()
	pomodoroURL := "http://" + pomodoroAddr
	if err := waitUp(ctx, pomodoroURL+"/healthz"); err != nil {
		return fail(fmt.Errorf("pomodoro: %w\n%s", err, tail(filepath.Join(dir, "pomodoro.log"))))
	}

	job := Job{
		Case: c, Now: at, ChatID: r.meta.ChatID, CoreDB: core, TasksDB: tasks, PomodoroDB: pomodoro, TasksURL: tasksURL, PomodoroURL: pomodoroURL,
		Photos: r.photos, Retries: r.retries, Dry: r.dry, TurnTimeout: r.turnTimeout,
	}
	job.GatewayURL = r.gateway.caseURL(c.ID)
	if err := writeJSON(filepath.Join(dir, "job.json"), job); err != nil {
		return fail(err)
	}
	limit, cancel := context.WithTimeout(ctx, time.Duration(len(c.Turns))*r.turnTimeout+2*time.Minute)
	defer cancel()
	log, err := os.Create(filepath.Join(dir, "worker.log"))
	if err != nil {
		return fail(err)
	}
	defer log.Close()
	cmd := exec.CommandContext(limit, r.self, "case", dir)
	cmd.Dir, cmd.Env, cmd.Stdout, cmd.Stderr = dir, childEnv(dir, shift, workerSetting), log, log
	runErr := cmd.Run()

	var played Result
	if err := readJSON(filepath.Join(dir, "result.json"), &played); err != nil {
		return fail(fmt.Errorf("случай не доигран: %v\n%s", runErr, tail(filepath.Join(dir, "worker.log"))))
	}
	res.Turns, res.Dialog, res.Changed, res.Warnings, res.Status, res.Error = played.Turns, played.Dialog, played.Changed, played.Warnings, played.Status, played.Error
	if res.Status == statusOK {
		refused := r.gateway.usageOf(c.ID).Refused
		for _, t := range res.Turns {
			if !answered(t) && len(refused) > 0 {
				res.Status, res.Error = statusFailed, fmt.Sprintf("модель отказывала (%v) и ход остался без ответа; %s", refused, r.stopReason())
				break
			}
		}
		if reason := r.stopReason(); reason != "" && refused["limit"] > 0 {
			res.Status, res.Error = statusFailed, reason
		}
	}
	return res
}
