package logic

import (
	"math"
	"slices"
	"strconv"
	"time"
)

const (
	scoreScale           = 10
	scoreCoverage        = 60
	thinCoverage         = 15
	scoreLaptopSeen      = 60
	unplannedShare       = 0.5
	fullFocusMinutes     = 90
	fullSportMinutes     = 60
	freePickups          = 50
	pickupsToFullPenalty = 100

	weightVolume  = 4.5
	weightFocus   = 1.5
	weightBalance = 2.0
	weightScreen  = weightBalance / 2
	weightSport   = 1.0
	weightPlan    = 1.0
	pickupPenalty = 0.5
)

type ScoreGap struct {
	Key   string  `json:"key"`
	Title string  `json:"title"`
	Max   float64 `json:"max"`
}

type scoreSources struct {
	laptop        bool
	laptopMinutes int
	phoneShare    float64
	band          bool
}

type scoreSheet struct {
	parts         []ScorePart
	gaps          []ScoreGap
	points, basis float64
}

func (s *scoreSheet) count(key, title string, share, weight float64, detail string) {
	points := math.Max(0, math.Min(share, 1)) * weight
	s.points += points
	s.basis += weight
	s.parts = append(s.parts, ScorePart{Key: key, Title: title, Points: round2(points), Max: round2(weight), Detail: detail})
}

func (s *scoreSheet) skip(key, title string, weight float64) {
	s.gaps = append(s.gaps, ScoreGap{Key: key, Title: title, Max: round2(weight)})
}

func scoreDay(r *DayReport, src scoreSources) {
	workSeen := r.FocusMinutes > 0 || src.laptopMinutes >= scoreLaptopSeen
	r.workUnseen = !workSeen
	if r.WindowMinutes == 0 || !workSeen || r.thin() {
		return
	}
	s := scoreSheet{parts: []ScorePart{}, gaps: []ScoreGap{}}
	s.work(*r, src.laptop)
	s.balance(*r, src)
	s.sport(*r, src.band)
	s.plan(r.Plan)
	penalty := s.pickups(r.Pickups)
	total := math.Max(0, math.Min(scoreScale, scoreScale*s.points/s.basis+penalty))
	total = math.Round(total*10) / 10
	r.Score, r.ScoreParts, r.ScoreGaps, r.ScoreBasis = &total, s.parts, s.gaps, round2(s.basis)
}

func (s *scoreSheet) work(r DayReport, laptop bool) {
	done := float64(r.ProductiveMinutes) + unplannedShare*float64(r.UnplannedMinutes)
	detail := "полезное время " + DurationText(r.ProductiveMinutes) + " из цели " + DurationText(r.TargetMinutes)
	if r.UnplannedMinutes > 0 {
		detail += ", ещё половина полезного вне плана (" + DurationText(r.UnplannedMinutes) + ")"
	}
	if !laptop {
		detail += ", только по помидорам"
	}
	s.count("volume", "объём", done/float64(r.TargetMinutes), weightVolume, detail)
	s.count("focus", "фокус", float64(r.LongestFocus.Minutes)/fullFocusMinutes, weightFocus, "самый длинный фокус "+DurationText(r.LongestFocus.Minutes))
}

func (s *scoreSheet) balance(r DayReport, src scoreSources) {
	laptop, phone := 0.0, weightScreen*src.phoneShare
	if src.laptop {
		laptop = weightScreen
	}
	seen, total := laptop+phone, r.ProductiveMinutes+r.DistractionMinutes
	switch {
	case seen == 0:
	case total == 0:
		s.skip("balance", "баланс работы и отвлечений", weightBalance)
		return
	default:
		s.count("balance", "баланс", float64(r.ProductiveMinutes)/float64(total), seen,
			"полезное время "+DurationText(r.ProductiveMinutes)+" против отвлечений "+DurationText(r.DistractionMinutes))
	}
	if laptop == 0 {
		s.skip("balance_laptop", "отвлечения на ноутбуке", weightScreen)
	}
	if phone < weightScreen {
		s.skip("balance_phone", "отвлечения на телефоне", weightScreen-phone)
	}
}

func (s *scoreSheet) sport(r DayReport, band bool) {
	missed := slices.ContainsFunc(r.Events, func(e EventLine) bool { return e.Sport && e.Outcome == OutcomeMissed })
	switch {
	case r.toldDone && r.SportMinutes == 0:
		s.count("sport", "спорт", 1, weightSport, "тренировка с твоих слов")
	case r.SportMinutes > 0:
		s.count("sport", "спорт", float64(r.SportMinutes)/fullSportMinutes, weightSport, "спорт "+DurationText(r.SportMinutes))
	case missed:
		s.count("sport", "спорт", 0, weightSport, "тренировка пропущена")
	case unknownWorkout(r.Events) || !band:
		s.skip("sport", "спорт", weightSport)
	default:
		s.count("sport", "спорт", 0, weightSport, "тренировки не было")
	}
}

func (s *scoreSheet) plan(plan PlanStats) {
	if plan.Percent == nil {
		s.skip("plan", "план", weightPlan)
		return
	}
	s.count("plan", "план", float64(*plan.Percent)/100, weightPlan, "план выполнен на "+strconv.Itoa(*plan.Percent)+"%")
}

func (s *scoreSheet) pickups(pickups *int) float64 {
	if pickups == nil {
		return 0
	}
	penalty := 0.0
	if excess := float64(*pickups - freePickups); excess > 0 {
		penalty = -pickupPenalty * math.Min(excess/pickupsToFullPenalty, 1)
	}
	s.parts = append(s.parts, ScorePart{Key: "pickups", Title: "разблокировки", Points: round2(penalty), Detail: "разблокировок " + strconv.Itoa(*pickups)})
	return penalty
}

func laptopSeenMinutes(rep *LaptopReport) int {
	if rep == nil {
		return 0
	}
	t := rep.Totals
	spans := 0
	for _, s := range rep.Timeline {
		spans += int(s.End.Sub(s.Start) / time.Second)
	}
	return max(t.Useful+t.Unplanned+t.Remote+t.Rest+t.Idle+t.Unknown, spans) / 60
}

func unplannedMinutes(rep LaptopReport, byHours bool, classes []DayClass, from time.Time, neutral int) int {
	if !byHours {
		return min(rep.Totals.Unplanned/60, neutral)
	}
	outside := newMinuteGrid(from, len(classes), time.UTC)
	for _, s := range rep.Timeline {
		if s.Kind == laptopKindUnplanned {
			outside.add(s.Start, s.End, ClassNeutral, "")
		}
	}
	minutes := 0
	for i, class := range outside.resolve() {
		if class == ClassNeutral && classes[i] == ClassNeutral {
			minutes++
		}
	}
	return minutes
}

func (c screenCoverage) phoneShare(measured, timeline bool, from time.Time, window int) float64 {
	switch {
	case measured:
		return 1
	case !timeline || window <= 0:
		return 0
	}
	return float64(c.phoneMinutes(from, window)) / float64(window)
}

func (r DayReport) thin() bool {
	return r.WindowMinutes > 0 && max(r.CoveragePercent, r.atLaptop) < thinCoverage
}
