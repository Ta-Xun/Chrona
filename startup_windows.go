package main

import (
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"unsafe"
)

const (
	startupRegPath         = `Software\Microsoft\Windows\CurrentVersion\Run`
	startupApprovalPath    = `Software\Microsoft\Windows\CurrentVersion\Explorer\StartupApproved\Run`
	startupValueName       = "Chrona"
	legacyStartupValueName = "AppClockTimer"
)

var createRegistryKey = registry.NewProc("RegCreateKeyExW")

type startupValue struct {
	kind    uint32
	data    []byte
	present bool
}

// Paths are explicit so regression tests use their own registry subtree.
type startupManager struct {
	runPath, approvalPath, executable string
}

type startupState struct {
	enabled bool
	note    string
}

func currentStartupManager() (startupManager, error) {
	executable, err := os.Executable()
	if err == nil && strings.EqualFold(filepath.Base(executable), "ChronaCLI.exe") {
		executable = filepath.Join(filepath.Dir(executable), "Chrona.exe")
	}
	return startupManager{startupRegPath, startupApprovalPath, executable}, err
}

func openStartupRegistry(path string, access uint32, create bool) (syscall.Handle, error) {
	name, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return 0, err
	}
	var key syscall.Handle
	if !create {
		err = syscall.RegOpenKeyEx(syscall.HKEY_CURRENT_USER, name, 0, access, &key)
	} else {
		code, _, _ := createRegistryKey.Call(uintptr(syscall.HKEY_CURRENT_USER), uintptr(unsafe.Pointer(name)),
			0, 0, 0, uintptr(access), 0, uintptr(unsafe.Pointer(&key)), 0)
		if code != 0 {
			err = syscall.Errno(code)
		}
	}
	runtime.KeepAlive(name)
	return key, err
}

func readStartupValue(path, name string) (startupValue, error) {
	key, err := openStartupRegistry(path, syscall.KEY_QUERY_VALUE, false)
	if errors.Is(err, syscall.ERROR_FILE_NOT_FOUND) {
		return startupValue{}, nil
	}
	if err != nil {
		return startupValue{}, err
	}
	defer syscall.RegCloseKey(key)
	valueName, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return startupValue{}, err
	}
	var value startupValue
	for range 4 {
		var size uint32
		err = syscall.RegQueryValueEx(key, valueName, nil, &value.kind, nil, &size)
		if errors.Is(err, syscall.ERROR_FILE_NOT_FOUND) {
			return startupValue{}, nil
		}
		if err != nil {
			return startupValue{}, err
		}
		if size > 64*1024 {
			return startupValue{}, errors.New("登录启动项过大")
		}
		value.data = make([]byte, max(size, 1))
		err = syscall.RegQueryValueEx(key, valueName, nil, &value.kind, &value.data[0], &size)
		if errors.Is(err, syscall.ERROR_MORE_DATA) {
			continue
		}
		if err != nil {
			return startupValue{}, err
		}
		value.data, value.present = value.data[:size], true
		return value, nil
	}
	return startupValue{}, errors.New("登录启动项正在修改，请重试")
}

func writeStartupValue(path, name string, value startupValue) error {
	key, err := openStartupRegistry(path, syscall.KEY_SET_VALUE, value.present)
	if errors.Is(err, syscall.ERROR_FILE_NOT_FOUND) && !value.present {
		return nil
	}
	if err != nil {
		return err
	}
	defer syscall.RegCloseKey(key)
	valueName, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return err
	}
	var code uintptr
	if !value.present {
		code, _, _ = deleteRegistryValue.Call(uintptr(key), uintptr(unsafe.Pointer(valueName)))
		if syscall.Errno(code) == syscall.ERROR_FILE_NOT_FOUND {
			return nil
		}
	} else {
		var data uintptr
		if len(value.data) != 0 {
			data = uintptr(unsafe.Pointer(&value.data[0]))
		}
		code, _, _ = setRegistryValue.Call(uintptr(key), uintptr(unsafe.Pointer(valueName)), 0,
			uintptr(value.kind), data, uintptr(len(value.data)))
	}
	runtime.KeepAlive(valueName)
	runtime.KeepAlive(value.data)
	if code != 0 {
		return syscall.Errno(code)
	}
	return nil
}

func (m startupManager) command() (startupValue, error) {
	if !filepath.IsAbs(m.executable) {
		return startupValue{}, errors.New("Chrona 启动路径必须为绝对路径")
	}
	info, err := os.Stat(m.executable)
	if err != nil {
		return startupValue{}, err
	}
	if info.IsDir() {
		return startupValue{}, errors.New("Chrona 启动路径不是程序文件")
	}
	command, err := syscall.UTF16FromString(`"` + filepath.Clean(m.executable) + `" dashboard -tray`)
	if err != nil {
		return startupValue{}, err
	}
	if len(command) > 260 {
		return startupValue{}, errors.New("Chrona 路径太长，请移到较短路径后重新开启登录启动")
	}
	data := make([]byte, len(command)*2)
	for i, c := range command {
		binary.LittleEndian.PutUint16(data[i*2:], c)
	}
	return startupValue{syscall.REG_SZ, data, true}, nil
}

func startupCommandText(value startupValue) string {
	if value.kind != syscall.REG_SZ || len(value.data)%2 != 0 {
		return ""
	}
	chars := make([]uint16, len(value.data)/2)
	for i := range chars {
		chars[i] = binary.LittleEndian.Uint16(value.data[i*2:])
	}
	return syscall.UTF16ToString(chars)
}

func (m startupManager) state() (startupState, error) {
	name := startupValueName
	command, err := readStartupValue(m.runPath, name)
	if err != nil {
		return startupState{}, err
	}
	if !command.present {
		name = legacyStartupValueName
		command, err = readStartupValue(m.runPath, name)
		if err != nil {
			return startupState{}, err
		}
	}
	if !command.present {
		return startupState{note: "开启后，Chrona 会在登录时自动记录。"}, nil
	}
	expected, err := m.command()
	if err != nil {
		return startupState{}, err
	}
	if !strings.EqualFold(startupCommandText(command), startupCommandText(expected)) {
		return startupState{note: "启动路径已失效，重新开启可修复。"}, nil
	}
	approval, err := readStartupValue(m.approvalPath, name)
	if err != nil {
		return startupState{}, err
	}
	if approval.present {
		if approval.kind != syscall.REG_BINARY || len(approval.data) < 4 {
			return startupState{note: "Windows 启动状态异常，重新开启可修复。"}, nil
		}
		state := binary.LittleEndian.Uint32(approval.data)
		if state != 2 && state != 6 {
			return startupState{note: "Windows 未允许自启动，重新开启可修复。"}, nil
		}
	}
	return startupState{true, "已启用 Chrona，登录后在托盘记录。"}, nil
}

// A failed save restores both registration and approval, never reporting success
// with a half-written startup entry. Only our two application names are touched.
func (m startupManager) update(action func() error) (err error) {
	type savedValue struct {
		path, name string
		value      startupValue
	}
	var saved []savedValue
	for _, path := range []string{m.runPath, m.approvalPath} {
		for _, name := range []string{startupValueName, legacyStartupValueName} {
			value, readErr := readStartupValue(path, name)
			if readErr != nil {
				return readErr
			}
			saved = append(saved, savedValue{path, name, value})
		}
	}
	defer func() {
		if err != nil {
			for _, item := range saved {
				err = errors.Join(err, writeStartupValue(item.path, item.name, item.value))
			}
		}
	}()
	return action()
}

func (m startupManager) removeLegacy() error {
	return errors.Join(writeStartupValue(m.runPath, legacyStartupValueName, startupValue{}),
		writeStartupValue(m.approvalPath, legacyStartupValueName, startupValue{}))
}

func (m startupManager) set(enabled bool) error {
	return m.update(func() error {
		if !enabled {
			for _, path := range []string{m.runPath, m.approvalPath} {
				for _, name := range []string{startupValueName, legacyStartupValueName} {
					if err := writeStartupValue(path, name, startupValue{}); err != nil {
						return err
					}
				}
			}
			return nil
		}
		command, err := m.command()
		if err != nil {
			return err
		}
		if err = writeStartupValue(m.runPath, startupValueName, command); err != nil {
			return err
		}
		// Explicitly enabling in Chrona also clears Windows' previous disabled state.
		approval := startupValue{syscall.REG_BINARY, make([]byte, 12), true}
		binary.LittleEndian.PutUint32(approval.data, 2)
		if err = writeStartupValue(m.approvalPath, startupValueName, approval); err != nil {
			return err
		}
		state, err := m.state()
		if err != nil {
			return err
		}
		if !state.enabled {
			return errors.New("Windows 未确认自启动已启用，请检查系统启动应用设置")
		}
		return m.removeLegacy()
	})
}

// Upgrade the old name and refresh a moved portable application's path. A
// Windows-disabled entry stays disabled: ordinary launches do not override it.
func (m startupManager) reconcile() error {
	primary, err := readStartupValue(m.runPath, startupValueName)
	if err != nil {
		return err
	}
	legacy, err := readStartupValue(m.runPath, legacyStartupValueName)
	if err != nil {
		return err
	}
	if !primary.present && !legacy.present {
		return nil
	}
	command, err := m.command()
	if err != nil {
		return err
	}
	return m.update(func() error {
		if !primary.present {
			approval, err := readStartupValue(m.approvalPath, legacyStartupValueName)
			if err != nil {
				return err
			}
			if err = writeStartupValue(m.approvalPath, startupValueName, approval); err != nil {
				return err
			}
		}
		if err := writeStartupValue(m.runPath, startupValueName, command); err != nil {
			return err
		}
		return m.removeLegacy()
	})
}

func startupEnabled() (bool, error) {
	m, err := currentStartupManager()
	if err != nil {
		return false, err
	}
	state, err := m.state()
	return state.enabled, err
}

func toggleStartup() error {
	enabled, err := startupEnabled()
	if err != nil {
		return err
	}
	return setStartup(!enabled)
}

func setStartup(enabled bool) error {
	m, err := currentStartupManager()
	if err != nil {
		return err
	}
	if err = m.set(enabled); err != nil {
		return fmt.Errorf("保存 Chrona 登录启动设置: %w", err)
	}
	return nil
}
