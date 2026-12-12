package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCollectorRetriesTransientFailureAndRecovers(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	attempts := 0
	var states []collectorStatus
	failure := errors.New("database temporarily unavailable")
	superviseDashboardCollector(ctx, func(ready func()) error {
		attempts++
		if attempts == 1 {
			return failure
		}
		ready()
		cancel()
		return nil
	}, func(state collectorStatus) { states = append(states, state) }, time.Millisecond)
	if attempts != 2 || len(states) != 2 || !errors.Is(states[0].err, failure) || !states[1].owned || states[1].err != nil {
		t.Fatalf("collector did not recover: attempts=%d states=%+v", attempts, states)
	}
}

func TestCollectorRetriesBusyAndStopsPromptlyOnExit(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	attempts := 0
	superviseDashboardCollector(ctx, func(func()) error {
		attempts++
		return errCollectorBusy
	}, func(state collectorStatus) {
		if state.err != nil || state.owned {
			t.Errorf("busy collector should wait: %+v", state)
		}
		cancel()
	}, time.Hour)
	if attempts != 1 {
		t.Fatalf("retried after shutdown: %d", attempts)
	}
}

func TestStartupLifecycleLogIsLocalAndBounded(t *testing.T) {
	directory := t.TempDir()
	database := filepath.Join(directory, "usage.sqlite3")
	writeStartupEvent(database, "launch", "tray")
	writeStartupEvent(database, "collector_ready", "")
	path := filepath.Join(directory, "startup.log")
	raw, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(raw), `"event":"collector_ready"`) {
		t.Fatalf("missing ready event: %s %v", raw, err)
	}
	if err = os.WriteFile(path, make([]byte, 257*1024), 0600); err != nil {
		t.Fatal(err)
	}
	writeStartupEvent(database, "launch", "tray")
	info, err := os.Stat(path)
	if err != nil || info.Size() > 1024 {
		t.Fatalf("log did not rotate: %v %v", info, err)
	}
	if _, err = os.Stat(path + ".previous"); err != nil {
		t.Fatal(err)
	}
}
