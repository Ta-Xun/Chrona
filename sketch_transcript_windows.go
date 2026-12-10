package main

import (
	"syscall"
	"unsafe"
)

type transcriptNote struct {
	first, last int
	right       bool
}

type notebookTranscript struct {
	chat  *chatPane
	scale int
}

var (
	notebookTranscripts = make(map[uintptr]notebookTranscript)
	notebookCallback    = syscall.NewCallback(notebookTranscriptProc)
)

func setTranscriptFace(hwnd uintptr) {
	format := struct {
		size, mask, effects uint32
		height, offset      int32
		color               uint32
		charset, pitch      byte
		face                [32]uint16
	}{mask: 0x20000000 | 0x08000000, charset: 134}
	format.size = uint32(unsafe.Sizeof(format))
	face, _ := syscall.UTF16FromString(paperFaces.body)
	copy(format.face[:], face)
	sendMessage.Call(hwnd, 0x0444, 4, uintptr(unsafe.Pointer(&format))) // EM_SETCHARFORMAT, SCF_ALL
}

func styleNotebookTranscript(hwnd uintptr, chat *chatPane, scale int) {
	notebookTranscripts[hwnd] = notebookTranscript{chat, scale}
	setWindowSubclass.Call(hwnd, notebookCallback, 1, 0)
}

func notebookTranscriptProc(hwnd, message, wParam, lParam, id, data uintptr) uintptr {
	notebook := notebookTranscripts[hwnd]
	if message == 0x0014 { // The composed transcript paints its own background.
		return 1
	}
	if message == 0x000f && notebook.chat != nil {
		var paint materialPaint
		dc, _, _ := beginPaint.Call(hwnd, uintptr(unsafe.Pointer(&paint)))
		w, h := clientSize(hwnd)
		paper := &notebook.chat.transcriptPaper
		if paper.size(dc, w, h) {
			fillWorkspace(paper.dc, materialRect(0, 0, w, h), colorPaper)
			defSubclassProc.Call(hwnd, 0x0318, paper.dc, 0x000c) // PRINTCLIENT
			notebook.paintNotes(hwnd, paper.dc)
			drawingBitBlt.Call(dc, 0, 0, uintptr(w), uintptr(h), paper.dc, 0, 0, 0xcc0020)
		} else {
			defSubclassProc.Call(hwnd, 0x0318, dc, 0x000c)
		}
		endPaint.Call(hwnd, uintptr(unsafe.Pointer(&paint)))
		sketchScrollBars(hwnd, 0, notebook.scale)
		return 0
	}
	result, _, _ := defSubclassProc.Call(hwnd, message, wParam, lParam)
	switch message {
	case 0x0318: // WM_PRINTCLIENT
		notebook.paintNotes(hwnd, wParam)
	case 0x0115, 0x020a: // Scroll messages can move previously drawn pixels.
		invalidateRect.Call(hwnd, 0, 0)
		sketchScrollBars(hwnd, 0, notebook.scale)
	case 0x0085, 0x00a0:
		sketchScrollBars(hwnd, 0, notebook.scale)
	case 0x0317:
		if lParam&2 != 0 {
			sketchScrollBars(hwnd, wParam, notebook.scale)
		}
	case 0x0082:
		delete(notebookTranscripts, hwnd)
	}
	return result
}

func (notebook notebookTranscript) paintNotes(hwnd, dc uintptr) {
	if dc == 0 || notebook.chat == nil {
		return
	}
	width, height := clientSize(hwnd)
	px := func(n int) int { return sketchScale(notebook.scale, n) }
	type visibleNote struct {
		box     [4]int32
		pigment uintptr
	}
	var visible []visibleNote
	for i, note := range notebook.chat.notes {
		var start, end pencilPoint
		sendMessage.Call(hwnd, 0x00d6, uintptr(unsafe.Pointer(&start)), uintptr(note.first))
		sendMessage.Call(hwnd, 0x00d6, uintptr(unsafe.Pointer(&end)), uintptr(note.last))
		top, bottom := int(start.y)+px(9), int(end.y)+px(30)
		if i == 0 {
			top = max(px(3), top)
		}
		if bottom < 0 || top >= height || bottom <= top {
			continue
		}
		left, right := px(10), width-px(61)
		pigment := uintptr(colorSage)
		if note.right {
			left, right = px(60), width-px(9)
			pigment = colorClay
		}
		visible = append(visible, visibleNote{materialRect(left, top, right-left, bottom-top), pigment})
	}
	saved, _, _ := saveSketchDC.Call(dc)
	if saved != 0 {
		for _, note := range visible {
			r := note.box
			sketchExclude.Call(dc, uintptr(r[0]), uintptr(r[1]), uintptr(r[2]), uintptr(r[3]))
		}
		sketchControlPaper(dc, hwnd, materialRect(0, 0, width, height), colorCanvas, notebook.scale)
		restoreSketchDC.Call(dc, saved)
	}
	for i, note := range visible {
		sketchBox(dc, note.box, colorMuted, notebook.scale, 0, 4)
		tape := materialRect(int(note.box[0])+px(7), int(note.box[1])-px(3), px(19), px(6))
		sketchHatch(dc, tape, note.pigment, notebook.scale, i%3, 70)
	}
}
