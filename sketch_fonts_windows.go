package main

import (
	"compress/gzip"
	"embed"
	"encoding/binary"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"unsafe"
)

// Originals are packed losslessly to keep the offline executable smaller.
// A portable installation can also register .ttf/.otf files in assets/fonts.
//
//go:embed assets/fonts/*.ttf.gz
var bundledPaperFonts embed.FS

var (
	addPaperFontFile      = gdi.NewProc("AddFontResourceExW")
	removePaperFontFile   = gdi.NewProc("RemoveFontResourceExW")
	addPaperFontMemory    = gdi.NewProc("AddFontMemResourceEx")
	removePaperFontMemory = gdi.NewProc("RemoveFontMemResourceEx")
	readPaperFace         = gdi.NewProc("GetTextFaceW")
)

var paperFaces = struct {
	title, body, number, latin string
}{title: "YouYuan", body: "Microsoft YaHei UI", number: "Comic Sans MS", latin: "Comic Sans MS"}

type paperFontResources struct {
	memory []uintptr
	files  []string
}

func registerPaperFonts(hwnd uintptr, scale int) paperFontResources {
	var owned paperFontResources
	registered := make(map[string]bool)
	location, _ := os.Executable()
	for _, base := range []string{filepath.Dir(location), filepath.Dir(filepath.Dir(location))} {
		dir := filepath.Join(base, "assets", "fonts")
		entries, _ := os.ReadDir(dir)
		for _, entry := range entries {
			ext := strings.ToLower(filepath.Ext(entry.Name()))
			if entry.IsDir() || (ext != ".ttf" && ext != ".otf") {
				continue
			}
			name := filepath.Join(dir, entry.Name())
			path, err := syscall.UTF16PtrFromString(name)
			if err != nil {
				continue
			}
			if n, _, _ := addPaperFontFile.Call(uintptr(unsafe.Pointer(path)), 0x10, 0); n != 0 {
				owned.files = append(owned.files, name)
				registered[entry.Name()] = true
			}
			runtime.KeepAlive(path)
		}
	}
	entries, _ := bundledPaperFonts.ReadDir("assets/fonts")
	for _, entry := range entries {
		if !strings.HasSuffix(entry.Name(), ".gz") || registered[strings.TrimSuffix(entry.Name(), ".gz")] {
			continue
		}
		packed, err := bundledPaperFonts.Open("assets/fonts/" + entry.Name())
		if err != nil {
			continue
		}
		reader, err := gzip.NewReader(packed)
		if err == nil {
			font, readErr := readPackedFont(packed, reader)
			if readErr == nil && len(font) != 0 {
				var count uint32
				h, _, _ := addPaperFontMemory.Call(uintptr(unsafe.Pointer(&font[0])), uintptr(len(font)), 0, uintptr(unsafe.Pointer(&count)))
				runtime.KeepAlive(font)
				if h != 0 {
					owned.memory = append(owned.memory, h)
				}
			}
			reader.Close()
		}
		packed.Close()
	}
	dc, _, _ := getControlDC.Call(hwnd)
	defer releaseControlDC.Call(hwnd, dc)
	find := func(faces ...string) string {
		for _, face := range faces {
			font := paperFont(face, scale, 16, 400)
			old, _, _ := selectGDI.Call(dc, font)
			var actual [128]uint16
			readPaperFace.Call(dc, uintptr(len(actual)), uintptr(unsafe.Pointer(&actual[0])))
			selectGDI.Call(dc, old)
			deleteGDI.Call(font)
			found := syscall.UTF16ToString(actual[:])
			if strings.EqualFold(found, face) || face == "LXGW Marker Gothic" && found == "霞鹜漫黑" {
				return face
			}
		}
		return faces[len(faces)-1]
	}
	paperFaces.title = find("ZCOOL KuaiLe", "YouYuan", "Microsoft YaHei UI")
	paperFaces.body = find("LXGW Marker Gothic", "霞鹜漫黑", "YouYuan", "Microsoft YaHei UI")
	paperFaces.number = find("Shantell Sans", "Comic Sans MS")
	paperFaces.latin = find("Shantell Sans SemiBold", "Shantell Sans", "Comic Sans MS")
	return owned
}

func readPackedFont(file io.Reader, reader *gzip.Reader) ([]byte, error) {
	// The embedded file is seekable. Size the output once from the gzip trailer
	// so large Chinese fonts do not temporarily triple the workbench heap.
	if source, ok := file.(io.ReadSeeker); ok {
		if _, err := source.Seek(-4, io.SeekEnd); err == nil {
			var footer [4]byte
			if _, err = io.ReadFull(source, footer[:]); err == nil {
				size := binary.LittleEndian.Uint32(footer[:])
				if size > 0 && size <= 64<<20 {
					if _, err = source.Seek(0, io.SeekStart); err != nil {
						return nil, err
					}
					if err = reader.Reset(source); err != nil {
						return nil, err
					}
					font := make([]byte, int(size))
					_, err = io.ReadFull(reader, font)
					if err == nil {
						var end [1]byte
						_, final := reader.Read(end[:])
						if final != io.EOF {
							return nil, io.ErrUnexpectedEOF
						}
					}
					return font, err
				}
			}
		}
		if _, err := source.Seek(0, io.SeekStart); err != nil {
			return nil, err
		}
		if err := reader.Reset(source); err != nil {
			return nil, err
		}
	}
	return io.ReadAll(reader)
}

func paperFont(face string, scale, height, weight int) uintptr {
	name, _ := syscall.UTF16PtrFromString(face)
	font, _, _ := createFont.Call(uintptr(-sketchScale(scale, height)), 0, 0, 0, uintptr(weight), 0, 0, 0, 1, 0, 0, 4, 0, uintptr(unsafe.Pointer(name)))
	runtime.KeepAlive(name)
	return font
}

func (resources paperFontResources) close() {
	for _, handle := range resources.memory {
		removePaperFontMemory.Call(handle)
	}
	for _, file := range resources.files {
		name, _ := syscall.UTF16PtrFromString(file)
		removePaperFontFile.Call(uintptr(unsafe.Pointer(name)), 0x10, 0)
		runtime.KeepAlive(name)
	}
}
