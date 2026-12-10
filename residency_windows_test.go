package main

import (
	"path/filepath"
	"testing"
	"time"
)

func TestAutostartResidenceIsCountedFromLocalMidnight(t *testing.T) {
	zone := time.FixedZone("UTC+8", 8*60*60)
	midnight := time.Date(2026, 12, 5, 0, 0, 0, 0, zone)
	path := filepath.Join(t.TempDir(), "usage.sqlite3")
	db, err := openDatabase(path, true)
	if err != nil {
		t.Fatal(err)
	}
	defer db.close()
	app := application{key: `C:\apps\GameViewer\GameViewer.exe`, name: "GameViewer", birth: midnight.Add(-20 * time.Minute)}
	for i, run := range []string{"first", "restart"} {
		started := midnight.Add(time.Duration(33+i*8) * time.Minute)
		if err := db.startRun(run, started); err != nil {
			t.Fatal(err)
		}
		recorder := newRecorder()
		recorder.observe(started, map[string]application{app.key: app}, "", true)
		recorder.checkpoint(started.Add(4 * time.Minute))
		if err := db.save(run, recorder, true); err != nil {
			t.Fatal(err)
		}
	}
	now := midnight.Add(45 * time.Minute)
	result := readDashboard(path, now, periodToday, cachedMetadata())
	if result.err != nil || len(result.everyday) != 1 {
		t.Fatalf("unexpected dashboard: count=%d error=%v", len(result.everyday), result.err)
	}
	row := result.everyday[0]
	if row.resident != 45*time.Minute || row.backfilled != 37*time.Minute || row.background != 8*time.Minute || row.foreground != 0 {
		t.Errorf("autostart totals were resident=%s backfilled=%s background=%s foreground=%s", row.resident, row.backfilled, row.background, row.foreground)
	}
	cells := overviewUsageRow(row, "", false)
	if cells[2] != "00:45:00" || cells[3] != "00:00:00" || cells[4] != "00:08:00" || cells[5] != "00:37:00" {
		t.Errorf("overview should show all three portions of running time: %v", cells)
	}
	prior := readDashboard(path, now, periodYesterday, cachedMetadata())
	if prior.err != nil || len(prior.everyday) != 1 || prior.everyday[0].resident != 20*time.Minute {
		t.Errorf("previous day should contain the 20 minutes before midnight, got %+v (%v)", prior.everyday, prior.err)
	}
	if got := unionDuration(result.coverage); got != 8*time.Minute {
		t.Errorf("real foreground coverage = %v, want 8 minutes", got)
	}
}

func TestRuntimeBackfillRespectsLaunchAndManualPause(t *testing.T) {
	zone := time.FixedZone("UTC+8", 8*60*60)
	midnight := time.Date(2026, 12, 5, 0, 0, 0, 0, zone)
	at := func(minute int) time.Time { return midnight.Add(time.Duration(minute) * time.Minute) }
	path := filepath.Join(t.TempDir(), "usage.sqlite3")
	db, err := openDatabase(path, true)
	if err != nil {
		t.Fatal(err)
	}
	defer db.close()
	app := application{key: `C:\apps\GameViewer\GameViewer.exe`, name: "GameViewer", birth: at(7)}
	apps := map[string]application{app.key: app}
	if err := db.startRun("earlier", at(10)); err != nil {
		t.Fatal(err)
	}
	earlier := newRecorder()
	earlier.observe(at(10), apps, "", true)
	earlier.pause(at(14), "user_paused")
	earlier.resume(at(20), "user_resumed")
	earlier.observe(at(20), apps, "", true)
	earlier.checkpoint(at(21))
	if err := db.save("earlier", earlier, true); err != nil {
		t.Fatal(err)
	}
	if err := db.startRun("later", at(23)); err != nil {
		t.Fatal(err)
	}
	later := newRecorder()
	later.observe(at(23), apps, "", true)
	later.checkpoint(at(30))
	if err := db.save("later", later, true); err != nil {
		t.Fatal(err)
	}
	report, err := queryUsageRange(path, at(30), newUsageReportRange(periodToday, midnight))
	if err != nil || len(report.Apps) != 1 {
		t.Fatalf("unexpected report: count=%d error=%v", len(report.Apps), err)
	}
	row := report.Apps[0]
	if row.RunningSeconds != 17*60 || row.InferredRunningSeconds != 5*60 || row.BackgroundSeconds != 12*60 || row.ForegroundSeconds != 0 {
		t.Errorf("report should exclude six paused minutes and start at process birth, got %+v", row)
	}
	if report.Coverage.RecordedSeconds != 12*60 {
		t.Errorf("recorded coverage = %v seconds, want 12 minutes", report.Coverage.RecordedSeconds)
	}
}
