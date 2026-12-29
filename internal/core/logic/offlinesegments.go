package logic

import (
	"sort"
	"strings"
	"time"
)

const (
	OfflineCategorySport = "sport"
	OfflineCategoryOther = "other"

	offlineMinSegment = time.Minute
)

type OfflineSegment struct {
	StartedAt time.Time `json:"started_at"`
	EndedAt   time.Time `json:"ended_at"`
	Kind      string    `json:"kind"`
	Category  string    `json:"category"`
	Activity  string    `json:"activity"`
	Topic     string    `json:"topic,omitempty"`
	Detail    string    `json:"detail,omitempty"`
	TaskID    string    `json:"task_external_id,omitempty"`
}

type offlineCandidate struct {
	segment OfflineSegment
	rank    int
}

var offlineRank = map[string]int{PhaseSourceWorkout: 0, PhaseSourceConfirmed: 2, PhaseSourceEndOnly: 2, PhaseSourceAssumed: 3, PhaseSourceChain: 3}

func (d EventDay) OfflineSegments(to time.Time) []OfflineSegment {
	var candidates []offlineCandidate
	matched := map[string]bool{}
	for _, p := range d.Phases {
		if p.Source == PhaseSourceWorkout {
			matched[workoutKey(p.Start, p.End)] = true
		}
		e, ok := d.event(p.TaskID)
		if p.Open || !ok || e.RequiresPomodoro {
			continue
		}
		category := OfflineCategoryOther
		if e.Measured() || IsSportTitle(e.Title) {
			category = OfflineCategorySport
		}
		candidates = append(candidates, offlineCandidate{rank: offlineRank[p.Source], segment: OfflineSegment{
			StartedAt: p.Start, EndedAt: p.End,
			Kind: p.ActivityKind, Category: category, Activity: p.Title,
			Detail: d.offlineDetail(p), TaskID: p.TaskID,
		}})
	}
	for _, w := range d.Workouts {
		if w.Kind != PhoneWorkout || matched[workoutKey(w.Start, w.End)] {
			continue
		}
		candidates = append(candidates, offlineCandidate{rank: 1, segment: OfflineSegment{
			StartedAt: w.Start, EndedAt: w.End,
			Kind: ActivityUseful, Category: OfflineCategorySport, Activity: "Тренировка",
			Topic: workoutTopic(w), Detail: "Тренировка по данным браслета",
		}})
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		a, b := candidates[i], candidates[j]
		if a.rank != b.rank {
			return a.rank < b.rank
		}
		return a.segment.StartedAt.Before(b.segment.StartedAt)
	})
	var out []OfflineSegment
	for _, c := range candidates {
		seg, ok := c.segment.clip(d.Day, to)
		if !ok {
			continue
		}
		out = append(out, seg.without(out)...)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].StartedAt.Before(out[j].StartedAt) })
	for i := range out {
		out[i].StartedAt, out[i].EndedAt = out[i].StartedAt.UTC(), out[i].EndedAt.UTC()
	}
	return out
}

func workoutKey(start, end time.Time) string {
	return start.UTC().Format(time.RFC3339) + "|" + end.UTC().Format(time.RFC3339)
}

func workoutTopic(w HealthSession) string {
	if title, ok := exerciseTitles[w.Exercise]; ok && w.Exercise != "other" {
		return "Спорт / " + title
	}
	return "Спорт"
}

func (d EventDay) offlineDetail(p RealizedPhase) string {
	switch p.Source {
	case PhaseSourceWorkout:
		for _, w := range d.Workouts {
			if workoutKey(w.Start, w.End) == workoutKey(p.Start, p.End) {
				return strings.TrimSpace("По данным браслета: " + ExerciseTitle(w.Exercise))
			}
		}
		return "По данным браслета"
	case PhaseSourceConfirmed:
		return "Время со слов пользователя"
	case PhaseSourceEndOnly:
		return "Конец со слов пользователя, начало по плану"
	case PhaseSourceAssumed:
		return "Было со слов пользователя, время по плану"
	default:
		return "Время рассчитано от соседних событий"
	}
}

func (s OfflineSegment) clip(from, to time.Time) (OfflineSegment, bool) {
	if s.StartedAt.Before(from) {
		s.StartedAt = from
	}
	if s.EndedAt.After(to) {
		s.EndedAt = to
	}
	return s, s.EndedAt.Sub(s.StartedAt) >= offlineMinSegment
}

func (s OfflineSegment) without(taken []OfflineSegment) []OfflineSegment {
	pieces := []OfflineSegment{s}
	for _, t := range taken {
		var next []OfflineSegment
		for _, p := range pieces {
			if !t.StartedAt.Before(p.EndedAt) || !t.EndedAt.After(p.StartedAt) {
				next = append(next, p)
				continue
			}
			left, right := p, p
			left.EndedAt, right.StartedAt = t.StartedAt, t.EndedAt
			for _, piece := range []OfflineSegment{left, right} {
				if piece.EndedAt.Sub(piece.StartedAt) >= offlineMinSegment {
					next = append(next, piece)
				}
			}
		}
		pieces = next
	}
	return pieces
}
