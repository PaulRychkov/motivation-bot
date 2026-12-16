package logic

import (
	"encoding/json"
	"strings"
)

type dayReportRun struct {
	Report   any    `json:"day_report"`
	Good     string `json:"good"`
	Bad      string `json:"bad"`
	Tomorrow string `json:"tomorrow"`
	Headline string `json:"headline"`
}

func DayReportRunData(report any) json.RawMessage {
	if report == nil {
		return nil
	}
	raw, err := json.Marshal(report)
	if err != nil {
		return nil
	}
	var conclusions struct {
		Review DayReview `json:"review"`
	}
	if err := json.Unmarshal(raw, &conclusions); err != nil {
		return nil
	}
	review := conclusions.Review
	out, err := json.Marshal(dayReportRun{
		Report:   json.RawMessage(raw),
		Good:     strings.Join(review.Good, "\n"),
		Bad:      strings.Join(review.Bad, "\n"),
		Tomorrow: review.Tomorrow,
		Headline: review.Headline,
	})
	if err != nil {
		return nil
	}
	return out
}
