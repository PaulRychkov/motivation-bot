package skills

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"path"
	"slices"
	"sort"
	"strings"
	"sync"
	"unicode"

	"github.com/PaulRychkov/motivation-bot/internal/agent/openrouter"
	"github.com/PaulRychkov/motivation-bot/internal/agent/tools"
)

const OpenTool = "open_skill"

type Skill struct {
	Name     string
	About    string
	Triggers []string
	Tools    []string
	Spoken   []string
	Body     string
}

func (s Skill) owns(tool string) bool { return covers(s.Tools, tool) }

func (s Skill) needsWords(tool string) bool { return covers(s.Spoken, tool) }

func covers(patterns []string, tool string) bool {
	for _, pattern := range patterns {
		if prefix, ok := strings.CutSuffix(pattern, "*"); ok {
			if strings.HasPrefix(tool, prefix) {
				return true
			}
		} else if pattern == tool {
			return true
		}
	}
	return false
}

func (s Skill) matches(words []string, text string) bool {
	for _, trigger := range s.Triggers {
		if strings.Contains(trigger, " ") {
			if strings.Contains(text, trigger) {
				return true
			}
			continue
		}
		whole, exact := strings.CutSuffix(trigger, "=")
		for _, w := range words {
			if w == whole || !exact && strings.HasPrefix(w, trigger) {
				return true
			}
		}
	}
	return false
}

type Library struct {
	skills []Skill
}

func Load(fsys fs.FS) (*Library, error) {
	files, err := fs.Glob(fsys, "*.md")
	if err != nil {
		return nil, err
	}
	sort.Strings(files)
	lib := &Library{}
	for _, file := range files {
		raw, err := fs.ReadFile(fsys, file)
		if err != nil {
			return nil, err
		}
		skill, err := parse(strings.TrimSuffix(path.Base(file), ".md"), string(raw))
		if err != nil {
			return nil, fmt.Errorf("скилл %s: %w", file, err)
		}
		lib.skills = append(lib.skills, skill)
	}
	return lib, nil
}

func parse(name, raw string) (Skill, error) {
	raw = strings.ReplaceAll(raw, "\r\n", "\n")
	head, body, ok := strings.Cut(strings.TrimPrefix(raw, "---\n"), "\n---\n")
	if !ok || !strings.HasPrefix(raw, "---\n") {
		return Skill{}, fmt.Errorf("нет заголовка между строками ---")
	}
	s := Skill{Name: name, Body: strings.TrimSpace(body)}
	for _, line := range strings.Split(head, "\n") {
		key, value, _ := strings.Cut(line, ":")
		value = strings.TrimSpace(value)
		switch strings.TrimSpace(key) {
		case "about":
			s.About = value
		case "triggers":
			s.Triggers = list(strings.ReplaceAll(strings.ToLower(value), "ё", "е"))
		case "tools":
			s.Tools = list(value)
		case "spoken":
			s.Spoken = list(value)
		}
	}
	if s.About == "" || s.Body == "" {
		return s, fmt.Errorf("нужны about и текст")
	}
	return s, nil
}

func list(value string) []string {
	var out []string
	for _, v := range strings.Split(value, ",") {
		if v = strings.TrimSpace(v); v != "" {
			out = append(out, v)
		}
	}
	return out
}

func (l *Library) Match(texts ...string) []string {
	var out []string
	for _, s := range l.skills {
		for _, text := range texts {
			text = strings.ReplaceAll(strings.ToLower(text), "ё", "е")
			words := strings.FieldsFunc(text, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
			if s.matches(words, text) {
				out = append(out, s.Name)
				break
			}
		}
	}
	return out
}

func (l *Library) With(open []string, tool string) []string {
	for _, s := range l.skills {
		if s.owns(tool) && !slices.Contains(open, s.Name) {
			open = append(open, s.Name)
		}
	}
	return open
}

func (l *Library) find(name string) (Skill, bool) {
	for _, s := range l.skills {
		if s.Name == name {
			return s, true
		}
	}
	return Skill{}, false
}

func (l *Library) Text(names []string) string {
	var b strings.Builder
	for _, name := range names {
		if s, ok := l.find(name); ok {
			b.WriteString("\n\n" + s.Body)
		}
	}
	return b.String()
}

func (l *Library) Catalog(open []string) string {
	opened := set(open)
	var b strings.Builder
	for _, s := range l.skills {
		if !opened[s.Name] {
			fmt.Fprintf(&b, "- %s — %s\n", s.Name, s.About)
		}
	}
	return b.String()
}

type Box struct {
	OnOpen func(skill, tool string)

	lib    *Library
	src    tools.Source
	mu     sync.Mutex
	opened map[string]bool
	spoken map[string]bool
}

func (l *Library) Box(src tools.Source, open, spoken []string) *Box {
	return &Box{lib: l, src: src, opened: set(open), spoken: set(spoken)}
}

func set(names []string) map[string]bool {
	out := map[string]bool{}
	for _, name := range names {
		out[name] = true
	}
	return out
}

func (b *Box) owner(tool string) (Skill, bool) {
	var owner Skill
	found := false
	for _, s := range b.lib.skills {
		if !s.owns(tool) {
			continue
		}
		if b.opened[s.Name] {
			return s, true
		}
		if !found {
			owner, found = s, true
		}
	}
	return owner, found
}

func (b *Box) Definitions(ctx context.Context) []openrouter.Tool {
	b.mu.Lock()
	defer b.mu.Unlock()
	var out []openrouter.Tool
	for _, d := range b.src.Definitions(ctx) {
		if s, owned := b.owner(d.Function.Name); !owned || b.opened[s.Name] {
			out = append(out, d)
		}
	}
	var closed []string
	for _, s := range b.lib.skills {
		if !b.opened[s.Name] {
			closed = append(closed, s.Name)
		}
	}
	if len(closed) > 0 {
		out = append(out, openrouter.Tool{Type: "function", Function: openrouter.ToolFunction{
			Name:        OpenTool,
			Description: "Открыть скилл: получить его правила и инструменты. Вызывай, когда для просьбы не хватает инструментов. " + strings.ReplaceAll(strings.TrimSpace(b.lib.Catalog(b.names())), "\n", "; "),
			Parameters: map[string]any{
				"type": "object", "required": []string{"name"},
				"properties": map[string]any{"name": map[string]any{"type": "string", "enum": closed}},
			},
		}})
	}
	return out
}

func (b *Box) names() []string {
	var out []string
	for name := range b.opened {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

func (b *Box) Names(ctx context.Context) []string {
	out := []string{OpenTool}
	for _, d := range b.src.Definitions(ctx) {
		out = append(out, d.Function.Name)
	}
	return out
}

func (b *Box) Execute(ctx context.Context, name string, args json.RawMessage) (string, bool, error) {
	if name == OpenTool {
		out, err := b.open(args)
		return out, true, err
	}
	b.mu.Lock()
	var opened string
	s, owned := b.owner(name)
	if owned && s.needsWords(name) && !b.spoken[s.Name] {
		b.mu.Unlock()
		return "", true, fmt.Errorf("в последних сообщениях Павла нет речи про «%s», форма не показана: ответь на то, о чём он написал", s.Name)
	}
	if owned && !b.opened[s.Name] {
		b.opened[s.Name] = true
		opened = s.Name
	}
	b.mu.Unlock()
	if opened != "" && b.OnOpen != nil {
		b.OnOpen(opened, name)
	}
	return b.src.Execute(ctx, name, args)
}

func (b *Box) open(args json.RawMessage) (string, error) {
	var in struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return "", fmt.Errorf("невалидные аргументы: %w", err)
	}
	s, ok := b.lib.find(strings.ToLower(strings.TrimSpace(in.Name)))
	if !ok {
		return "", fmt.Errorf("нет скилла %q; есть:\n%s", in.Name, b.lib.Catalog(nil))
	}
	b.mu.Lock()
	b.opened[s.Name] = true
	b.mu.Unlock()
	return s.Body, nil
}
