package main

import "unsafe"

var (
	drawingScrollInfo = user.NewProc("GetScrollBarInfo")
	drawingWholeDC    = user.NewProc("GetWindowDC")
)

type notebookScrollBar struct {
	size             uint32
	bounds           [4]int32
	arrow, near, far int32
	reserved         int32
	state            [6]uint32
}

// Keep the platform's scrolling and dragging behavior and draw only its
// non-client pixels. WM_PRINT gives the same rendering in window snapshots.
func sketchScrollBars(hwnd, dc uintptr, scale int) {
	vertical, horizontal := notebookScrollBar{size: uint32(unsafe.Sizeof(notebookScrollBar{}))}, notebookScrollBar{size: uint32(unsafe.Sizeof(notebookScrollBar{}))}
	visible := func(info *notebookScrollBar, id int32) bool {
		ok, _, _ := drawingScrollInfo.Call(hwnd, uintptr(id), uintptr(unsafe.Pointer(info)))
		return ok != 0 && info.state[0]&0x18000 == 0 && info.bounds[2] > info.bounds[0] && info.bounds[3] > info.bounds[1]
	}
	hasV, hasH := visible(&vertical, -5), visible(&horizontal, -6)
	if !hasV && !hasH {
		return
	}
	if dc == 0 {
		dc, _, _ = drawingWholeDC.Call(hwnd)
		if dc == 0 {
			return
		}
		defer releaseControlDC.Call(hwnd, dc)
	}
	var wnd [4]int32
	drawingWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&wnd)))
	inset := int32(sketchScale(scale, 4))
	normalize := func(r [4]int32) [4]int32 {
		return [4]int32{r[0] - wnd[0], r[1] - wnd[1], r[2] - wnd[0], r[3] - wnd[1]}
	}
	if hasV {
		r := normalize(vertical.bounds)
		sketchPaper(dc, r, colorPaper, scale)
		middle := (r[0] + r[2]) / 2
		pencilSegment(dc, pencilPoint{middle, r[1] + inset}, pencilPoint{middle, r[3] - inset}, colorBorder, scale, 3)
		if vertical.far > vertical.near {
			thumb := [4]int32{r[0] + inset, r[1] + vertical.near, r[2] - inset, r[1] + vertical.far}
			sketchHatch(dc, thumb, colorSage, scale, 0, 83)
			sketchLoop(dc, thumb, colorMuted, scale, 0, true)
		}
	}
	if hasH {
		r := normalize(horizontal.bounds)
		sketchPaper(dc, r, colorPaper, scale)
		middle := (r[1] + r[3]) / 2
		pencilSegment(dc, pencilPoint{r[0] + inset, middle}, pencilPoint{r[2] - inset, middle}, colorBorder, scale, 2)
		if horizontal.far > horizontal.near {
			thumb := [4]int32{r[0] + horizontal.near, r[1] + inset, r[0] + horizontal.far, r[3] - inset}
			sketchHatch(dc, thumb, colorSage, scale, 0, 83)
			sketchLoop(dc, thumb, colorMuted, scale, 0, true)
		}
	}
	if hasV && hasH {
		v, h := normalize(vertical.bounds), normalize(horizontal.bounds)
		sketchPaper(dc, [4]int32{v[0], h[1], v[2], h[3]}, colorPaper, scale)
	}
}
