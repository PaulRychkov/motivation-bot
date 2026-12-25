package scenario

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

const (
	tellingStep  = 500
	stepOutShown = 700
)

type dialogCall struct {
	Name   string          `json:"name"`
	Args   json.RawMessage `json:"args"`
	Result string          `json:"result,omitempty"`
}

type dialogTurn struct {
	Say     string       `json:"say"`
	Calls   []dialogCall `json:"calls,omitempty"`
	Reply   string       `json:"reply,omitempty"`
	Order   string       `json:"order,omitempty"`
	Seconds float64      `json:"seconds,omitempty"`
	Steps   []string     `json:"steps,omitempty"`
}

type dialogFile struct {
	Name     string       `json:"name"`
	Turns    []dialogTurn `json:"turns"`
	Problems []string     `json:"problems,omitempty"`
}

func ReadDialogs(path string) ([]Scenario, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var files []dialogFile
	if err := json.Unmarshal(raw, &files); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	var out []Scenario
	for _, f := range files {
		sc := Scenario{Name: f.Name}
		for _, t := range f.Turns {
			spec := TurnSpec{Say: t.Say, ToolErrorsOK: true}
			for _, c := range t.Calls {
				spec.Ideal = append(spec.Ideal, []IdealCall{{Name: c.Name, Args: string(c.Args)}})
			}
			sc.Turns = append(sc.Turns, spec)
		}
		out = append(out, sc)
	}
	return out, nil
}

func stepTimes(steps []models.AgentStep) []string {
	var out []string
	for _, step := range steps {
		if step.DurationMs >= tellingStep {
			said := []rune(strings.Join(strings.Fields(step.Output), " "))
			out = append(out, fmt.Sprintf("+%.0f с, %.0f с, %s: %s", step.StartedAt.Sub(steps[0].StartedAt).Seconds(), float64(step.DurationMs)/1000, step.Title, string(said[:min(len(said), stepOutShown)])))
		}
	}
	return out
}

func WriteDialogs(results []Result) (string, error) {
	files := make([]dialogFile, 0, len(results))
	for _, r := range results {
		f := dialogFile{Name: r.Name, Problems: r.Problems}
		for _, t := range r.Turns {
			turn := dialogTurn{Say: t.Say, Reply: t.Reply, Order: t.Order.LastReason, Seconds: t.Elapsed.Seconds(), Steps: stepTimes(t.Steps)}
			for _, c := range t.Calls {
				args, err := json.Marshal(c.Args)
				if err != nil {
					return "", err
				}
				turn.Calls = append(turn.Calls, dialogCall{Name: c.Name, Args: args, Result: c.Result})
			}
			f.Turns = append(f.Turns, turn)
		}
		files = append(files, f)
	}
	raw, err := json.MarshalIndent(files, "", " ")
	return string(raw), err
}
