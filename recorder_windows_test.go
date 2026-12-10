package main

import (
	"path/filepath"
	"testing"
	"time"
)

func TestRecorderGroupsWindowsAndExcludesSleep(t *testing.T) {
	at := time.Date(2026, 12, 4, 9, 0, 0, 0, time.UTC)
	processes := map[uint32]processInfo{
		1: {name: "browser.exe", path: `C:\apps\browser.exe`, birth: at.Add(-time.Minute)},
		2: {name: "browser.exe", path: `C:\apps\browser.exe`, birth: at},
		3: {name: "wallpaper32.exe", path: `C:\wallpaper_engine\wallpaper32.exe`, birth: at},
	}
	r := newRecorder()
	observe := func(offset time.Duration, pid uint32) {
		t.Helper()
		apps, focus, known := summarizeProcesses(processes, pid)
		if len(apps) != 2 {
			t.Fatalf("want two applications, got %d", len(apps))
		}
		r.observe(at.Add(offset), apps, focus, known)
	}

	observe(0, 1)
	observe(2*time.Second, 2)
	delete(processes, 1)
	observe(3*time.Second, 2)
	observe(4*time.Second, 0)
	r.pause(at.Add(5*time.Second), "sleep")
	r.resume(at.Add(time.Minute), "wake")
	observe(time.Minute, 2)
	r.checkpoint(at.Add(time.Minute + 2*time.Second))

	totals := make(map[[2]string]time.Duration)
	for _, s := range r.spans {
		totals[[2]string{s.app.name, s.kind}] += s.end.Sub(s.start)
	}
	for key, want := range map[[2]string]time.Duration{
		{"browser", "foreground"}:          6 * time.Second,
		{"browser", "unknown"}:             time.Second,
		{"Wallpaper Engine", "background"}: 6 * time.Second,
		{"Wallpaper Engine", "unknown"}:    time.Second,
	} {
		if totals[key] != want {
			t.Errorf("%v = %s, want %s", key, totals[key], want)
		}
	}
	if got := len(r.events); got != 4 || !r.events[0].at.Equal(at.Add(-time.Minute)) {
		t.Fatalf("want two discoveries, sleep and wake, got %+v", r.events)
	}
}

func TestSQLiteClipsDaysAndUpdatesCheckpoints(t *testing.T) {
	db, err := openDatabase(filepath.Join(t.TempDir(), "计时数据.sqlite3"), true)
	if err != nil {
		t.Fatal(err)
	}
	defer db.close()
	day := time.Date(2026, 12, 4, 0, 0, 0, 0, time.Local)
	const run = "test-run"
	if err := db.exec("INSERT INTO runs (id, started, heartbeat) VALUES (?, ?, ?)", run, day.UnixNano(), day.UnixNano()); err != nil {
		t.Fatal(err)
	}
	r := newRecorder()
	apps := map[string]application{"wallpaper": {key: "wallpaper", name: "动态壁纸", birth: day.Add(-time.Hour)}}
	r.observe(day.Add(-2*time.Second), apps, "", true)
	for _, offset := range []time.Duration{time.Second, 3 * time.Second} {
		r.checkpoint(day.Add(offset))
		if err := db.save(run, r, false); err != nil {
			t.Fatal(err)
		}
	}

	for _, expected := range []struct {
		from, to time.Time
		duration time.Duration
	}{
		{day.AddDate(0, 0, -1), day, 2 * time.Second},
		{day, day.AddDate(0, 0, 1), 3 * time.Second},
	} {
		spans, err := db.spansIn(expected.from, expected.to, "壁纸")
		if err != nil || len(spans) != 1 || spans[0].end.Sub(spans[0].start) != expected.duration {
			t.Fatalf("want one clipped span of %s, got %+v (%v)", expected.duration, spans, err)
		}
	}
	events, err := db.eventsIn(day.AddDate(0, 0, -1), day, "")
	if err != nil || len(events) != 1 || !events[0].at.Equal(day.Add(-time.Hour)) {
		t.Fatalf("want original process start recorded once, got %+v (%v)", events, err)
	}
}

func TestDashboardReadsTheSameDatabaseAsAnExistingCollector(t *testing.T) {
	filename := filepath.Join(t.TempDir(), "面板.sqlite3")
	db, err := openDatabase(filename, true)
	if err != nil {
		t.Fatal(err)
	}
	defer db.close()
	at := time.Date(2026, 12, 4, 9, 0, 0, 0, time.Local)
	const run = "dashboard-test"
	if err := db.startRun(run, at); err != nil {
		t.Fatal(err)
	}
	r := newRecorder()
	apps := map[string]application{"wallpaper": {key: "wallpaper", name: "Wallpaper Engine", birth: at.Add(-time.Hour)}}
	r.observe(at, apps, "", true)
	if err := db.save(run, r, false); err != nil {
		t.Fatal(err)
	}
	first := readDashboard(filename, at, periodToday, cachedMetadata())
	if first.err != nil || !first.running || len(first.rows) != 1 || !first.rows[0].firstLaunch.Equal(at.Add(-time.Hour)) {
		t.Fatalf("want an active collector and the discovered application immediately, got %+v", first)
	}
	r.checkpoint(at.Add(5 * time.Second))
	if err := db.save(run, r, false); err != nil {
		t.Fatal(err)
	}
	next := readDashboard(filename, at.Add(5*time.Second), periodToday, cachedMetadata())
	if next.err != nil || !next.running || len(next.rows) != 1 || next.rows[0].background != 5*time.Second {
		t.Fatalf("want refreshed background time, got %+v", next)
	}
}

func TestDashboardRangesIncludeTheRightDays(t *testing.T) {
	filename := filepath.Join(t.TempDir(), "历史.sqlite3")
	db, err := openDatabase(filename, true)
	if err != nil {
		t.Fatal(err)
	}
	defer db.close()
	location := time.FixedZone("UTC+8", 8*60*60)
	wednesday := time.Date(2026, 4, 1, 12, 0, 0, 0, location)
	const run = "range-test"
	if err := db.startRun(run, wednesday.AddDate(0, 0, -3)); err != nil {
		t.Fatal(err)
	}
	app := application{key: "chrome", name: "chrome"}
	r := newRecorder()
	for i, seconds := range []int{16, 8, 4, 2} {
		start := wednesday.AddDate(0, 0, i-3)
		r.spans = append(r.spans, span{app, "foreground", start, start.Add(time.Duration(seconds) * time.Second)})
	}
	r.last = wednesday
	if err := db.save(run, r, false); err != nil {
		t.Fatal(err)
	}
	for period, seconds := range map[usagePeriod]int{periodToday: 2, periodYesterday: 4, periodWeek: 14} {
		result := readDashboard(filename, wednesday, period, cachedMetadata())
		if result.err != nil || len(result.everyday) != 1 || result.everyday[0].foreground != time.Duration(seconds)*time.Second {
			t.Errorf("%s should contain %d seconds of usage, got %+v", period.label(), seconds, result)
		}
	}
}

func TestUsageHistoryClipsSpansAndDistinguishesGapsFromZero(t *testing.T) {
	filename := filepath.Join(t.TempDir(), "用量回看.sqlite3")
	db, err := openDatabase(filename, true)
	if err != nil {
		t.Fatal(err)
	}
	defer db.close()
	zone := time.FixedZone("UTC+8", 8*60*60)
	at := func(hour, minute int) time.Time {
		return time.Date(2026, 12, 4, hour, minute, 0, 0, zone)
	}
	const run = "history-test"
	if err := db.startRun(run, at(13, 0)); err != nil {
		t.Fatal(err)
	}
	app := application{key: "chrome", name: "chrome"}
	r := newRecorder()
	r.spans = []span{
		{app, "foreground", at(14, 50), at(15, 6)},
		{app, "unknown", at(15, 6), at(15, 8)},
	}
	r.note(at(14, 25), "sleep")
	r.note(at(14, 40), "wake")
	r.note(at(15, 10), "user_paused")
	r.last = at(16, 0)
	if err := db.save(run, r, false); err != nil {
		t.Fatal(err)
	}
	overview := readDashboard(filename, at(19, 0), periodToday, cachedMetadata())
	if overview.err != nil || len(overview.bars) != 24 {
		t.Fatalf("want a local day of 24 hours, got %+v", overview)
	}
	for _, expected := range []struct {
		hour, observed, foreground, unknown int
	}{
		{12, 0, 0, 0}, {13, 60, 0, 0}, {14, 45, 10, 0}, {15, 10, 6, 2}, {16, 0, 0, 0},
	} {
		bar := overview.bars[expected.hour]
		if bar.observed.Minutes() != float64(expected.observed) || bar.foreground.Minutes() != float64(expected.foreground) ||
			bar.unknown.Minutes() != float64(expected.unknown) {
			t.Errorf("hour %d has invalid totals %+v", expected.hour, bar)
		}
	}
	if bucketCoverage(overview.bars[12]) != "未采集" || bucketCoverage(overview.bars[13]) != "已采集" ||
		bucketCoverage(overview.bars[19]) != "尚未到该时段" {
		t.Fatal("unobserved, observed without usage, and future time must remain distinct")
	}
	detail := readDashboardRequest(filename, at(19, 0), dashboardRequest{
		detail: dashboardDetail{key: overview.everyday[0].key, name: "Google Chrome", anchor: at(0, 0)},
	}, cachedMetadata())
	if detail.err != nil || len(detail.bars) != 7 || detail.bars[6].foreground != 16*time.Minute ||
		len(spansDuring(detail.dailySpans, detail.bars[6].timeRange)) != 2 ||
		detail.from.Day() != 28 || detail.from.Month() != time.November {
		t.Fatalf("incorrect recent trend or app pieces across month boundary: %+v", detail)
	}
}

func TestEverydayUsesFriendlyNamesAndDoesNotChangeRawRows(t *testing.T) {
	at := time.Date(2026, 12, 4, 9, 0, 0, 0, time.Local)
	chrome := application{key: `c:\browser\chrome.exe`, name: "chrome"}
	secondChrome := application{key: `c:\other\chrome.exe`, name: "chrome"}
	remote := application{key: `c:\program files\gameviewer\gameviewer.exe`, name: "GameViewer"}
	wallpaper := application{key: "wallpaper-engine", name: "Wallpaper Engine"}
	helper := application{key: `c:\windows\system32\updater.exe`, name: "updater"}
	usedApp := application{key: `c:\apps\music-tool.exe`, name: "music-tool"}
	noisy := application{key: `c:\apps\ambient.exe`, name: "ambient"}
	spans := []span{
		{chrome, "foreground", at, at.Add(5 * time.Second)},
		{secondChrome, "background", at, at.Add(8 * time.Second)},
		{remote, "background", at, at.Add(8 * time.Second)},
		{wallpaper, "background", at, at.Add(8 * time.Second)},
		{helper, "foreground", at, at.Add(time.Second)},
		{usedApp, "foreground", at, at.Add(time.Second)},
		{noisy, "background", at, at.Add(time.Second)},
	}
	metadata := func(path string) appMetadata {
		if path == usedApp.key {
			return appMetadata{product: "Music Studio", description: "Music Studio"}
		}
		return appMetadata{}
	}
	raw := summarizeUsage(spans, nil)
	daily := summarizeEveryday(spans, nil, metadata)
	if len(raw) != 7 || len(daily) != 4 {
		t.Fatalf("expected seven original entries and four visible apps, got raw=%+v daily=%+v", raw, daily)
	}
	want := map[string][2]time.Duration{
		"Google Chrome":    {5 * time.Second, 3 * time.Second},
		"UU 远程":            {0, 8 * time.Second},
		"Wallpaper Engine": {0, 8 * time.Second},
		"Music Studio":     {time.Second, 0},
	}
	for _, row := range daily {
		if duration, exists := want[row.name]; !exists || row.foreground != duration[0] || row.background != duration[1] {
			t.Errorf("unexpected everyday row %+v", row)
		}
	}
}
