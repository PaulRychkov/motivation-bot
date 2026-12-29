package tools

import "testing"

const todayBack = `[{"id":"eeee5555-0000-4000-8000-000000000000","date":"2026-12-14","data":{"status":"confirmed","groups":[
	{"name":"Спина","sets":7,"exercises":[{"name":"Нижняя тяга","sets":1,"by_set":[{"weight":69,"reps":5}]},{"name":"Верхняя тяга","sets":2,"weight":68,"reps":5}]}]}}]`

func TestFiguresHeNeverSaidAreNotWritten(t *testing.T) {
	g, s := sportDeskSaid(t, todayBack, "запиши пожалуйста", "сегодня вместо спины грудь сделал")
	for name, args := range map[string]string{
		"sets of the replaced group":  `{"date":"сегодня","groups":[{"name":"Грудь","sets":7}],"whole":true}`,
		"weight and reps of its own":  `{"date":"сегодня","groups":[{"name":"Грудь","exercises":[{"name":"Жим","done":[{"weight":80,"reps":8}]}]}]}`,
		"a count made of blank sets":  `{"date":"сегодня","groups":[{"name":"Грудь","exercises":[{"name":"Жим","done":[{},{},{},{}]}]}]}`,
		"a count of repeated entries": `{"date":"сегодня","groups":[{"name":"Грудь","exercises":[{"name":"Жим","done":[{"times":4}]}]}]}`,
		"exercises of the old group":  `{"date":"сегодня","groups":[{"name":"Грудь","exercises":[{"name":"Нижняя тяга"},{"name":"Верхняя тяга"}]}],"whole":true}`,
	} {
		if _, err := do(t, s, "save_workout", args); err == nil {
			t.Errorf("%s was recorded", name)
		} else {
			contains(t, err.Error(), "не записано")
		}
	}
	if len(g.told) != 0 {
		t.Fatalf("told %+v", g.told)
	}
	_, err := do(t, s, "save_workout", `{"date":"сегодня","groups":[{"name":"Грудь","sets":7,"exercises":[{"name":"Нижняя тяга"}]}]}`)
	contains(t, err.Error(), "«Грудь»: подходы 7", "as_last", "by_plan", "«Нижняя тяга» записано в группе «Спина»")
	if _, err := do(t, s, "save_workout", `{"date":"сегодня","groups":[{"name":"Грудь"}],"whole":true}`); err != nil {
		t.Fatal(err)
	}
	if len(g.told) != 1 || g.told[0].Groups[0].Sets != 0 {
		t.Errorf("told %+v", g.told)
	}
}

func TestFiguresHeSaidInAnyFormAreWritten(t *testing.T) {
	for name, c := range map[string]struct{ before, asked, args string }{
		"words":                   {"", "жим шесть подходов по три раза по восемьдесят", `{"date":"сегодня","groups":[{"name":"Грудь","sets":6,"exercises":[{"name":"Жим","done":[{"weight":80,"reps":3,"times":6}]}]}]}`},
		"a pair":                  {"", "сделал пару подходов на грудь", `{"date":"сегодня","groups":[{"name":"Грудь","sets":2}]}`},
		"an earlier message":      {"грудь, 5 подходов", "запиши это", `{"date":"сегодня","groups":[{"name":"Грудь","sets":5}]}`},
		"a sum of exercises":      {"", "жим 4, разводка 3", `{"date":"сегодня","groups":[{"name":"Грудь","sets":7,"exercises":[{"name":"Жим","sets":4},{"name":"Разводка","sets":3}]}]}`},
		"a half":                  {"", "жим двадцать два с половиной на десять", `{"date":"сегодня","groups":[{"name":"Грудь","exercises":[{"name":"Жим","done":[{"weight":22.5,"reps":10}]}]}]}`},
		"the figures on record":   {"", "нижнюю тягу тоже допиши", `{"date":"сегодня","groups":[{"name":"Спина","sets":7,"exercises":[{"name":"Нижняя тяга","done":[{"weight":69,"reps":5}]},{"name":"Верхняя тяга","done":[{"weight":68,"reps":5,"times":2}]}]}]}`},
		"as last time":            {"", "спину сделал как в прошлый раз", `{"date":"сегодня","groups":[{"name":"Спина","as_last":true}]}`},
		"a move he asked for":     {"", "нижняя тяга была на самом деле на грудь", `{"date":"сегодня","groups":[{"name":"Грудь","exercises":[{"name":"Нижняя тяга"}]}]}`},
		"as the program sets out": {"", "грудь по программе", `{"date":"сегодня","groups":[{"name":"Грудь","by_plan":true}]}`},
	} {
		records := todayBack
		if name == "as last time" {
			records = pastBack
		}
		g, s := sportDeskSaid(t, records, c.before, c.asked)
		if _, err := do(t, s, "save_workout", c.args); err != nil {
			t.Errorf("%s: %v", name, err)
		} else if len(g.told) != 1 {
			t.Errorf("%s: told %+v", name, g.told)
		}
	}
}
