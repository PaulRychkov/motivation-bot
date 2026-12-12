package run

import (
	"testing"

	"gorm.io/datatypes"

	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

func strPtr(s string) *string { return &s }

func userMsg(text string) models.DialogMessage {
	return models.DialogMessage{Role: models.RoleUser, Content: strPtr(text)}
}

func assistantMsg(text string) models.DialogMessage {
	return models.DialogMessage{Role: models.RoleAssistant, Content: strPtr(text)}
}

func assistantToolCall(id string) models.DialogMessage {
	return models.DialogMessage{
		Role:      models.RoleAssistant,
		ToolCalls: datatypes.JSON(`[{"id":"` + id + `","type":"function","function":{"name":"get_profile","arguments":"{}"}}]`),
	}
}

func toolMsg(callID, text string) models.DialogMessage {
	return models.DialogMessage{Role: models.RoleTool, Content: strPtr(text), ToolCallID: &callID}
}

func TestHistoryToMessages(t *testing.T) {
	tests := []struct {
		name      string
		history   []models.DialogMessage
		wantRoles []string
	}{
		{
			name:      "обычный диалог",
			history:   []models.DialogMessage{userMsg("привет"), assistantMsg("привет!")},
			wantRoles: []string{"user", "assistant"},
		},
		{
			name: "вызовы инструментов прошлых ходов убираются, слова остаются",
			history: []models.DialogMessage{
				userMsg("покажи профиль"),
				assistantToolCall("call-1"),
				toolMsg("call-1", "{}"),
				assistantMsg("вот профиль"),
			},
			wantRoles: []string{"user", "assistant"},
		},
		{
			name: "история начинается с реплики пользователя",
			history: []models.DialogMessage{
				toolMsg("call-x", "{}"),
				assistantMsg("доброе утро, план такой"),
				userMsg("привет"),
			},
			wantRoles: []string{"user"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out := historyToMessages(tt.history)
			if len(out) != len(tt.wantRoles) {
				t.Fatalf("len = %d, want %d (%+v)", len(out), len(tt.wantRoles), out)
			}
			for i, role := range tt.wantRoles {
				if out[i].Role != role || len(out[i].ToolCalls) > 0 {
					t.Errorf("out[%d] = %+v, want role %q без вызовов", i, out[i], role)
				}
			}
		})
	}
}

func TestHistoryToMessagesKeepsRecent(t *testing.T) {
	var h []models.DialogMessage
	for i := 0; i < 30; i++ {
		h = append(h, userMsg("в"), assistantMsg("о"))
	}
	out := historyToMessages(h)
	if len(out) != historyLimit || out[0].Role != "user" {
		t.Fatalf("len = %d, first = %s", len(out), out[0].Role)
	}
}
