package main

import (
	"encoding/binary"
	"fmt"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"unsafe"
)

var (
	versionDLL  = syscall.NewLazyDLL("version.dll")
	versionSize = versionDLL.NewProc("GetFileVersionInfoSizeW")
	versionInfo = versionDLL.NewProc("GetFileVersionInfoW")
	versionRead = versionDLL.NewProc("VerQueryValueW")
)

func cachedMetadata() func(string) appMetadata {
	cache := make(map[string]appMetadata)
	return func(path string) appMetadata {
		known, cached := cache[path]
		if !cached {
			known = executableMetadata(path)
			cache[path] = known
		}
		return known
	}
}

func executableMetadata(path string) appMetadata {
	if !filepath.IsAbs(path) || strings.HasPrefix(path, `\\`) {
		return appMetadata{}
	}
	name, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return appMetadata{}
	}
	size, _, _ := versionSize.Call(uintptr(unsafe.Pointer(name)), 0)
	if size == 0 || size > 1<<20 {
		return appMetadata{}
	}
	block := make([]byte, int(size))
	ok, _, _ := versionInfo.Call(uintptr(unsafe.Pointer(name)), 0, size, uintptr(unsafe.Pointer(&block[0])))
	runtime.KeepAlive(name)
	if ok == 0 {
		return appMetadata{}
	}
	read := func(section string, text bool) []byte {
		key, _ := syscall.UTF16PtrFromString(section)
		var source uintptr
		var count uint32
		ok, _, _ := versionRead.Call(uintptr(unsafe.Pointer(&block[0])), uintptr(unsafe.Pointer(key)),
			uintptr(unsafe.Pointer(&source)), uintptr(unsafe.Pointer(&count)))
		if ok == 0 || source == 0 || count == 0 || count > 512 {
			return nil
		}
		if text {
			count *= 2
		}
		value := make([]byte, int(count))
		copyMemory.Call(uintptr(unsafe.Pointer(&value[0])), source, uintptr(count))
		runtime.KeepAlive(block)
		return value
	}
	locales := make([]string, 0, 5)
	translations := read(`\VarFileInfo\Translation`, false)
	for i := 0; i+3 < len(translations); i += 4 {
		locales = append(locales, fmt.Sprintf("%04x%04x", binary.LittleEndian.Uint16(translations[i:]),
			binary.LittleEndian.Uint16(translations[i+2:])))
	}
	locales = append(locales, "080404b0", "040904b0", "040904e4")
	stringAt := func(key string) string {
		bytes := read(key, true)
		value := make([]uint16, len(bytes)/2)
		for i := range value {
			value[i] = binary.LittleEndian.Uint16(bytes[2*i:])
		}
		return strings.TrimSpace(syscall.UTF16ToString(value))
	}
	for _, locale := range locales {
		prefix := `\StringFileInfo\` + locale + `\`
		result := appMetadata{stringAt(prefix + "ProductName"), stringAt(prefix + "FileDescription")}
		if result.product != "" || result.description != "" {
			return result
		}
	}
	return appMetadata{}
}
