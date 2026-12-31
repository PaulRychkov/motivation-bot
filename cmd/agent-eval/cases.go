package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"
)

const (
	zoneName     = "Asia/Qyzylorda"
	momentLayout = "2006-01-02 15:04"
)

type CaseTurn struct {
	Say    string            `json:"say"`
	Photos []string          `json:"photos,omitempty"`
	Arrive []json.RawMessage `json:"arrive,omitempty"`
}

type Case struct {
	ID       string     `json:"id"`
	Category string     `json:"category"`
	At       string     `json:"at,omitempty"`
	Turns    []CaseTurn `json:"turns"`
	Want     []string   `json:"want,omitempty"`
	Never    []string   `json:"never,omitempty"`
	File     string     `json:"file,omitempty"`
}

type Meta struct {
	Cutoff  string         `json:"cutoff"`
	Zone    string         `json:"zone"`
	ChatID  int64          `json:"chat_id"`
	BuiltAt string         `json:"built_at"`
	Rows    map[string]int `json:"rows"`
}

func zone() *time.Location {
	loc, err := time.LoadLocation(zoneName)
	if err != nil {
		return time.FixedZone("+05", 5*3600)
	}
	return loc
}

func parseMoment(value string) (time.Time, error) {
	t, err := time.ParseInLocation(momentLayout, strings.TrimSpace(value), zone())
	if err != nil {
		return t, fmt.Errorf("время %q: нужно %q", value, momentLayout)
	}
	return t, nil
}

func readJSON(path string, into any) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(bytes.TrimPrefix(raw, []byte("\xef\xbb\xbf")), into); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	return nil
}

func writeJSON(path string, value any) error {
	raw, err := json.MarshalIndent(value, "", " ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, raw, 0o644)
}

func loadCases(paths []string) ([]Case, error) {
	var files []string
	for _, p := range paths {
		info, err := os.Stat(p)
		if err != nil {
			return nil, err
		}
		if !info.IsDir() {
			files = append(files, p)
			continue
		}
		inside, err := filepath.Glob(filepath.Join(p, "*.json"))
		if err != nil {
			return nil, err
		}
		sort.Strings(inside)
		files = append(files, inside...)
	}
	var all []Case
	seen := map[string]string{}
	for _, f := range files {
		var cases []Case
		if err := readJSON(f, &cases); err != nil {
			return nil, err
		}
		for _, c := range cases {
			c.File = strings.TrimSuffix(filepath.Base(f), ".json")
			if c.ID == "" || len(c.Turns) == 0 {
				return nil, fmt.Errorf("%s: у случая нужны id и turns", f)
			}
			if where, dup := seen[c.ID]; dup {
				return nil, fmt.Errorf("id %q есть и в %s, и в %s", c.ID, where, f)
			}
			if c.At != "" {
				if _, err := parseMoment(c.At); err != nil {
					return nil, fmt.Errorf("%s %s: %w", f, c.ID, err)
				}
			}
			seen[c.ID] = f
			all = append(all, c)
		}
	}
	return all, nil
}

func splitList(value string) []string {
	var out []string
	for _, part := range strings.Split(value, ",") {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return out
}

func (c Case) hash() string {
	raw, _ := json.Marshal(struct {
		At    string
		Turns []CaseTurn
	}{c.At, c.Turns})
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:8])
}

func matchesID(id string, wanted []string) bool {
	return slices.ContainsFunc(wanted, func(w string) bool {
		if prefix, wild := strings.CutSuffix(w, "*"); wild {
			return strings.HasPrefix(id, prefix)
		}
		return id == w
	})
}

func pickCases(all []Case, categories, ids string, limit int) []Case {
	wantCategory, wantID := splitList(categories), splitList(ids)
	var out []Case
	for _, c := range all {
		if len(wantCategory) > 0 && !slices.Contains(wantCategory, c.Category) && !slices.Contains(wantCategory, c.File) {
			continue
		}
		if len(wantID) > 0 && !matchesID(c.ID, wantID) {
			continue
		}
		out = append(out, c)
	}
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out
}
