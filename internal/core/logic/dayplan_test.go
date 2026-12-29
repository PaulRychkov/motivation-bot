package logic

import (
	"strings"
	"testing"

	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

func planOf(done int, slots ...models.PlanSlot) *models.PomodoroSummary {
	s := &models.PomodoroSummary{Done: done, Slots: slots}
	for _, sl := range slots {
		if !sl.Overflow {
			s.Total++
		}
	}
	return s
}

func TestThePlanOfTheDayIsWhatFits(t *testing.T) {
	plan := PlannedFrom(planOf(1,
		models.PlanSlot{TaskID: "work", Title: "Работа", Done: true},
		models.PlanSlot{TaskID: "work", Title: "Работа"},
		models.PlanSlot{TaskID: "job", Title: "Поиск работы"},
		models.PlanSlot{Title: "почта"},
		models.PlanSlot{TaskID: "job", Title: "Поиск работы", Overflow: true},
	))
	if plan.Slots() != 4 || len(plan) != 3 || plan[0].Slots != 2 || plan[1].Slots != 1 {
		t.Fatalf("plan: %+v", plan)
	}
}

func TestAPlanWithNothingAheadIsNotThePlanOfTheDay(t *testing.T) {
	late := planOf(2,
		models.PlanSlot{TaskID: "work", Done: true},
		models.PlanSlot{TaskID: "work", Done: true},
		models.PlanSlot{TaskID: "job", Overflow: true},
	)
	lost := planOf(0, models.PlanSlot{TaskID: "work"})
	lost.PlanLost = true
	for name, seen := range map[string]*models.PomodoroSummary{"evening": late, "lost": lost, "none": nil, "empty": planOf(0)} {
		if plan := PlannedFrom(seen); plan.Slots() != 0 {
			t.Errorf("%s: %+v", name, plan)
		}
	}
}

func TestThePlanSeenLateKeepsTheTimeAlreadyGone(t *testing.T) {
	noon := planOf(1, models.PlanSlot{TaskID: "work", Title: "Работа", Done: true}, models.PlanSlot{TaskID: "work", Title: "Работа"})
	noon.Planned = 23
	evening := planOf(1, models.PlanSlot{TaskID: "work", Title: "Работа", Done: true})
	evening.Planned = 23
	for name, seen := range map[string]*models.PomodoroSummary{"noon": noon, "evening": evening} {
		if plan := PlannedFrom(seen); plan.Slots() != 23 || plan[0].TaskID != "work" {
			t.Errorf("%s: %+v", name, plan)
		}
	}
	shrunk := planOf(1, models.PlanSlot{TaskID: "work", Title: "Работа", Done: true})
	shrunk.Planned = 1
	if plan := PlannedFrom(shrunk); plan.Slots() != 0 {
		t.Errorf("a counter equal to what is done is not a plan: %+v", plan)
	}
}

func TestSkippedAndDeletedTasksLeaveThePlan(t *testing.T) {
	plan := PlannedDay{{TaskID: "work", Title: "Работа", Slots: 11}, {TaskID: "job", Title: "Поиск работы", Slots: 6}, {TaskID: "gone", Title: "Удалено", Slots: 2}, {Title: "почта", Slots: 1}}
	left := plan.StillDue([]models.DayTask{{TaskID: "work", Status: "skipped"}, {TaskID: "job", Status: "completed"}})
	if left.Slots() != 7 {
		t.Fatalf("left: %+v", left)
	}
}

func TestTheReportComparesPomodorosWithTheMorningPlan(t *testing.T) {
	in := lateDay()
	in.Pomodoro = &models.PomodoroSummary{Planned: 23, Total: 4, Done: 4, Credit: 5}
	r := BuildDayReport(in)
	if text := RenderDayReport(r); !strings.Contains(text, "Помидоры 5 из 23\n") {
		t.Errorf("text:\n%s", text)
	}
	in.Pomodoro = &models.PomodoroSummary{Total: 4, Done: 4, Credit: 5}
	late := BuildDayReport(in)
	if text := RenderDayReport(late); !strings.Contains(text, "Помидоры 5\n") {
		t.Errorf("a plan nobody saw in time is not named:\n%s", text)
	}
}

func TestAOneDayTaskKeepsThePlanOfTheRuleItReplaces(t *testing.T) {
	plan := PlannedDay{{TaskID: "rule", Title: "Работа", Slots: 4}}
	left := plan.StillDue([]models.DayTask{{TaskID: "copy", Replaces: "rule", Status: "pending"}})
	if left.Slots() != 4 {
		t.Fatalf("план дня не теряет слоты после разового изменения: %+v", left)
	}
}
