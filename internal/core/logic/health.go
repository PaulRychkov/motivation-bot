package logic

import (
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

const (
	PhoneSleep   = "sleep"
	PhoneWorkout = "workout"
	PhoneBody    = "body"

	nightSleepEndsBefore   = 15 * time.Hour
	nightSleepStartsBefore = 12 * time.Hour
	awakeAtNight           = 90 * time.Minute
	HealthLookback         = 24 * time.Hour
	HealthReplaceWindow    = 3 * 24 * time.Hour
)

var exerciseTitles = map[string]string{
	"strength_training":   "силовая",
	"weightlifting":       "штанга",
	"calisthenics":        "с весом тела",
	"hiit":                "интервальная",
	"running":             "бег",
	"treadmill":           "беговая дорожка",
	"walking":             "ходьба",
	"hiking":              "поход",
	"biking":              "велосипед",
	"stationary_bike":     "велотренажёр",
	"elliptical":          "эллипс",
	"rowing_machine":      "гребной тренажёр",
	"stair_climbing":      "лестница",
	"stair_machine":       "степпер",
	"swimming_pool":       "бассейн",
	"swimming_open_water": "плавание",
	"yoga":                "йога",
	"pilates":             "пилатес",
	"stretching":          "растяжка",
	"boxing":              "бокс",
	"martial_arts":        "единоборства",
	"dancing":             "танцы",
	"exercise_class":      "групповая",
	"boot_camp":           "кроссфит",
	"other":               "тренировка",
}

type Measured struct {
	HeartAvg   int `json:"hr_avg,omitempty"`
	HeartMin   int `json:"hr_min,omitempty"`
	HeartMax   int `json:"hr_max,omitempty"`
	Kcal       int `json:"kcal,omitempty"`
	ActiveKcal int `json:"active_kcal,omitempty"`
}

var measuredKeys = []string{"hr_avg", "hr_min", "hr_max", "kcal", "active_kcal"}

func (m Measured) Calories() int {
	if m.Kcal > 0 {
		return m.Kcal
	}
	return m.ActiveKcal
}

func (m Measured) words() string {
	var out []string
	if m.HeartAvg > 0 {
		out = append(out, fmt.Sprintf("пульс %d", m.HeartAvg))
	}
	if m.HeartMax > 0 {
		out = append(out, fmt.Sprintf("макс. %d", m.HeartMax))
	}
	if kcal := m.Calories(); kcal > 0 {
		out = append(out, fmt.Sprintf("%d ккал", kcal))
	}
	return strings.Join(out, ", ")
}

func KeepMeasured(fresh *models.DeviceEvent, stale models.DeviceEvent) {
	if fresh.Kind != PhoneWorkout || !fresh.OccurredAt.Equal(stale.OccurredAt) {
		return
	}
	var now, was map[string]any
	if json.Unmarshal(fresh.Detail, &now) != nil || json.Unmarshal(stale.Detail, &was) != nil || now["end"] != was["end"] {
		return
	}
	kept := false
	for _, key := range measuredKeys {
		if _, known := now[key]; known {
			continue
		}
		if value, had := was[key]; had {
			now[key], kept = value, true
		}
	}
	if !kept {
		return
	}
	if merged, err := json.Marshal(now); err == nil {
		fresh.Detail = merged
	}
}

type HealthStage struct {
	Start time.Time `json:"start"`
	End   time.Time `json:"end"`
	Stage string    `json:"stage"`
}

type HealthSession struct {
	Kind     string        `json:"kind"`
	RecordID string        `json:"record_id"`
	Start    time.Time     `json:"start"`
	End      time.Time     `json:"end"`
	Source   string        `json:"source"`
	Exercise string        `json:"exercise,omitempty"`
	Stages   []HealthStage `json:"stages,omitempty"`
	Measured Measured      `json:"measured,omitzero"`
	Modified int64         `json:"-"`
	Seen     time.Time     `json:"-"`
	Cut      bool          `json:"-"`
	Told     bool          `json:"-"`
	AwakeAt  time.Time     `json:"-"`
}

func (s HealthSession) MaybeUnfinished() bool {
	return s.Kind == PhoneSleep && s.Modified > 0 && time.UnixMilli(s.Modified).Sub(s.End) < sleepSettles
}

func (s HealthSession) SeenAfter(signs []Awake, now time.Time) HealthSession {
	s.Cut, s.AwakeAt = false, time.Time{}
	if !s.MaybeUnfinished() || now.Sub(s.End) <= sleepSettles {
		return s
	}
	for _, sign := range signs {
		switch {
		case sign.To.Before(s.End):
			continue
		case sign.From.Sub(s.End) <= sleepSettles:
			s.Cut, s.AwakeAt = false, time.Time{}
			return s
		case s.AwakeAt.IsZero() || sign.From.Before(s.AwakeAt):
			s.AwakeAt = sign.From
		}
	}
	s.Cut = !s.AwakeAt.IsZero() || now.Sub(s.End) < LatestDayStart
	return s
}

type SleepLine struct {
	From         string `json:"from"`
	To           string `json:"to"`
	Minutes      int    `json:"minutes"`
	DeepMinutes  int    `json:"deep_minutes"`
	LightMinutes int    `json:"light_minutes"`
	RemMinutes   int    `json:"rem_minutes"`
	AwakeMinutes int    `json:"awake_minutes"`
	Source       string `json:"source"`
	Cut          bool   `json:"cut,omitempty"`
	AwakeAt      string `json:"awake_at,omitempty"`
}

type WorkoutLine struct {
	From     string `json:"from"`
	To       string `json:"to"`
	Minutes  int    `json:"minutes"`
	Title    string `json:"title"`
	Source   string `json:"source"`
	HeartAvg int    `json:"heart_avg,omitempty"`
	HeartMax int    `json:"heart_max,omitempty"`
	Kcal     int    `json:"kcal,omitempty"`
}

func (w WorkoutLine) measuredWords() string {
	return Measured{HeartAvg: w.HeartAvg, HeartMax: w.HeartMax, Kcal: w.Kcal}.words()
}

func IsHealthKind(kind string) bool {
	return kind == PhoneSleep || kind == PhoneWorkout || kind == PhoneBody
}

var HealthKinds = []string{PhoneSleep, PhoneWorkout, PhoneBody}

type healthDetail struct {
	Measured
	End        string `json:"end"`
	RecordID   string `json:"record_id"`
	ModifiedMs int64  `json:"modified_ms"`
	Exercise   string `json:"exercise"`
	FirstSeen  string `json:"first_seen"`
	Told       bool   `json:"told"`
	Stages     []struct {
		Start string `json:"start"`
		End   string `json:"end"`
		Stage string `json:"stage"`
	} `json:"stages"`
}

func HealthRecordID(ev models.DeviceEvent) string {
	if !IsHealthKind(ev.Kind) {
		return ""
	}
	var d healthDetail
	if err := json.Unmarshal(ev.Detail, &d); err != nil {
		return ""
	}
	return strings.TrimSpace(d.RecordID)
}

func HealthSessions(events []models.DeviceEvent) []HealthSession {
	latest := map[string]HealthSession{}
	for _, ev := range events {
		if !IsHealthKind(ev.Kind) {
			continue
		}
		var d healthDetail
		if err := json.Unmarshal(ev.Detail, &d); err != nil {
			continue
		}
		end, err := time.Parse(time.RFC3339Nano, d.End)
		if err != nil || !end.After(ev.OccurredAt) {
			continue
		}
		id := strings.TrimSpace(d.RecordID)
		if id == "" {
			id = fmt.Sprintf("%s|%s|%d", ev.Kind, ev.DeviceID, ev.OccurredAt.UnixMilli())
		}
		s := HealthSession{
			Kind:     ev.Kind,
			RecordID: id,
			Start:    ev.OccurredAt.UTC(),
			End:      end.UTC(),
			Source:   healthSource(ev),
			Exercise: strings.TrimSpace(d.Exercise),
			Measured: d.Measured,
			Modified: d.ModifiedMs,
			Told:     d.Told,
			Seen:     FirstSeen(ev),
		}
		for _, st := range d.Stages {
			from, ferr := time.Parse(time.RFC3339Nano, st.Start)
			to, terr := time.Parse(time.RFC3339Nano, st.End)
			if ferr != nil || terr != nil || !to.After(from) {
				continue
			}
			s.Stages = append(s.Stages, HealthStage{Start: from.UTC(), End: to.UTC(), Stage: st.Stage})
		}
		key := ev.Kind + "|" + id
		if prev, ok := latest[key]; ok {
			if prev.Modified > s.Modified {
				if s.Seen.Before(prev.Seen) {
					prev.Seen = s.Seen
					latest[key] = prev
				}
				continue
			}
			if prev.Seen.Before(s.Seen) {
				s.Seen = prev.Seen
			}
		}
		latest[key] = s
	}
	out := make([]HealthSession, 0, len(latest))
	for _, s := range latest {
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].Start.Equal(out[j].Start) {
			return out[i].Start.Before(out[j].Start)
		}
		return out[i].RecordID < out[j].RecordID
	})
	return oneSleepPerSpan(out)
}

func oneSleepPerSpan(sessions []HealthSession) []HealthSession {
	out := sessions[:0]
	sleep := -1
	for _, s := range sessions {
		switch {
		case s.Kind != PhoneSleep:
		case sleep >= 0 && s.Start.Sub(out[sleep].End) <= awakeAtNight:
			woke := out[sleep].End
			out[sleep] = joinSleep(out[sleep], s)
			if s.Start.After(woke) {
				out[sleep].Stages = append(out[sleep].Stages, HealthStage{Start: woke, End: s.Start, Stage: "awake"})
			}
			continue
		default:
			sleep = len(out)
		}
		out = append(out, s)
	}
	return out
}

func joinSleep(a, b HealthSession) HealthSession {
	main, other := a, b
	if phased(b) > phased(a) || phased(b) == phased(a) && b.End.Sub(b.Start) > a.End.Sub(a.Start) {
		main, other = b, a
	}
	main.Stages = append(slices.Clone(main.Stages), uncovered(other.Stages, main.Stages)...)
	slices.SortFunc(main.Stages, func(x, y HealthStage) int { return x.Start.Compare(y.Start) })
	if a.Start.Before(b.Start) {
		main.Start = a.Start
	} else {
		main.Start = b.Start
	}
	if a.End.After(b.End) {
		main.End = a.End
	} else {
		main.End = b.End
	}
	if other.Seen.Before(main.Seen) {
		main.Seen = other.Seen
	}
	main.Modified, main.Told = max(a.Modified, b.Modified), a.Told || b.Told
	return main
}

func phased(s HealthSession) time.Duration {
	var total time.Duration
	for _, st := range s.Stages {
		if st.Stage == "deep" || st.Stage == "rem" || st.Stage == "light" {
			total += st.End.Sub(st.Start)
		}
	}
	return total
}

func uncovered(stages, covered []HealthStage) []HealthStage {
	left := slices.Clone(stages)
	for _, c := range covered {
		var next []HealthStage
		for _, s := range left {
			if !s.Start.Before(c.End) || !c.Start.Before(s.End) {
				next = append(next, s)
				continue
			}
			if s.Start.Before(c.Start) {
				next = append(next, HealthStage{Start: s.Start, End: c.Start, Stage: s.Stage})
			}
			if c.End.Before(s.End) {
				next = append(next, HealthStage{Start: c.End, End: s.End, Stage: s.Stage})
			}
		}
		left = next
	}
	return left
}

func FirstSeen(ev models.DeviceEvent) time.Time {
	var d healthDetail
	if err := json.Unmarshal(ev.Detail, &d); err == nil {
		if at, err := time.Parse(time.RFC3339Nano, d.FirstSeen); err == nil {
			return at.UTC()
		}
	}
	return ev.CreatedAt.UTC()
}

type HealthSlot struct {
	Kind, Package, Title string
	At                   int64
}

func SlotOf(ev models.DeviceEvent) HealthSlot {
	return HealthSlot{Kind: ev.Kind, Package: ev.Package, Title: ev.Title, At: ev.OccurredAt.UnixMicro()}
}

func Supersedes(next, prev models.DeviceEvent) bool {
	var a, b healthDetail
	if json.Unmarshal(next.Detail, &a) != nil {
		return false
	}
	if json.Unmarshal(prev.Detail, &b) != nil {
		return true
	}
	until, _ := time.Parse(time.RFC3339Nano, a.End)
	was, _ := time.Parse(time.RFC3339Nano, b.End)
	switch {
	case b.Told && !a.Told:
		return !until.Before(was.Add(-spokenSlack))
	case a.ModifiedMs != b.ModifiedMs:
		return a.ModifiedMs > b.ModifiedMs
	}
	return !until.Before(was)
}

func LatestHealth(events []models.DeviceEvent) []models.DeviceEvent {
	out := make([]models.DeviceEvent, 0, len(events))
	placed := map[HealthSlot]int{}
	for _, ev := range events {
		if !IsHealthKind(ev.Kind) {
			out = append(out, ev)
			continue
		}
		slot := SlotOf(ev)
		i, taken := placed[slot]
		switch {
		case !taken:
			placed[slot] = len(out)
			out = append(out, ev)
		case Supersedes(ev, out[i]):
			out[i] = ev
		}
	}
	return out
}

func KeepFirstSeen(ev models.DeviceEvent, at time.Time) models.DeviceEvent {
	fields := map[string]any{}
	if at.IsZero() || json.Unmarshal(ev.Detail, &fields) != nil {
		return ev
	}
	fields["first_seen"] = at.UTC().Format(time.RFC3339Nano)
	if detail, err := json.Marshal(fields); err == nil {
		ev.Detail = detail
	}
	return ev
}

func ArrivedSince(sessions []HealthSession, since time.Time) []HealthSession {
	var out []HealthSession
	for _, s := range sessions {
		if s.Kind != PhoneSleep && s.Kind != PhoneWorkout {
			continue
		}
		if s.Seen.After(since) || s.End.After(since.Add(phoneClockSkew)) {
			out = append(out, s)
		}
	}
	return out
}

func healthSource(ev models.DeviceEvent) string {
	if label := strings.TrimSpace(ev.Label); label != "" {
		return label
	}
	if pkg := strings.TrimSpace(ev.Package); pkg != "" {
		return pkg
	}
	return "браслет"
}

func NightSleep(sessions []HealthSession, date string, loc *time.Location) *HealthSession {
	if loc == nil {
		loc = time.UTC
	}
	day, err := time.ParseInLocation("2006-01-02", date, loc)
	if err != nil {
		return nil
	}
	latestEnd, latestStart, nextDay := day.Add(nightSleepEndsBefore), day.Add(nightSleepStartsBefore), day.AddDate(0, 0, 1)
	var best *HealthSession
	for i := range sessions {
		s := sessions[i]
		if s.Kind != PhoneSleep || s.End.Before(day) || !s.End.Before(nextDay) || !s.End.Before(latestEnd) && !s.Start.Before(latestStart) {
			continue
		}
		if best == nil || s.End.Sub(s.Start) > best.End.Sub(best.Start) {
			best = &sessions[i]
		}
	}
	return best
}

func LastSleep(sessions []HealthSession, date string, loc *time.Location) *HealthSession {
	last := NightSleep(sessions, date, loc)
	if last == nil {
		return nil
	}
	for i := range sessions {
		if s := sessions[i]; s.Kind == PhoneSleep && s.Start.After(last.End) && s.Start.Sub(last.End) < NightGap {
			last = &sessions[i]
		}
	}
	return last
}

func Workouts(sessions []HealthSession, from, to time.Time) []HealthSession {
	var out []HealthSession
	for _, s := range sessions {
		if s.Kind == PhoneWorkout && s.End.After(from) && s.Start.Before(to) {
			out = append(out, s)
		}
	}
	return out
}

func localMidnight(date string, fallback time.Time, loc *time.Location) time.Time {
	if day, err := time.ParseInLocation("2006-01-02", date, loc); err == nil {
		return day
	}
	return fallback
}

func ExerciseTitle(exercise string) string {
	if t, ok := exerciseTitles[exercise]; ok {
		return t
	}
	return "тренировка"
}

func sleepLine(s HealthSession, loc *time.Location) *SleepLine {
	line := &SleepLine{
		From:    s.Start.In(loc).Format("15:04"),
		To:      s.End.In(loc).Format("15:04"),
		Minutes: int(s.End.Sub(s.Start) / time.Minute),
		Source:  s.Source,
		Cut:     s.Cut,
	}
	if !s.AwakeAt.IsZero() {
		line.AwakeAt = s.AwakeAt.In(loc).Format("15:04")
	}
	if s.Told {
		return line
	}
	for _, st := range s.Stages {
		m := int(st.End.Sub(st.Start) / time.Minute)
		switch st.Stage {
		case "deep":
			line.DeepMinutes += m
		case "light":
			line.LightMinutes += m
		case "rem":
			line.RemMinutes += m
		case "awake", "awake_in_bed", "out_of_bed":
			line.AwakeMinutes += m
		}
	}
	if line.AwakeMinutes > 0 && len(s.Stages) > 0 {
		line.Minutes = max(0, line.Minutes-line.AwakeMinutes)
	}
	return line
}

func workoutLine(s HealthSession, loc *time.Location) WorkoutLine {
	return WorkoutLine{
		From:     s.Start.In(loc).Format("15:04"),
		To:       s.End.In(loc).Format("15:04"),
		Minutes:  int(s.End.Sub(s.Start) / time.Minute),
		Title:    ExerciseTitle(s.Exercise),
		Source:   s.Source,
		HeartAvg: s.Measured.HeartAvg,
		HeartMax: s.Measured.HeartMax,
		Kcal:     s.Measured.Calories(),
	}
}
