package logic

import (
	"encoding/json"
	"sort"
	"time"

	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

const (
	DefaultPhoneOpenCap = 15 * time.Minute
	PhoneTimelineMargin = 3 * time.Hour
	phoneMergeGap       = 5 * time.Second
	phoneMediaMaxTail   = 4 * time.Hour
	bandApp             = "com.xiaomi.wearable"
)

type TimelineOptions struct {
	OpenCap      time.Duration
	CoveredUntil time.Time
	Location     *time.Location
}

type PhoneAppInterval struct {
	Package  string    `json:"package"`
	Label    string    `json:"label"`
	Category string    `json:"category"`
	Start    time.Time `json:"start"`
	End      time.Time `json:"end"`
	Seconds  int       `json:"seconds"`
}

type PhoneScreenInterval struct {
	Start   time.Time `json:"start"`
	End     time.Time `json:"end"`
	Seconds int       `json:"seconds"`
}

type PhoneMediaInterval struct {
	Package  string    `json:"package"`
	Label    string    `json:"label"`
	Category string    `json:"category"`
	Title    string    `json:"title"`
	Artist   string    `json:"artist"`
	Start    time.Time `json:"start"`
	End      time.Time `json:"end"`
	Seconds  int       `json:"seconds"`
}

type PhoneAppTotal struct {
	Package  string `json:"package"`
	Label    string `json:"label"`
	Category string `json:"category"`
	Seconds  int    `json:"seconds"`
}

type PhoneMediaTotal struct {
	Package  string `json:"package"`
	Label    string `json:"label"`
	Category string `json:"category"`
	Title    string `json:"title"`
	Artist   string `json:"artist"`
	Seconds  int    `json:"seconds"`
}

type PhoneTimeline struct {
	Date               string                `json:"date,omitempty"`
	Timezone           string                `json:"timezone,omitempty"`
	From               time.Time             `json:"from"`
	To                 time.Time             `json:"to"`
	Events             int                   `json:"events"`
	LastEventAt        *time.Time            `json:"last_event_at"`
	CoveredUntil       *time.Time            `json:"covered_until"`
	Unlocks            int                   `json:"unlocks"`
	ScreenOns          int                   `json:"screen_ons"`
	ScreenOnSeconds    int                   `json:"screen_on_seconds"`
	ForegroundSeconds  int                   `json:"foreground_seconds"`
	DistractingSeconds int                   `json:"distracting_seconds"`
	ByCategory         map[string]int        `json:"by_category_seconds"`
	Apps               []PhoneAppInterval    `json:"apps"`
	Screen             []PhoneScreenInterval `json:"screen"`
	Media              []PhoneMediaInterval  `json:"media"`
	AppTotals          []PhoneAppTotal       `json:"app_totals"`
	MediaTotals        []PhoneMediaTotal     `json:"media_totals"`
}

func (t PhoneTimeline) Pickups() int {
	if t.Unlocks > 0 {
		return t.Unlocks
	}
	return t.ScreenOns
}

type openPhoneApp struct {
	pkg, label, category string
	start, last          time.Time
}

type openPhoneSpan struct {
	start, last time.Time
}

type openPhoneMedia struct {
	pkg, label, category, title, artist string
	start, last, expectedEnd            time.Time
}

type timelineBuilder struct {
	from, to time.Time
	opts     TimelineOptions
	app      *openPhoneApp
	screen   *openPhoneSpan
	media    map[string]*openPhoneMedia
	locked   bool
	fetching bool
	out      PhoneTimeline
}

func BuildPhoneTimeline(events []models.DeviceEvent, from, to time.Time, opts TimelineOptions) PhoneTimeline {
	if opts.OpenCap <= 0 {
		opts.OpenCap = DefaultPhoneOpenCap
	}
	if opts.Location == nil {
		opts.Location = time.UTC
	}
	b := &timelineBuilder{
		from:  from,
		to:    to,
		opts:  opts,
		media: map[string]*openPhoneMedia{},
		out: PhoneTimeline{
			From:        from.In(opts.Location),
			To:          to.In(opts.Location),
			ByCategory:  map[string]int{},
			Apps:        []PhoneAppInterval{},
			Screen:      []PhoneScreenInterval{},
			Media:       []PhoneMediaInterval{},
			AppTotals:   []PhoneAppTotal{},
			MediaTotals: []PhoneMediaTotal{},
		},
	}
	if !opts.CoveredUntil.IsZero() {
		covered := opts.CoveredUntil.In(opts.Location)
		b.out.CoveredUntil = &covered
	}
	for _, ev := range sortDeviceEvents(events) {
		b.apply(ev)
	}
	b.finish()
	b.summarize()
	return b.out
}

func sortDeviceEvents(events []models.DeviceEvent) []models.DeviceEvent {
	out := append([]models.DeviceEvent(nil), events...)
	sort.SliceStable(out, func(i, j int) bool {
		if !out[i].OccurredAt.Equal(out[j].OccurredAt) {
			return out[i].OccurredAt.Before(out[j].OccurredAt)
		}
		return phoneKindRank(out[i].Kind) < phoneKindRank(out[j].Kind)
	})
	return out
}

func phoneKindRank(kind string) int {
	switch kind {
	case PhoneAppPaused, PhoneAppStopped, PhoneScreenOff, PhoneLocked, PhoneShutdown:
		return 0
	case PhoneStartup:
		return 1
	case PhoneScreenOn:
		return 2
	case PhoneUnlocked:
		return 3
	case PhoneAppResumed:
		return 4
	case PhoneMedia:
		return 5
	}
	return 6
}

func (b *timelineBuilder) inWindow(t time.Time) bool {
	return !t.Before(b.from) && t.Before(b.to)
}

func (b *timelineBuilder) apply(ev models.DeviceEvent) {
	if IsHealthKind(ev.Kind) {
		return
	}
	t := ev.OccurredAt
	if b.inWindow(t) {
		b.out.Events++
		local := t.In(b.opts.Location)
		b.out.LastEventAt = &local
	}
	b.applyKind(ev)
	if b.screen != nil && b.screen.last.Before(t) {
		b.screen.last = t
	}
}

func (b *timelineBuilder) applyKind(ev models.DeviceEvent) {
	t := ev.OccurredAt
	switch ev.Kind {
	case PhoneAppResumed:
		if b.locked && ev.Package == bandApp {
			b.fetching = true
			return
		}
		b.ensureScreen(t)
		if b.app != nil && b.app.pkg == ev.Package {
			b.app.last = t
			return
		}
		b.closeApp(t)
		b.app = &openPhoneApp{pkg: ev.Package, label: appLabel(ev), category: NormalizeCategory(ev.Package, ev.Category), start: t, last: t}
	case PhoneAppPaused, PhoneAppStopped:
		if b.app != nil && b.app.pkg == ev.Package {
			b.closeApp(t)
		}
	case PhoneScreenOff:
		b.closeApp(t)
		b.closeScreen(t)
	case PhoneLocked:
		b.locked = true
		b.closeApp(t)
	case PhoneShutdown:
		b.closeApp(t)
		b.closeScreen(t)
		b.closeAllMedia(t)
	case PhoneStartup:
		b.closeStale(t)
		b.closeAllMediaStale(t)
	case PhoneScreenOn:
		if b.inWindow(t) {
			b.out.ScreenOns++
		}
		b.closeStale(t)
		b.screen = &openPhoneSpan{start: t, last: t}
	case PhoneUnlocked:
		if b.inWindow(t) {
			b.out.Unlocks++
		}
		b.locked, b.fetching = false, false
		b.ensureScreen(t)
	case PhoneMedia:
		b.applyMedia(ev)
	default:
		if b.app != nil && b.app.pkg == ev.Package {
			b.app.last = t
		}
	}
}

func appLabel(ev models.DeviceEvent) string {
	if ev.Label != "" {
		return ev.Label
	}
	return ev.Package
}

func (b *timelineBuilder) ensureScreen(t time.Time) {
	if b.screen == nil {
		b.screen = &openPhoneSpan{start: t, last: t}
	}
}

func (b *timelineBuilder) staleEnd(last, t time.Time) time.Time {
	end := last.Add(b.opts.OpenCap)
	if t.Before(end) {
		return t
	}
	return end
}

func (b *timelineBuilder) openEnd(last time.Time) time.Time {
	end := last.Add(b.opts.OpenCap)
	if b.opts.CoveredUntil.After(end) {
		return b.opts.CoveredUntil
	}
	return end
}

func (b *timelineBuilder) closeStale(t time.Time) {
	if b.app != nil {
		b.appendApp(*b.app, b.staleEnd(b.app.last, t))
		b.app = nil
	}
	b.endScreen(b.staleEnd(b.lastOfScreen(), t))
}

func (b *timelineBuilder) closeApp(t time.Time) {
	if b.app == nil {
		return
	}
	b.appendApp(*b.app, t)
	b.app = nil
}

func (b *timelineBuilder) closeScreen(t time.Time) { b.endScreen(t) }

func (b *timelineBuilder) lastOfScreen() time.Time {
	if b.screen == nil {
		return time.Time{}
	}
	return b.screen.last
}

func (b *timelineBuilder) endScreen(t time.Time) {
	if b.screen != nil && !b.fetching {
		b.appendScreen(*b.screen, t)
	}
	b.screen, b.fetching = nil, false
}

func (b *timelineBuilder) applyMedia(ev models.DeviceEvent) {
	t := ev.OccurredAt
	if b.app != nil && b.app.pkg == ev.Package {
		b.app.last = t
	}
	cur := b.media[ev.Package]
	switch ev.State {
	case MediaPlaying:
		if cur != nil && cur.title == ev.Title {
			cur.last = t
			cur.expectedEnd = mediaExpectedEnd(ev)
			return
		}
		b.closeMedia(ev.Package, t)
		b.media[ev.Package] = &openPhoneMedia{
			pkg: ev.Package, label: appLabel(ev), category: NormalizeCategory(ev.Package, ev.Category),
			title: ev.Title, artist: ev.Artist, start: t, last: t, expectedEnd: mediaExpectedEnd(ev),
		}
	case MediaPaused, MediaStopped:
		b.closeMedia(ev.Package, t)
	default:
		if cur != nil {
			cur.last = t
		}
	}
}

func mediaExpectedEnd(ev models.DeviceEvent) time.Time {
	var detail struct {
		DurationMS float64 `json:"duration_ms"`
		PositionMS float64 `json:"position_ms"`
	}
	if len(ev.Detail) == 0 || json.Unmarshal(ev.Detail, &detail) != nil {
		return time.Time{}
	}
	if detail.DurationMS <= 0 || detail.PositionMS < 0 || detail.PositionMS >= detail.DurationMS {
		return time.Time{}
	}
	return ev.OccurredAt.Add(time.Duration(detail.DurationMS-detail.PositionMS) * time.Millisecond)
}

func (b *timelineBuilder) closeMedia(pkg string, t time.Time) {
	cur := b.media[pkg]
	if cur == nil {
		return
	}
	b.appendMedia(*cur, t)
	delete(b.media, pkg)
}

func (b *timelineBuilder) closeAllMedia(t time.Time) {
	for _, pkg := range b.openMediaPackages() {
		b.closeMedia(pkg, t)
	}
}

func (b *timelineBuilder) closeAllMediaStale(t time.Time) {
	for _, pkg := range b.openMediaPackages() {
		b.closeMedia(pkg, b.staleEnd(b.media[pkg].last, t))
	}
}

func (b *timelineBuilder) openMediaPackages() []string {
	pkgs := make([]string, 0, len(b.media))
	for pkg := range b.media {
		pkgs = append(pkgs, pkg)
	}
	sort.Strings(pkgs)
	return pkgs
}

func (b *timelineBuilder) finish() {
	if b.app != nil {
		b.appendApp(*b.app, b.openEnd(b.app.last))
		b.app = nil
	}
	b.endScreen(b.openEnd(b.lastOfScreen()))
	for _, pkg := range b.openMediaPackages() {
		cur := b.media[pkg]
		end := b.openEnd(cur.last)
		if !cur.expectedEnd.IsZero() {
			end = cur.expectedEnd
			if limit := cur.last.Add(phoneMediaMaxTail); end.After(limit) {
				end = limit
			}
		}
		b.closeMedia(pkg, end)
	}
}

func (b *timelineBuilder) clip(start, end time.Time) (time.Time, time.Time, bool) {
	if start.Before(b.from) {
		start = b.from
	}
	if end.After(b.to) {
		end = b.to
	}
	return start, end, end.After(start)
}

func spanSeconds(start, end time.Time) int {
	return int(end.Sub(start) / time.Second)
}

func (b *timelineBuilder) appendApp(app openPhoneApp, end time.Time) {
	start, end, ok := b.clip(app.start, end)
	if !ok {
		return
	}
	loc := b.opts.Location
	if n := len(b.out.Apps); n > 0 {
		prev := &b.out.Apps[n-1]
		if prev.Package == app.pkg && !start.Before(prev.End) && start.Sub(prev.End) <= phoneMergeGap {
			prev.End = end.In(loc)
			prev.Seconds = spanSeconds(prev.Start, prev.End)
			return
		}
	}
	b.out.Apps = append(b.out.Apps, PhoneAppInterval{
		Package: app.pkg, Label: app.label, Category: app.category,
		Start: start.In(loc), End: end.In(loc), Seconds: spanSeconds(start, end),
	})
}

func (b *timelineBuilder) appendScreen(span openPhoneSpan, end time.Time) {
	start, end, ok := b.clip(span.start, end)
	if !ok {
		return
	}
	loc := b.opts.Location
	b.out.Screen = append(b.out.Screen, PhoneScreenInterval{Start: start.In(loc), End: end.In(loc), Seconds: spanSeconds(start, end)})
}

func (b *timelineBuilder) appendMedia(m openPhoneMedia, end time.Time) {
	start, end, ok := b.clip(m.start, end)
	if !ok {
		return
	}
	loc := b.opts.Location
	b.out.Media = append(b.out.Media, PhoneMediaInterval{
		Package: m.pkg, Label: m.label, Category: m.category, Title: m.title, Artist: m.artist,
		Start: start.In(loc), End: end.In(loc), Seconds: spanSeconds(start, end),
	})
}

func (b *timelineBuilder) summarize() {
	sort.SliceStable(b.out.Media, func(i, j int) bool { return b.out.Media[i].Start.Before(b.out.Media[j].Start) })
	apps := map[string]*PhoneAppTotal{}
	var appOrder []string
	for _, iv := range b.out.Apps {
		b.out.ForegroundSeconds += iv.Seconds
		b.out.ByCategory[iv.Category] += iv.Seconds
		if Distracting(iv.Category) {
			b.out.DistractingSeconds += iv.Seconds
		}
		total, ok := apps[iv.Package]
		if !ok {
			total = &PhoneAppTotal{Package: iv.Package}
			apps[iv.Package] = total
			appOrder = append(appOrder, iv.Package)
		}
		total.Label, total.Category = iv.Label, iv.Category
		total.Seconds += iv.Seconds
	}
	for _, pkg := range appOrder {
		b.out.AppTotals = append(b.out.AppTotals, *apps[pkg])
	}
	sort.SliceStable(b.out.AppTotals, func(i, j int) bool { return b.out.AppTotals[i].Seconds > b.out.AppTotals[j].Seconds })

	for _, iv := range b.out.Screen {
		b.out.ScreenOnSeconds += iv.Seconds
	}

	media := map[[2]string]*PhoneMediaTotal{}
	var mediaOrder [][2]string
	for _, iv := range b.out.Media {
		key := [2]string{iv.Package, iv.Title}
		total, ok := media[key]
		if !ok {
			total = &PhoneMediaTotal{Package: iv.Package, Label: iv.Label, Category: iv.Category, Title: iv.Title, Artist: iv.Artist}
			media[key] = total
			mediaOrder = append(mediaOrder, key)
		}
		total.Seconds += iv.Seconds
	}
	for _, key := range mediaOrder {
		b.out.MediaTotals = append(b.out.MediaTotals, *media[key])
	}
	sort.SliceStable(b.out.MediaTotals, func(i, j int) bool { return b.out.MediaTotals[i].Seconds > b.out.MediaTotals[j].Seconds })
}
