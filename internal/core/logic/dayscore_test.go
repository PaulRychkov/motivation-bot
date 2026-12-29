package logic

import (
	"slices"
	"strings"
	"testing"
)

func gapKeys(r DayReport) []string {
	keys := []string{}
	for _, g := range r.ScoreGaps {
		keys = append(keys, g.Key)
	}
	return keys
}

func partOf(r DayReport, key string) *ScorePart {
	for i := range r.ScoreParts {
		if r.ScoreParts[i].Key == key {
			return &r.ScoreParts[i]
		}
	}
	return nil
}

func TestTheScoreTakesWhatIsKnown(t *testing.T) {
	stale := at(-20, 0, 0)
	for name, c := range map[string]struct {
		change func(*DayReportInput)
		score  float64
		basis  float64
		gaps   []string
		says   []string
		never  []string
	}{
		"everything has arrived": {
			change: func(*DayReportInput) {},
			score:  9.6, basis: 10, gaps: []string{},
			says:  []string{"6 ч 40 мин полезного времени из 6 ч, оценка 9,6 из 10\n"},
			never: []string{"неполным", "Не засчитано", "Оценк"},
		},
		"no phone": {
			change: func(in *DayReportInput) { in.Phone = nil },
			score:  9.7, basis: 9, gaps: []string{"balance_phone"},
			says: []string{
				"оценка 9,7 из 10 по неполным данным",
				"Оценка по тому, что известно: учтено 9 из 10 баллов и пересчитано на 10. Не засчитано ни в плюс, ни в минус: отвлечения на телефоне. Данные есть за ",
				"Не видно: телефон весь день",
			},
			never: []string{"Отвлечени", "разблокиров"},
		},
		"no laptop": {
			change: func(in *DayReportInput) { in.Laptop = nil },
			score:  9.7, basis: 9, gaps: []string{"balance_laptop"},
			says: []string{
				"6 ч полезного времени из 6 ч, оценка 9,7 из 10 по неполным данным",
				"Не засчитано ни в плюс, ни в минус: отвлечения на ноутбуке.",
				"ноутбук — сервер помидоров не ответил",
			},
			never: []string{"ноутбук не виден, оценки нет"},
		},
		"no sleep and no workout": {
			change: func(in *DayReportInput) {
				in.Tasks, in.Health, in.BandLastSeen = in.Tasks[3:], nil, &stale
			},
			score: 9.5, basis: 9, gaps: []string{"sport"},
			says:  []string{"Не засчитано ни в плюс, ни в минус: спорт.", "сон за ночь"},
			never: []string{"Тренировка"},
		},
		"the band is alive and brought no workout": {
			change: func(in *DayReportInput) {
				seen, known := at(21, 30, 0), at(22, 0, 0)
				in.Tasks, in.BandLastSeen, in.BandKnownUntil = in.Tasks[3:], &seen, &known
			},
			score: 8.6, basis: 10, gaps: []string{},
			never: []string{"Не засчитано"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			in := goodDayInput()
			c.change(&in)
			r := BuildDayReport(in)
			if r.Score == nil {
				t.Fatalf("no score: %+v", r)
			}
			if *r.Score != c.score || r.ScoreBasis != c.basis || !slices.Equal(gapKeys(r), c.gaps) {
				t.Errorf("score %v of %v, gaps %v, parts %+v", *r.Score, r.ScoreBasis, gapKeys(r), r.ScoreParts)
			}
			weighed := r.ScoreBasis
			for _, g := range r.ScoreGaps {
				weighed += g.Max
			}
			if weighed < 9.99 || weighed > 10.01 {
				t.Errorf("counted and skipped points make %v of 10", weighed)
			}
			text := RenderDayReport(r)
			for _, want := range c.says {
				if !strings.Contains(text, want) {
					t.Errorf("no %q in:\n%s", want, text)
				}
			}
			for _, gone := range c.never {
				if strings.Contains(text, gone) {
					t.Errorf("%q in:\n%s", gone, text)
				}
			}
		})
	}
}

func TestADayWithoutDataHasNoScore(t *testing.T) {
	r := BuildDayReport(DayReportInput{Date: "2026-12-10", From: at(6, 0, 0), To: at(22, 0, 0)})
	if r.Score != nil || len(r.ScoreParts) != 0 || len(r.ScoreGaps) != 0 || r.ScoreBasis != 0 {
		t.Fatalf("score %v, parts %+v, gaps %+v", r.Score, r.ScoreParts, r.ScoreGaps)
	}
	text := RenderDayReport(r)
	if !strings.HasPrefix(text, "Итог дня, чт 10.12: данных почти нет") || strings.Contains(text, "Оценка") {
		t.Errorf("text:\n%s", text)
	}
}

func TestAFewMinutesOfTheLaptopAreNotEnoughToJudgeADay(t *testing.T) {
	in := DayReportInput{
		Date: "2026-12-10", From: at(6, 0, 0), To: at(22, 0, 0), TasksOK: true, SessionsOK: true,
		Laptop: &LaptopReport{Segments: 1, Totals: LaptopTotals{Rest: 20 * 60}},
	}
	r := BuildDayReport(in)
	if r.Score != nil {
		t.Fatalf("score %v of %+v", *r.Score, r.ScoreParts)
	}
	text := RenderDayReport(r)
	for _, want := range []string{"данных почти нет, известно", "Оценки нет: помидоров не было, а ноутбук записал меньше часа"} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q in:\n%s", want, text)
		}
	}
	in.Laptop.Totals.Rest = 3 * 3600
	if r = BuildDayReport(in); r.Score == nil || *r.Score != 0 {
		t.Errorf("three hours at the laptop without work are a known day: %v %+v", r.Score, r.ScoreParts)
	}
}

func TestUsefulTimeOutsideThePlanCountsByHalf(t *testing.T) {
	in := laptopTimelineInput()
	before := BuildDayReport(in)
	in.Laptop.Timeline = append(in.Laptop.Timeline, LaptopSpan{Start: at(15, 0, 0), End: at(16, 0, 0), Kind: "unplanned", Activity: "почта"})
	r := BuildDayReport(in)
	if before.UnplannedMinutes != 0 || r.UnplannedMinutes != 60 || r.ProductiveMinutes != before.ProductiveMinutes {
		t.Fatalf("outside the plan %d then %d, productive %d", before.UnplannedMinutes, r.UnplannedMinutes, r.ProductiveMinutes)
	}
	was, now := partOf(before, "volume"), partOf(r, "volume")
	if was == nil || now == nil || was.Points != 2.25 || now.Points != 2.63 {
		t.Errorf("volume %+v then %+v", was, now)
	}
	if text := RenderDayReport(r); !strings.Contains(text, "Полезное вне плана 1 ч\n") {
		t.Errorf("text:\n%s", text)
	}
}

func TestAWorkoutSkippedForWorkStaysInTheScore(t *testing.T) {
	in := lateDay()
	in.Wake, in.From = DayWake{At: rv(15, 6, 10), Source: WakeByActivity}, rv(15, 6, 10)
	in.Health = nil
	in.Laptop.Timeline = append(in.Laptop.Timeline, LaptopSpan{Start: rv(15, 7, 0), End: rv(15, 8, 30), Kind: "useful", Activity: "Работа"})
	worn := rv(15, 21, 0)
	in.BandKnownUntil = &worn
	r := BuildDayReport(in)
	sport := partOf(r, "sport")
	if sport == nil || sport.Points != 0 || sport.Max != 1 || slices.Contains(gapKeys(r), "sport") {
		t.Errorf("sport %+v, gaps %v, events %+v", sport, gapKeys(r), r.Events)
	}

	in.BandKnownUntil = nil
	r = BuildDayReport(in)
	if partOf(r, "sport") != nil || !slices.Contains(gapKeys(r), "sport") {
		t.Errorf("without the band the rest of the day is unknown: %+v, events %+v", partOf(r, "sport"), r.Events)
	}
	if text := RenderDayReport(r); strings.Contains(text, "Тренировка пропущена") {
		t.Errorf("text:\n%s", text)
	}
}
