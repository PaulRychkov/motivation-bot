package tools

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestACorrectedWeightReplacesTheRecordOfTheSameDay(t *testing.T) {
	const told = "7a7b7c7d-0000-4000-8000-000000000000"
	fake, s := wellnessTools(t, map[string]string{
		"GET /api/v1/records/body": `[{"id":"` + told + `","date":"2026-12-14","at":"2026-12-14T03:00:00Z","data":{"weight":87.6,"source":"со слов Павла"}},
			{"id":"8a8b8c8d-0000-4000-8000-000000000000","date":"2026-12-14","data":{"weight":80,"source":"Mi Fitness"}}]`,
		"PUT /api/v1/records/body/" + told: `{"id":"` + told + `"}`,
		"POST /api/v1/records/body":        `{"id":"9a9b9c9d-0000-4000-8000-000000000000"}`,
		"GET /api/v1/body":                 `{"weight":{"at":"2026-12-14T03:00:00Z","value":78.6}}`,
	})
	contains(t, used(t, s, "log_body", `{"weight":78.6}`), "Исправил запись #7a7b7c7d за 14.12 (пн): было вес 87,6 кг, стало вес 78,6 кг.")
	put := fake.last("PUT").Body
	if data, _ := put["data"].(map[string]any); data["weight"] != 78.6 || put["at"] != "2026-12-14T03:00:00Z" || fake.last("POST").Path != "" {
		t.Errorf("the record became %+v", put)
	}
	for _, args := range []string{`{"weight":79,"again":true}`, `{"resting_hr":55}`} {
		if out := used(t, s, "log_body", args); strings.Contains(out, "Исправил") {
			t.Errorf("%s replaced a record: %s", args, out)
		}
	}
}

func TestAGoalIsNotRewrittenIntoAnotherOne(t *testing.T) {
	const fat, protein = "6f1f0c52-0000-4000-8000-000000000000", "1d2e3f40-0000-4000-8000-000000000000"
	kept := `{"title":"Снизить жир","area":"body","metric":"body.fat","unit":"%","status":"active","target":10,"log":[]}`
	fake, s := wellnessTools(t, map[string]string{
		"GET /api/v1/goals": `[{"id":"` + fat + `","date":"2026-12-10","data":` + kept + `,"goal":` + kept + `},
			{"id":"` + protein + `","date":"2026-12-11","data":{},"goal":{"title":"Белок","metric":"nutrition.protein","status":"active","target":150,"unit":" г"}}]`,
		"PUT /api/v1/records/goal/" + fat: `{"id":"` + fat + `","data":{"title":"Снизить жир","unit":"%","status":"active","target":9,"log":[]}}`,
	})
	for args, want := range map[string]string{
		`{"goal":"#6f1f0c52","title":"900 ккал в день","area":"nutrition","metric":"nutrition.kcal","target":900}`: "про другое",
		`{"title":"Жир 9%","area":"body","metric":"body.fat","target":9}`:                                          "уже есть активная цель #6f1f0c52",
	} {
		if _, _, err := s.Execute(context.Background(), "save_goal", json.RawMessage(args)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", args, err)
		}
	}
	if fake.last("PUT").Path != "" {
		t.Fatal("a refused goal was written")
	}
	contains(t, used(t, s, "save_goal", `{"goal":"#6f1f0c52","target":9}`),
		"Было: Снизить жир: нужно 10%. Стало: Снизить жир: нужно 9%.", "Остальные активные цели, их не менял: #1d2e3f40 Белок: нужно 150 г.")
	if date := fake.last("PUT").Body["date"]; date != "2026-12-10" {
		t.Errorf("the goal moved to %v", date)
	}
}

func TestAWeightNoBodyReachesIsDoubted(t *testing.T) {
	overview := func(now, before string) string {
		_, s := wellnessTools(t, map[string]string{
			"GET /api/v1/records/body":  `[]`,
			"POST /api/v1/records/body": `{"id":"9a9b9c9d-0000-4000-8000-000000000000"}`,
			"GET /api/v1/body": `{"weight":{"at":"2026-12-14T03:00:00Z","value":` + now + `},"dry_lean":60,"fat_mass":9,"tdee":2700,
				"history":{"weight":[{"at":"2026-12-01T03:00:00Z","value":` + before + `},{"at":"2026-12-14T03:00:00Z","value":` + now + `}]}}`,
		})
		return used(t, s, "log_body", `{"weight":`+now+`}`)
	}
	out := overview("78.4", "69")
	contains(t, out, "Прошлый вес 69 кг (01.12), разница +9.4 кг за 13 дней", "спроси, верно ли число")
	if strings.Contains(out, "расход около") || strings.Contains(out, "лишней воды") {
		t.Errorf("figures are derived from a doubtful weight: %s", out)
	}
	if out := overview("71.5", "69"); strings.Contains(out, "Прошлый вес") || !strings.Contains(out, "расход около") {
		t.Errorf("an ordinary change is doubted: %s", out)
	}
}
