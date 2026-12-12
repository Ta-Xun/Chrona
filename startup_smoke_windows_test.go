package main

import (
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

// The release script points this test at the actual extracted portable package.
// No default database or real startup registration is touched by this test.
func TestPortableTrayStartup(t *testing.T) {
	executable := os.Getenv("CHRONA_SMOKE_EXE")
	if executable == "" {
		t.Skip("set CHRONA_SMOKE_EXE to an extracted portable GUI executable")
	}
	directory := t.TempDir()
	database := filepath.Join(directory, "Fresh User Data", "usage.sqlite3")
	app := exec.Command(executable, "dashboard", "-tray", "-db", database)
	app.Env = append(os.Environ(), "LOCALAPPDATA="+directory)
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- app.Wait() }()
	sum := sha256.Sum256([]byte(strings.ToLower(database)))
	class, _ := syscall.UTF16PtrFromString(fmt.Sprintf("AppClockDashboard-%x", sum[:8]))
	var window uintptr
	t.Cleanup(func() {
		if window != 0 {
			postMessage.Call(window, wmCommand, trayExitID, 0)
		}
		select {
		case <-done:
		case <-time.After(4 * time.Second):
			_ = app.Process.Kill()
			<-done
		}
	})
	ready := false
	for deadline := time.Now().Add(15 * time.Second); time.Now().Before(deadline); {
		window, _, _ = findWindow.Call(uintptr(unsafe.Pointer(class)), 0)
		raw, _ := os.ReadFile(filepath.Join(filepath.Dir(database), "startup.log"))
		if strings.Contains(string(raw), `"event":"collector_ready"`) {
			ready = true
			break
		}
		select {
		case err := <-done:
			done <- err
			t.Fatalf("portable executable exited before recording: %v", err)
		default:
		}
		time.Sleep(30 * time.Millisecond)
	}
	if !ready || window == 0 {
		t.Fatalf("fresh tray startup did not begin collecting (ready=%v window=%d)", ready, window)
	}
	if visible, _, _ := windowVisible.Call(window); visible != 0 {
		t.Fatal("tray startup opened a main window")
	}
	db, err := openDatabase(database, false)
	if err != nil {
		t.Fatal(err)
	}
	defer db.close()
	readHeartbeat := func() int64 {
		query, err := db.prepare("SELECT heartbeat FROM runs ORDER BY started DESC LIMIT 1")
		if err != nil {
			t.Fatal(err)
		}
		defer query.close()
		row, err := query.next()
		if err != nil || !row {
			t.Fatalf("collector ready without saved database run: %v", err)
		}
		return query.number(0)
	}
	first := readHeartbeat()
	advanced := false
	for deadline := time.Now().Add(9 * time.Second); time.Now().Before(deadline); {
		if readHeartbeat() > first {
			advanced = true
			break
		}
		time.Sleep(80 * time.Millisecond)
	}
	if !advanced {
		t.Fatal("tray process is alive but not writing usage heartbeats")
	}
	// Replaying the registered command must not create a competing collector.
	duplicateContext, cancelDuplicate := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancelDuplicate()
	duplicate := exec.CommandContext(duplicateContext, executable, "dashboard", "-tray", "-db", database)
	if err := duplicate.Run(); err != nil {
		t.Fatalf("duplicate login invocation: %v", err)
	}
	stopContext, cancelStop := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancelStop()
	if err := exec.CommandContext(stopContext, executable, "quit", "-db", database).Run(); err != nil {
		t.Fatalf("portable graceful shutdown: %v", err)
	}
	select {
	case err := <-done:
		done <- err
		if err != nil {
			t.Fatalf("collector did not exit cleanly: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("quit returned while collector process was still running")
	}
}
