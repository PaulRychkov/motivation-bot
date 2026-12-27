package skills

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"path"
	"sort"
	"strings"

	"github.com/PaulRychkov/motivation-bot/internal/agent/tools"
)

const OpenTool = "open_skill"

type Skill struct {
	Name  string
	About string
	Body  string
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
		if key, value, _ := strings.Cut(line, ":"); strings.TrimSpace(key) == "about" {
			s.About = strings.TrimSpace(value)
		}
	}
	if s.About == "" || s.Body == "" {
		return s, fmt.Errorf("нужны about и текст")
	}
	return s, nil
}

func (l *Library) find(name string) (Skill, bool) {
	name = strings.ToLower(strings.TrimSpace(name))
	for _, s := range l.skills {
		if s.Name == name {
			return s, true
		}
	}
	return Skill{}, false
}

func (l *Library) Catalog() string {
	var b strings.Builder
	for _, s := range l.skills {
		fmt.Fprintf(&b, "- %s — %s\n", s.Name, s.About)
	}
	return b.String()
}

func (l *Library) names() []string {
	out := make([]string, len(l.skills))
	for i, s := range l.skills {
		out[i] = s.Name
	}
	return out
}

func (l *Library) Tools() *tools.Static {
	to := tools.NewStatic()
	to.Add(OpenTool,
		"Открыть навык — подробные правила одного дела. Открывай только тот, что нужен для этой просьбы; инструменты доступны и без него.",
		map[string]any{
			"type": "object", "required": []string{"name"},
			"properties": map[string]any{"name": map[string]any{"type": "string", "enum": l.names()}},
		},
		func(_ context.Context, args json.RawMessage) (string, error) {
			var in struct {
				Name string `json:"name"`
			}
			if err := json.Unmarshal(args, &in); err != nil {
				return "", fmt.Errorf("невалидные аргументы: %w", err)
			}
			s, ok := l.find(in.Name)
			if !ok {
				return "", fmt.Errorf("нет навыка %q; есть:\n%s", in.Name, l.Catalog())
			}
			return s.Body, nil
		})
	return to
}
