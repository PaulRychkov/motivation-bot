package logic

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

const (
	BrowserOK         = "ok"
	BrowserAbsent     = "absent"
	BrowserUnreadable = "unreadable"

	laptopKindUseful = "useful"
	laptopKindRemote = "remote"
	laptopKindRest   = "rest"
	laptopKindIdle   = "idle"
)

var laptopDistractingCategories = map[string]bool{
	"entertainment_video": true,
	"games":               true,
	"social":              true,
	"news":                true,
	"shopping":            true,
}

type LaptopTotals struct {
	Useful  int `json:"useful_seconds"`
	Remote  int `json:"remote_seconds"`
	Rest    int `json:"rest_seconds"`
	Idle    int `json:"inactive_screen_seconds"`
	Unknown int `json:"unknown_seconds"`
}

type LaptopActivity struct {
	Activity string `json:"activity"`
	Kind     string `json:"kind"`
	Category string `json:"category"`
	Seconds  int    `json:"seconds"`
}

type BrowserVisit struct {
	Time            *time.Time `json:"time,omitempty"`
	URL             string     `json:"url"`
	Title           string     `json:"title"`
	Domain          string     `json:"domain"`
	Origin          string     `json:"origin"`
	OriginDevice    string     `json:"origin_device"`
	DurationSeconds int        `json:"duration_seconds"`
	Browser         string     `json:"browser"`
	DeviceID        string     `json:"device_id"`
}

type BrowserYouTube struct {
	Time         *time.Time `json:"time,omitempty"`
	Title        string     `json:"title"`
	URL          string     `json:"url"`
	Origin       string     `json:"origin"`
	OriginDevice string     `json:"origin_device"`
}

type BrowserDomain struct {
	Domain  string `json:"domain"`
	Visits  int    `json:"visits"`
	Seconds int    `json:"seconds"`
}

type BrowserReport struct {
	Visits   []BrowserVisit   `json:"visits"`
	YouTube  []BrowserYouTube `json:"youtube"`
	ByDomain []BrowserDomain  `json:"by_domain"`
}

type LaptopReport struct {
	Date         string           `json:"date"`
	Totals       LaptopTotals     `json:"totals"`
	Activities   []LaptopActivity `json:"activities"`
	Segments     int              `json:"segments"`
	Browser      *BrowserReport   `json:"browser,omitempty"`
	BrowserState string           `json:"browser_state"`
}

func (r LaptopReport) Recorded() bool {
	t := r.Totals
	return r.Segments > 0 || t.Useful+t.Remote+t.Rest+t.Idle+t.Unknown > 0
}

func (r LaptopReport) UsefulSeconds() int {
	return r.Totals.Useful + r.Totals.Remote
}

type rawLaptopReport struct {
	Date       string           `json:"date"`
	Totals     LaptopTotals     `json:"totals"`
	Activities []LaptopActivity `json:"activities"`
	Segments   int              `json:"segments"`
	Browser    json.RawMessage  `json:"browser"`
}

type rawBrowserVisit struct {
	Time            string  `json:"time"`
	URL             string  `json:"url"`
	Title           string  `json:"title"`
	Domain          string  `json:"domain"`
	Origin          string  `json:"origin"`
	OriginDevice    string  `json:"origin_device"`
	DurationSeconds float64 `json:"duration_seconds"`
	Browser         string  `json:"browser"`
	DeviceID        string  `json:"device_id"`
}

type rawBrowserYouTube struct {
	Time         string `json:"time"`
	Title        string `json:"title"`
	URL          string `json:"url"`
	Origin       string `json:"origin"`
	OriginDevice string `json:"origin_device"`
}

type rawBrowserDomain struct {
	Domain  string  `json:"domain"`
	Visits  float64 `json:"visits"`
	Seconds float64 `json:"seconds"`
}

type rawBrowserReport struct {
	Visits   []rawBrowserVisit   `json:"visits"`
	YouTube  []rawBrowserYouTube `json:"youtube"`
	ByDomain []rawBrowserDomain  `json:"by_domain"`
}

func ParseLaptopReport(raw []byte, loc *time.Location) (LaptopReport, error) {
	if loc == nil {
		loc = time.UTC
	}
	var base rawLaptopReport
	if err := json.Unmarshal(raw, &base); err != nil {
		return LaptopReport{}, fmt.Errorf("отчёт активности ноутбука: %w", err)
	}
	out := LaptopReport{
		Date:         base.Date,
		Totals:       base.Totals,
		Activities:   base.Activities,
		Segments:     base.Segments,
		BrowserState: BrowserAbsent,
	}
	if out.Activities == nil {
		out.Activities = []LaptopActivity{}
	}
	trimmed := bytes.TrimSpace(base.Browser)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return out, nil
	}
	var rb rawBrowserReport
	if err := json.Unmarshal(trimmed, &rb); err != nil {
		out.BrowserState = BrowserUnreadable
		return out, nil
	}
	browser := &BrowserReport{Visits: []BrowserVisit{}, YouTube: []BrowserYouTube{}, ByDomain: []BrowserDomain{}}
	for _, v := range rb.Visits {
		browser.Visits = append(browser.Visits, BrowserVisit{
			Time: parseFlexibleTime(v.Time, loc), URL: v.URL, Title: strings.TrimSpace(v.Title), Domain: v.Domain,
			Origin: v.Origin, OriginDevice: v.OriginDevice, DurationSeconds: int(v.DurationSeconds),
			Browser: v.Browser, DeviceID: v.DeviceID,
		})
	}
	for _, y := range rb.YouTube {
		browser.YouTube = append(browser.YouTube, BrowserYouTube{
			Time: parseFlexibleTime(y.Time, loc), Title: strings.TrimSpace(y.Title), URL: y.URL,
			Origin: y.Origin, OriginDevice: y.OriginDevice,
		})
	}
	for _, d := range rb.ByDomain {
		browser.ByDomain = append(browser.ByDomain, BrowserDomain{Domain: d.Domain, Visits: int(d.Visits), Seconds: int(d.Seconds)})
	}
	out.Browser = browser
	out.BrowserState = BrowserOK
	return out, nil
}

func parseFlexibleTime(value string, loc *time.Location) *time.Time {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil
	}
	if t, err := time.Parse(time.RFC3339Nano, value); err == nil {
		return &t
	}
	for _, layout := range []string{"2006-01-02T15:04:05", "2006-01-02 15:04:05", "2006-01-02T15:04"} {
		if t, err := time.ParseInLocation(layout, value, loc); err == nil {
			return &t
		}
	}
	return nil
}

func LaptopActivityClass(kind, category string) DayClass {
	switch kind {
	case laptopKindUseful, laptopKindRemote:
		return ClassProductive
	case laptopKindRest:
		if laptopDistractingCategories[category] {
			return ClassDistraction
		}
		return ClassNeutral
	case laptopKindIdle:
		return ClassUnknown
	}
	return ClassNeutral
}
