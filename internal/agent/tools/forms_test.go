package tools

import (
	"encoding/json"
	"testing"
)

func TestAGroupWithoutSetsWasSkippedOnlyWhenItIsSaid(t *testing.T) {
	for raw, skipped := range map[string]bool{
		`{"name":"Икры"}`:                                       false,
		`{"name":"Икры","sets":4}`:                              false,
		`{"name":"Икры","sets":0}`:                              true,
		`{"name":"Икры","skipped":true}`:                        true,
		`{"name":"Икры","sets":0,"exercises":[{"name":"Жим"}]}`: false,
	} {
		var g groupArgs
		if err := json.Unmarshal([]byte(raw), &g); err != nil {
			t.Fatal(err)
		}
		if got := g.done(); got.Skipped != skipped {
			t.Errorf("%s: skipped %v", raw, got.Skipped)
		}
	}
}
