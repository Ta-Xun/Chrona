package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"
)

// Local lifecycle events contain no application usage, chat, or credentials.
func writeStartupEvent(database, event, detail string) {
	directory := filepath.Dir(database)
	if os.MkdirAll(directory, 0700) != nil {
		return
	}
	path := filepath.Join(directory, "startup.log")
	if info, err := os.Stat(path); err == nil && info.Size() > 256*1024 {
		previous := path + ".previous"
		_ = os.Remove(previous)
		_ = os.Rename(path, previous)
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		return
	}
	defer file.Close()
	_ = json.NewEncoder(file).Encode(struct {
		Time   string `json:"time"`
		Event  string `json:"event"`
		Detail string `json:"detail,omitempty"`
	}{time.Now().Format(time.RFC3339Nano), event, detail})
}

// Retry startup and mid-session failures instead of leaving an idle tray process.
func superviseDashboardCollector(ctx context.Context, attempt func(func()) error, publish func(collectorStatus), retry time.Duration) {
	for ctx.Err() == nil {
		err := attempt(func() { publish(collectorStatus{owned: true}) })
		if ctx.Err() != nil {
			return
		}
		state := collectorStatus{err: err}
		if errors.Is(err, errCollectorBusy) {
			state.err = nil
		}
		publish(state)
		timer := time.NewTimer(retry)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}
