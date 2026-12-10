package main

import (
	"path/filepath"
	"testing"
	"time"
)

func TestIdleDetectorWaitsForObservedInactivityAndStopsOnInput(t *testing.T) {
	start := time.Date(2026, 12, 4, 9, 0, 0, 0, time.Local)
	var detector idleDetector
	if got := detector.sample(start, 1, 15*time.Minute); len(got) != 0 {
		t.Fatalf("startup counted old inactivity: %+v", got)
	}
	if got := detector.sample(start.Add(5*time.Minute-time.Second), 1, 20*time.Minute-time.Second); len(got) != 0 {
		t.Fatalf("marked time below the threshold: %+v", got)
	}
	if got := detector.sample(start.Add(5*time.Minute), 1, 20*time.Minute); len(got) != 1 ||
		!got[0].from.Equal(start) || got[0].to.Sub(start) != 5*time.Minute {
		t.Fatalf("missed the inactivity threshold: %+v", got)
	}
	at := start.Add(30*time.Minute + 2*time.Second)
	if got := detector.sample(at, 2, 2*time.Second); len(got) != 1 || got[0].to.Sub(start) != 30*time.Minute {
		t.Fatalf("did not end at the returned input: %+v", got)
	}
	if got := detector.sample(at.Add(20*time.Second), 1, 45*time.Minute); len(got) != 0 {
		t.Fatalf("an older input tick reopened a finished interval: %+v", got)
	}
	detector = idleDetector{}
	if got := detector.sample(at.Add(time.Hour), 2, time.Hour); len(got) != 0 {
		t.Fatalf("counted a gap across a reset: %+v", got)
	}
}

func TestIdleReviewsUpdateChartsWithoutRewritingOriginalUsage(t *testing.T) {
	filename := filepath.Join(t.TempDir(), "空闲修正.sqlite3")
	db, err := openDatabase(filename, true)
	if err != nil {
		t.Fatal(err)
	}
	defer db.close()
	start := time.Date(2026, 12, 4, 9, 0, 0, 0, time.Local)
	at := func(minute int) time.Time { return start.Add(time.Duration(minute) * time.Minute) }
	const run = "idle-test"
	if err := db.startRun(run, start); err != nil {
		t.Fatal(err)
	}
	chrome := application{key: "chrome", name: "chrome"}
	firefox := application{key: "firefox", name: "firefox"}
	wallpaper := application{key: "wallpaper-engine", name: "Wallpaper Engine"}
	r := newRecorder()
	r.spans = []span{
		{chrome, "foreground", at(0), at(70)},
		{firefox, "foreground", at(70), at(75)},
		{chrome, "foreground", at(75), at(120)},
		{wallpaper, "background", at(0), at(120)},
	}
	r.idle = []timeRange{{at(5), at(35)}, {at(60), at(95)}}
	r.last = at(120)
	if err := db.save(run, r, true); err != nil {
		t.Fatal(err)
	}
	first := idleReviewKey{run, "app:Google Chrome", at(5).UnixNano()}
	second := idleReviewKey{run, "app:Google Chrome", at(60).UnixNano()}
	assert := func(front, pending, total int) dashboardSnapshot {
		t.Helper()
		snapshot := readDashboard(filename, at(180), periodToday, cachedMetadata())
		if snapshot.err != nil {
			t.Fatal(snapshot.err)
		}
		rows := make(map[string]appUsage)
		for _, row := range snapshot.everyday {
			rows[row.name] = row
		}
		if got := rows["Google Chrome"]; got.foreground.Minutes() != float64(front) || got.pending.Minutes() != float64(pending) {
			t.Errorf("Chrome front=%v pending=%v, want %dm and %dm", got.foreground, got.pending, front, pending)
		}
		if rows["Firefox"].pending != 5*time.Minute || rows["Wallpaper Engine"].background != 2*time.Hour ||
			rows["Wallpaper Engine"].pending != 0 {
			t.Errorf("other app or background was affected: %+v", rows)
		}
		var chart time.Duration
		for _, bar := range snapshot.bars {
			chart += bar.foreground
		}
		if chart != time.Duration(total)*time.Minute {
			t.Errorf("chart totals %s, want %dm", chart, total)
		}
		if len(snapshot.rows) == 0 || snapshot.rows[0].foreground != 115*time.Minute {
			t.Errorf("raw usage was changed: %+v", snapshot.rows)
		}
		return snapshot
	}
	assert(115, 60, 120)
	if err := db.reviewIdle(idleReviewCommand{second, idleKeep}); err != nil {
		t.Fatal(err)
	}
	assert(115, 30, 120)
	if err := db.reviewIdle(idleReviewCommand{first, idleExclude}); err != nil {
		t.Fatal(err)
	}
	snapshot := assert(85, 0, 90)
	hour := timeRange{at(0), at(60)}
	hourRows := summarizeReviewedUsage(piecesDuring(snapshot.dailyPieces, hour), nil)
	if len(hourRows) == 0 || hourRows[0].foreground != 30*time.Minute {
		t.Errorf("selected hour did not inherit the exclusion: %+v", hourRows)
	}
	detail := readDashboardRequest(filename, at(180), dashboardRequest{
		detail: dashboardDetail{key: first.app, name: "Google Chrome", anchor: start},
	}, cachedMetadata())
	var excluded bool
	for _, piece := range detail.dailyPieces {
		excluded = excluded || piece.review == first && piece.choice == idleExclude
	}
	if detail.err != nil || !excluded || detail.bars[6].foreground != 85*time.Minute {
		t.Fatalf("excluded piece is missing from detail or was counted in trend: %+v", detail)
	}
	if err := db.reviewIdle(idleReviewCommand{first, idlePending}); err != nil {
		t.Fatal(err)
	}
	assert(115, 30, 120)
}
