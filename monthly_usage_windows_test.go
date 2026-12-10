package main

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestMonthlyUsageProvidesComparableDataWithoutPrivatePaths(t *testing.T) {
	filename := filepath.Join(t.TempDir(), "月报.sqlite3")
	db, err := openDatabase(filename, true)
	if err != nil {
		t.Fatal(err)
	}
	defer db.close()
	zone := time.FixedZone("UTC+8", 8*60*60)
	at := func(day, hour, minute int) time.Time { return time.Date(2026, 12, day, hour, minute, 0, 0, zone) }
	const run = "monthly-run"
	if err := db.startRun(run, at(1, 21, 50)); err != nil {
		t.Fatal(err)
	}
	chrome := application{key: `c:\personal\chrome.exe`, name: "chrome"}
	wallpaper := application{key: "wallpaper-engine", name: "Wallpaper Engine"}
	r := newRecorder()
	r.spans = []span{
		{chrome, "foreground", at(1, 22, 0), at(1, 23, 0)},
		{chrome, "foreground", at(1, 23, 30), at(2, 0, 10)},
		{chrome, "unknown", at(2, 0, 10), at(2, 0, 15)},
		{wallpaper, "background", at(1, 21, 50), at(2, 0, 20)},
		{chrome, "foreground", at(5, 9, 0), at(5, 10, 0)},
	}
	r.idle = []timeRange{{at(1, 22, 10), at(1, 22, 40)}, {at(1, 23, 30), at(2, 0, 10)}}
	r.last = at(2, 0, 20)
	if err := db.save(run, r, true); err != nil {
		t.Fatal(err)
	}
	const later = "dec-3-run"
	if err := db.startRun(later, at(3, 10, 0)); err != nil {
		t.Fatal(err)
	}
	r.last = at(3, 11, 0)
	if err := db.save(later, r, true); err != nil {
		t.Fatal(err)
	}
	key := idleReviewKey{run, "app:Google Chrome", at(1, 23, 30).UnixNano()}
	if err := db.reviewIdle(idleReviewCommand{key, idleExclude}); err != nil {
		t.Fatal(err)
	}
	data := readDashboardRequest(filename, at(4, 12, 0), dashboardRequest{period: periodMonth, reference: at(1, 0, 0)}, cachedMetadata())
	if data.err != nil {
		t.Fatal(data.err)
	}
	report := buildMonthlyUsageReport(data.usageData)
	if report.Month != "2026-12" || !report.ToExclusive.Equal(at(32, 0, 0)) || len(report.Days) != 31 ||
		report.Coverage.RecordedDays != 3 || report.Coverage.ElapsedDays != 4 || report.Coverage.RecordedSeconds != 210*60 {
		t.Errorf("unexpected period or collection coverage: %+v", report.Coverage)
	}
	wantTotals := monthTotals{ForegroundSeconds: 3600, PendingIdleSeconds: 1800, ExcludedIdleSeconds: 2400, UnknownForegroundSeconds: 300}
	if report.Totals != wantTotals || report.Average == nil || *report.Average != 1200 {
		t.Errorf("unexpected totals or recorded-day average: %+v %v", report.Totals, report.Average)
	}
	if report.Days[0].Totals.ExcludedIdleSeconds != 1800 || report.Days[1].Totals.ExcludedIdleSeconds != 600 ||
		report.Days[2].Coverage != "partial" || report.Days[2].Totals.ForegroundSeconds != 0 ||
		report.Days[3].Coverage != "unobserved" || report.Days[4].Coverage != "future" {
		t.Fatalf("incorrect day breakdown: %+v", report.Days[:5])
	}
	if report.Hours[22].ForegroundSeconds != 3600 || report.Hours[23].ForegroundSeconds != 0 ||
		report.Hours[0].RecordedSeconds != 1200 {
		t.Errorf("incorrect local-hour profile: %+v", report.Hours)
	}
	if len(report.Apps) != 2 || report.Apps[0].ForegroundDays != 1 || report.Apps[0].ID != report.Days[0].TopApps[0].ID ||
		report.Apps[1].BackgroundSeconds != 9000 {
		t.Errorf("incorrect app breakdown: %+v", report.Apps)
	}
	payload, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(payload), "personal") || strings.Contains(string(payload), "chrome.exe") {
		t.Errorf("internal app path in month payload: %s", payload)
	}
	previous := readDashboardRequest(filename, at(4, 12, 0), dashboardRequest{period: periodMonth, reference: at(0, 0, 0)}, cachedMetadata())
	previousReport := buildMonthlyUsageReport(previous.usageData)
	if previous.err != nil || len(previousReport.Days) != 30 || previousReport.Average != nil ||
		previousReport.Coverage.RecordedDays != 0 {
		t.Fatalf("unexpected report for an unrecorded month: %+v (%v)", previousReport.Coverage, previous.err)
	}
}
