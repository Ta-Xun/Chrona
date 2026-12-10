package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"unsafe"
)

var (
	dpapi        = syscall.NewLazyDLL("crypt32.dll")
	protectKey   = dpapi.NewProc("CryptProtectData")
	unprotectKey = dpapi.NewProc("CryptUnprotectData")
	localFree    = kernel.NewProc("LocalFree")
)

type aiSettingsFile struct {
	Address      string `json:"address"`
	Model        string `json:"model"`
	ProtectedKey []byte `json:"protected_key,omitempty"`
}

func windowsKey(procedure *syscall.LazyProc, input []byte) ([]byte, error) {
	if len(input) == 0 {
		return nil, nil
	}
	type blob struct {
		size uint32
		data *byte
	}
	from := blob{uint32(len(input)), &input[0]}
	var out blob
	const noPrompt = 1 // CRYPTPROTECT_UI_FORBIDDEN
	ok, _, err := procedure.Call(uintptr(unsafe.Pointer(&from)), 0, 0, 0, 0, noPrompt, uintptr(unsafe.Pointer(&out)))
	runtime.KeepAlive(input)
	if ok == 0 {
		return nil, err
	}
	defer localFree.Call(uintptr(unsafe.Pointer(out.data)))
	result := make([]byte, int(out.size))
	copy(result, unsafe.Slice(out.data, len(result)))
	return result, nil
}

func aiSettingsPath(database string) string {
	return filepath.Join(filepath.Dir(database), "ai-settings.json")
}

func loadAISettings(path string) (aiConfig, error) {
	config := aiConfig{Address: defaultAIAddress, Model: defaultAIModel}
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return config, nil
	}
	if err != nil {
		return config, fmt.Errorf("无法读取模型设置: %w", err)
	}
	var file aiSettingsFile
	if err := json.Unmarshal(raw, &file); err != nil {
		return config, errors.New("模型设置文件无法读取，可以重新填写后保存")
	}
	config.Address, config.Model = file.Address, file.Model
	key, err := windowsKey(unprotectKey, file.ProtectedKey)
	if err != nil {
		return config, errors.New("已保存的密钥无法解密，请重新填写")
	}
	config.Key = string(key)
	clear(key)
	return config, nil
}

func saveAISettings(path string, config aiConfig) error {
	protected, err := windowsKey(protectKey, []byte(config.Key))
	if err != nil {
		return fmt.Errorf("Windows 无法保护模型密钥: %w", err)
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	temp, err := os.CreateTemp(dir, ".appclock-ai-*")
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name())
	writeErr := json.NewEncoder(temp).Encode(aiSettingsFile{config.Address, config.Model, protected})
	if err := errors.Join(writeErr, temp.Close()); err != nil {
		return err
	}
	return os.Rename(temp.Name(), path)
}
