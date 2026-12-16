package portion

import (
	"encoding/json"
	"testing"
)

func canonical(t *testing.T, text string) string {
	t.Helper()
	var generic any
	if err := json.Unmarshal([]byte(text), &generic); err != nil {
		t.Fatalf("not JSON after repair: %v: %s", err, text)
	}
	out, err := json.Marshal(generic)
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

func TestRepairFixesCommonModelMistakes(t *testing.T) {
	cases := map[string]struct {
		in   string
		want string
	}{
		"trailing commas":      {`{"a":1,"b":[1,2,],}`, `{"a":1,"b":[1,2]}`},
		"single quotes":        {`{'name': 'rice', 'g': 120}`, `{"g":120,"name":"rice"}`},
		"unquoted keys":        {`{name: "rice", grams: 120}`, `{"grams":120,"name":"rice"}`},
		"unquoted string":      {`{"state": fried}`, `{"state":"fried"}`},
		"missing comma":        {`{"a":1 "b":2}`, `{"a":1,"b":2}`},
		"comments":             {"{\"a\":1, // note\n \"b\":2 /* x */}", `{"a":1,"b":2}`},
		"python literals":      {`{"a":True,"b":None,"c":.5,"d":+3}`, `{"a":true,"b":null,"c":0.5,"d":3}`},
		"raw newline":          {"{\"a\":\"x\ny\"}", `{"a":"x\ny"}`},
		"quotes inside string": {`{'a':'say "hi"'}`, `{"a":"say \"hi\""}`},
		"text after the end":   {`{"a":1} and some words`, `{"a":1}`},
	}
	for name, c := range cases {
		got, changed := repairJSON(c.in)
		if !changed {
			t.Errorf("%s: repair reported no change", name)
		}
		if canonical(t, got) != canonical(t, c.want) {
			t.Errorf("%s: got %s, want %s", name, got, c.want)
		}
	}
}

func TestRepairClosesTruncatedAnswers(t *testing.T) {
	cases := map[string]struct {
		in   string
		want string
	}{
		"cut inside numbers":    {`{"items":[{"name":"rice","grams":{"low":100,"likely":1`, `{"items":[{"name":"rice","grams":{"low":100,"likely":1}}]}`},
		"cut after a key":       {`{"a":1,"b"`, `{"a":1}`},
		"cut after a colon":     {`{"a":1,"b":`, `{"a":1,"b":null}`},
		"cut after a comma":     {`{"a":[1,2,`, `{"a":[1,2]}`},
		"cut inside the string": {`{"a":"hel`, `{"a":"hel"}`},
	}
	for name, c := range cases {
		got, changed := repairJSON(c.in)
		if !changed {
			t.Errorf("%s: repair reported no change", name)
		}
		if canonical(t, got) != canonical(t, c.want) {
			t.Errorf("%s: got %s, want %s", name, got, c.want)
		}
	}
}

func TestRepairLeavesValidJSONAlone(t *testing.T) {
	in := `{"a":[1,2,{"b":"x"}],"c":null}`
	got, changed := repairJSON(in)
	if changed || got != in {
		t.Fatalf("valid JSON was changed: %s (changed %v)", got, changed)
	}
}
