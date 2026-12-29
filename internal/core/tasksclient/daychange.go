package tasksclient

import (
	"slices"
	"strings"
)

const (
	DayChangeSource = "day_change"
	skippedStatus   = "skipped"
)

func DayChangeID(ruleID, date string) string {
	return ruleID + ":" + date
}

func ChangedDay(source, externalID string) (ruleID, date string, ok bool) {
	if source != DayChangeSource {
		return "", "", false
	}
	return strings.Cut(externalID, ":")
}

func Replaces(occ map[string]any) (ruleID, date string, ok bool) {
	task, _ := occ["task"].(map[string]any)
	source, _ := task["source"].(string)
	externalID, _ := task["external_id"].(string)
	return ChangedDay(source, externalID)
}

func withoutReplaced(occs []map[string]any) []map[string]any {
	replaced := map[string]bool{}
	for _, occ := range occs {
		if ruleID, date, ok := Replaces(occ); ok && dayOf(occ) == date {
			replaced[DayChangeID(ruleID, date)] = true
		}
	}
	return slices.DeleteFunc(occs, func(occ map[string]any) bool {
		status, _ := occ["status"].(string)
		taskID, _ := occ["task_id"].(string)
		return status == skippedStatus && replaced[DayChangeID(taskID, dayOf(occ))]
	})
}

func dayOf(occ map[string]any) string {
	date, _ := occ["date"].(string)
	return date[:min(len(date), len("2006-01-02"))]
}
