package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

func TestStartupNameIsChrona(t *testing.T) {
	if startupValueName != "Chrona" {
		t.Fatalf("Windows startup entry is %q, want Chrona", startupValueName)
	}
}

func isolatedStartupManager(t *testing.T) startupManager {
	t.Helper()
	base := fmt.Sprintf(`Software\ChronaTests\Startup-%d-%d`, os.Getpid(), time.Now().UnixNano())
	executable := filepath.Join(t.TempDir(), "中文 Portable App", "Chrona.exe")
	if err := os.MkdirAll(filepath.Dir(executable), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(executable, []byte("test executable path"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		name, _ := syscall.UTF16PtrFromString(base)
		code, _, _ := registry.NewProc("RegDeleteTreeW").Call(uintptr(syscall.HKEY_CURRENT_USER), uintptr(unsafe.Pointer(name)))
		if code != 0 && syscall.Errno(code) != syscall.ERROR_FILE_NOT_FOUND {
			t.Errorf("cleanup registry: %v", syscall.Errno(code))
		}
	})
	return startupManager{base + `\Run`, base + `\Approval`, executable}
}

func putStartup(t *testing.T, path, name string, v startupValue) {
	t.Helper()
	if err := writeStartupValue(path, name, v); err != nil {
		t.Fatal(err)
	}
}

func approvalFor(state uint32) startupValue {
	value := startupValue{syscall.REG_BINARY, make([]byte, 12), true}
	binary.LittleEndian.PutUint32(value.data, state)
	return value
}

func TestStartupChecksWindowsApprovalAndCommand(t *testing.T) {
	m := isolatedStartupManager(t)
	command, err := m.command()
	if err != nil {
		t.Fatal(err)
	}
	putStartup(t, m.runPath, startupValueName, command)
	for _, test := range []struct {
		name     string
		approval startupValue
		enabled  bool
	}{
		{"missing approval is allowed", startupValue{}, true},
		{"enabled", approvalFor(2), true},
		{"enabled alternate", approvalFor(6), true},
		{"observed abnormal state", approvalFor(1), false},
		{"disabled", approvalFor(3), false},
		{"disabled alternate", approvalFor(7), false},
		{"unknown", approvalFor(42), false},
		{"truncated", startupValue{syscall.REG_BINARY, []byte{2}, true}, false},
		{"wrong registry type", startupValue{syscall.REG_SZ, make([]byte, 12), true}, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			putStartup(t, m.approvalPath, startupValueName, test.approval)
			state, err := m.state()
			if err != nil || state.enabled != test.enabled || state.note == "" {
				t.Fatalf("state=%+v error=%v", state, err)
			}
		})
	}
	putStartup(t, m.approvalPath, startupValueName, approvalFor(2))
	wrong := m
	wrong.executable = filepath.Join(t.TempDir(), "other.exe")
	if err := os.WriteFile(wrong.executable, []byte("test"), 0600); err != nil {
		t.Fatal(err)
	}
	state, err := wrong.state()
	if err != nil || state.enabled {
		t.Fatalf("stale executable path was accepted: %+v %v", state, err)
	}
}

func TestStartupEnableCreatesKeysAndRepairsDisabledLegacy(t *testing.T) {
	m := isolatedStartupManager(t)
	state, err := m.state()
	if err != nil || state.enabled {
		t.Fatalf("fresh user state: %+v %v", state, err)
	}
	if err = m.reconcile(); err != nil {
		t.Fatal(err)
	}
	v, _ := readStartupValue(m.runPath, startupValueName)
	if v.present {
		t.Fatal("ordinary first launch silently enabled startup")
	}
	command, _ := m.command()
	putStartup(t, m.runPath, legacyStartupValueName, command)
	putStartup(t, m.approvalPath, legacyStartupValueName, approvalFor(1))
	unrelated := approvalFor(3)
	putStartup(t, m.approvalPath, "UnrelatedApp", unrelated)
	putStartup(t, m.approvalPath, startupValueName, approvalFor(3))
	if err = m.set(true); err != nil {
		t.Fatal(err)
	}
	state, err = m.state()
	if err != nil || !state.enabled {
		t.Fatalf("explicit enable did not repair approval: %+v %v", state, err)
	}
	v, err = readStartupValue(m.runPath, startupValueName)
	if err != nil || startupCommandText(v) != `"`+m.executable+`" dashboard -tray` {
		t.Fatalf("invalid quoted command: %q %v", startupCommandText(v), err)
	}
	for _, path := range []string{m.runPath, m.approvalPath} {
		v, err = readStartupValue(path, legacyStartupValueName)
		if err != nil || v.present {
			t.Fatalf("legacy entry remains: %s %v", path, err)
		}
	}
	v, _ = readStartupValue(m.approvalPath, "UnrelatedApp")
	if !bytes.Equal(v.data, unrelated.data) {
		t.Fatal("changed another app's startup approval")
	}
	if err = m.set(false); err != nil {
		t.Fatal(err)
	}
	state, err = m.state()
	if err != nil || state.enabled {
		t.Fatalf("disable failed: %+v %v", state, err)
	}
	if err = m.set(true); err != nil {
		t.Fatal(err)
	}
}

func TestStartupMigrationPreservesDisabledChoiceAndUpdatesMovedPath(t *testing.T) {
	for _, disabled := range []bool{false, true} {
		t.Run(fmt.Sprint(disabled), func(t *testing.T) {
			m := isolatedStartupManager(t)
			old := m
			old.executable = filepath.Join(t.TempDir(), "Old.exe")
			if err := os.WriteFile(old.executable, []byte("old"), 0600); err != nil {
				t.Fatal(err)
			}
			command, _ := old.command()
			putStartup(t, m.runPath, legacyStartupValueName, command)
			approval := approvalFor(2)
			if disabled {
				approval = approvalFor(1)
			}
			putStartup(t, m.approvalPath, legacyStartupValueName, approval)
			if err := m.reconcile(); err != nil {
				t.Fatal(err)
			}
			state, err := m.state()
			if err != nil || state.enabled == disabled {
				t.Fatalf("migration changed approval: %+v %v", state, err)
			}
			value, _ := readStartupValue(m.runPath, startupValueName)
			if !strings.Contains(startupCommandText(value), m.executable) {
				t.Fatal("did not update moved portable path")
			}
			value, _ = readStartupValue(m.approvalPath, startupValueName)
			if !bytes.Equal(value.data, approval.data) {
				t.Fatal("migration changed Windows approval bytes")
			}
		})
	}
}

func TestStartupMigrationKeepsCanonicalWindowsChoice(t *testing.T) {
	m := isolatedStartupManager(t)
	command, _ := m.command()
	putStartup(t, m.runPath, startupValueName, command)
	putStartup(t, m.approvalPath, startupValueName, approvalFor(3))
	putStartup(t, m.runPath, legacyStartupValueName, command)
	putStartup(t, m.approvalPath, legacyStartupValueName, approvalFor(2))
	if err := m.reconcile(); err != nil {
		t.Fatal(err)
	}
	state, err := m.state()
	if err != nil || state.enabled {
		t.Fatalf("canonical disabled state overwritten: %+v %v", state, err)
	}
}

func TestStartupFailedEnableRestoresPreviousValues(t *testing.T) {
	m := isolatedStartupManager(t)
	command, _ := m.command()
	putStartup(t, m.runPath, legacyStartupValueName, command)
	putStartup(t, m.approvalPath, legacyStartupValueName, approvalFor(1))
	m.executable = filepath.Join(t.TempDir(), "missing.exe")
	if err := m.set(true); err == nil {
		t.Fatal("missing executable accepted")
	}
	value, _ := readStartupValue(m.runPath, legacyStartupValueName)
	if !bytes.Equal(value.data, command.data) {
		t.Fatal("failed enable lost previous registration")
	}
	value, _ = readStartupValue(m.runPath, startupValueName)
	if value.present {
		t.Fatal("failed enable left half-written registration")
	}
}
