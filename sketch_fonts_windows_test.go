package main

import (
	"os"
	"runtime"
	"testing"
)

func TestNotebookUsesBundledFonts(t *testing.T) {
	if os.Getenv("APPCLOCK_GUI_TEST") != "1" {
		t.Skip("requires a Windows desktop")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	fonts := registerPaperFonts(0, 96)
	defer fonts.close()
	loaded := len(fonts.memory) + len(fonts.files)
	if loaded < 4 || paperFaces.title != "ZCOOL KuaiLe" || (paperFaces.body != "LXGW Marker Gothic" && paperFaces.body != "霞鹜漫黑") || paperFaces.number != "Shantell Sans" || paperFaces.latin != "Shantell Sans SemiBold" {
		t.Fatalf("loaded %d fonts; title=%q body=%q numbers=%q latin=%q", loaded, paperFaces.title, paperFaces.body, paperFaces.number, paperFaces.latin)
	}
}
