package logic

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
)

const (
	unrated       = "без оценки"
	sentLinesTold = 8
)

var ratedAs = regexp.MustCompile(`, оценка ([0-9]+(?:,[0-9]+)?) из [0-9]+`)

type SentDayReport struct {
	At       string   `json:"at"`
	Text     string   `json:"text"`
	Score    string   `json:"score"`
	ScoreNow string   `json:"score_now,omitempty"`
	Gone     []string `json:"gone,omitempty"`
	Added    []string `json:"added,omitempty"`
}

func ScoreIn(text string) string {
	if found := ratedAs.FindStringSubmatch(text); found != nil {
		return found[1] + " из " + strconv.Itoa(scoreScale)
	}
	return unrated
}

func CompareSent(at, sent, now string) SentDayReport {
	out := SentDayReport{At: at, Text: sent, Score: ScoreIn(sent)}
	if score := ScoreIn(now); score != out.Score {
		out.ScoreNow = score
		out.Gone, out.Added = linesMissing(sent, now), linesMissing(now, sent)
	}
	return out
}

func linesMissing(from, in string) []string {
	there := strings.Split(in, "\n")
	var out []string
	for _, line := range strings.Split(from, "\n") {
		if line != "" && !slices.Contains(there, line) && len(out) < sentLinesTold {
			out = append(out, line)
		}
	}
	return out
}
