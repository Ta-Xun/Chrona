package main

import (
	"fmt"
	"runtime"
	"syscall"
	"time"
	"unsafe"
)

var (
	beginPaint       = user.NewProc("BeginPaint")
	endPaint         = user.NewProc("EndPaint")
	invalidateRect   = user.NewProc("InvalidateRect")
	fillRect         = user.NewProc("FillRect")
	drawText         = user.NewProc("DrawTextW")
	setKeyboardFocus = user.NewProc("SetFocus")
	createBrush      = gdi.NewProc("CreateSolidBrush")
	selectGDI        = gdi.NewProc("SelectObject")
	setBkMode        = gdi.NewProc("SetBkMode")
	setTextColor     = gdi.NewProc("SetTextColor")
)

type historyChart struct {
	handle, font               uintptr
	scale                      int
	bars                       []usageBucket
	perHour, hourTotals        bool
	selected, hover            int
	pick                       func(int)
	raster, previous, composed paperSheet
	signature                  uint64
	reveal                     bool
	started                    time.Time
	animation                  paperAnimation
}

func createHistoryChart(parent, instance uintptr, dashboardClass string, scale int, pick func(int)) (*historyChart, error) {
	chart := &historyChart{scale: scale, selected: -1, hover: -1, pick: pick}
	name, _ := syscall.UTF16PtrFromString(dashboardClass + "-Chart")
	cursorID := uintptr(32512)                    // IDC_ARROW
	style := uintptr(wsChildVisible | 0x04000000) // WS_CLIPSIBLINGS protects the overlay.
	if pick != nil {
		cursorID = 32649 // IDC_HAND
		style |= wsTabStop
	}
	cursor, _, _ := loadCursor.Call(0, cursorID)
	class := windowClass{instance: instance, cursor: cursor, name: uintptr(unsafe.Pointer(name))}
	class.procedure = syscall.NewCallback(func(hwnd, message, wParam, lParam uintptr) uintptr {
		switch message {
		case 0x000F: // WM_PAINT
			var paint struct {
				dc            uintptr
				erase         int32
				area          [4]int32
				restore, more int32
				reserved      [32]byte
			}
			dc, _, _ := beginPaint.Call(hwnd, uintptr(unsafe.Pointer(&paint)))
			if dc != 0 {
				chart.paint(hwnd, dc)
				endPaint.Call(hwnd, uintptr(unsafe.Pointer(&paint)))
			}
			return 0
		case 0x0318: // WM_PRINTCLIENT
			chart.paint(hwnd, wParam)
			return 0
		case 0x0014: // The chart repaints its entire background.
			return 1
		case 0x0005, 0x0007, 0x0008: // Size or keyboard focus changed.
			invalidateRect.Call(hwnd, 0, 0)
			return 0
		case 0x0200:
			index := chart.barAt(hwnd, int(int16(lParam)))
			if chart.hover != index {
				chart.updateHover(index)
				if index >= 0 {
					requestPencilLeave(hwnd)
				}
			}
			return 0
		case 0x02a3:
			chart.updateHover(-1)
			return 0
		case wmPaperFrame:
			if !chart.animation.consume(wParam) {
				return 0
			}
			if time.Since(chart.started) >= 140*time.Millisecond || pencilMotionOff {
				chart.stopReveal()
			}
			invalidateRect.Call(hwnd, 0, 0)
			return 0
		case 0x0082:
			chart.animation.end()
			chart.raster.close()
			chart.previous.close()
			chart.composed.close()
		case 0x0202: // WM_LBUTTONUP
			index := chart.barAt(hwnd, int(int16(lParam)))
			if chart.pick != nil && index >= 0 {
				setKeyboardFocus.Call(hwnd)
				chart.pick(index)
			}
			return 0
		case 0x0100: // WM_KEYDOWN
			if chart.pick != nil && len(chart.bars) != 0 && (wParam == 0x25 || wParam == 0x27) {
				step := 1
				if wParam == 0x25 {
					step = -1
				}
				chart.pick(max(0, min(chart.selected+step, len(chart.bars)-1)))
				return 0
			}
		}
		value, _, _ := defaultWindowProc.Call(hwnd, message, wParam, lParam)
		return value
	})
	atom, _, err := registerClass.Call(uintptr(unsafe.Pointer(&class)))
	runtime.KeepAlive(name)
	if atom == 0 {
		return nil, fmt.Errorf("注册用量图控件: %w", err)
	}
	hwnd, _, err := createWindow.Call(0, atom, 0, style, 0, 0, 0, 0, parent, 0, instance, 0)
	if hwnd == 0 {
		return nil, fmt.Errorf("创建用量图控件: %w", err)
	}
	chart.handle = hwnd
	return chart, nil
}

func (chart *historyChart) px(value int) int { return value * chart.scale / 96 }

func (chart *historyChart) plot(hwnd uintptr) (left, right, bottom int) {
	var rect [4]int32
	getClientRect.Call(hwnd, uintptr(unsafe.Pointer(&rect)))
	return chart.px(68), int(rect[2]) - chart.px(10), int(rect[3]) - chart.px(25)
}

func (chart *historyChart) set(bars []usageBucket, perHour bool, selected int) {
	chart.bars, chart.perHour = bars, perHour
	key, _, _ := chart.plotSignature()
	if key != chart.signature {
		invalidateRect.Call(chart.handle, 0, 0)
	} else if selected != chart.selected {
		invalidateRect.Call(chart.handle, 0, 0)
	}
	chart.selected = selected
}

func (chart *historyChart) barAt(hwnd uintptr, x int) int {
	left, right, _ := chart.plot(hwnd)
	if len(chart.bars) == 0 || right <= left || x < left || x >= right {
		return -1
	}
	return (x - left) * len(chart.bars) / (right - left)
}

func (chart *historyChart) redrawData() { chart.reveal = true; chart.updateHover(-1) }

func (chart *historyChart) stopReveal() {
	chart.animation.end()
	chart.previous.close()
	chart.started = time.Time{}
	chart.reveal = false
}

func (chart *historyChart) plotSignature() (uint64, time.Duration, int) {
	w, h := clientSize(chart.handle)
	_, _, bottom := chart.plot(chart.handle)
	top := chart.px(14)
	maximum := time.Hour
	if !chart.perHour || chart.hourTotals {
		for _, bar := range chart.bars {
			maximum = max(maximum, ((bar.foreground+time.Hour-1)/time.Hour)*time.Hour)
		}
	}
	value := uint64(14695981039346656037)
	mix := func(part uint64) { value = (value ^ part) * 1099511628211 }
	for _, part := range []uint64{uint64(w), uint64(h), uint64(chart.scale), uint64(maximum), uint64(len(chart.bars))} {
		mix(part)
	}
	if chart.perHour {
		mix(1)
	}
	if chart.hourTotals {
		mix(2)
	}
	var sum, count int64
	for _, bar := range chart.bars {
		height := chart.barHeight(bar, maximum, top, bottom)
		mix(uint64(bar.from.Unix()))
		flags := uint64(height) * 4
		if bar.elapsed > 0 {
			flags |= 1
		}
		if bar.observed > 0 {
			flags |= 2
		}
		mix(flags)
		if bar.observed > 0 {
			sum += int64(bar.foreground)
			count++
		}
	}
	average := -1
	if count > 0 && sum > 0 && bottom > top {
		average = bottom - int(int64(bottom-top)*sum/count/int64(maximum))
	}
	mix(uint64(average))
	return value, maximum, average
}

func (chart *historyChart) barHeight(bar usageBucket, maximum time.Duration, top, bottom int) int {
	if bar.foreground <= 0 || bottom <= top {
		return 0
	}
	return max(chart.px(3), int(int64(bottom-top)*int64(min(bar.foreground, maximum))/int64(maximum)))
}

func (chart *historyChart) paint(hwnd, dc uintptr) {
	if dc == 0 {
		return
	}
	w, h := clientSize(hwnd)
	key, maximum, average := chart.plotSignature()
	if key != chart.signature {
		if chart.reveal && !pencilMotionOff && chart.raster.width == w && chart.raster.height == h {
			chart.previous.close()
			chart.previous, chart.raster = chart.raster, paperSheet{}
			chart.started = time.Now()
			chart.animation.begin(hwnd)
		}
		chart.reveal = false
		if chart.raster.size(dc, w, h) {
			chart.drawPlot(chart.raster.dc, maximum, average, w, h)
			chart.signature = key
		}
	}
	if chart.raster.dc == 0 {
		return
	}
	// Draw every overlay on a complete offscreen plot. GDI+ can draw beyond
	// the invalid rectangle of a window DC, leaving fragments behind when
	// a tooltip moves. The final BitBlt obeys the window's paint clipping.
	windowDC := dc
	if !chart.composed.size(dc, w, h) {
		drawingBitBlt.Call(dc, 0, 0, uintptr(w), uintptr(h), chart.raster.dc, 0, 0, 0x00cc0020)
		return
	}
	dc = chart.composed.dc
	drawingBitBlt.Call(dc, 0, 0, uintptr(w), uintptr(h), chart.raster.dc, 0, 0, 0x00cc0020)
	if chart.previous.dc != 0 && !pencilMotionOff {
		x := int(float64(w) * easePaper(float64(time.Since(chart.started))/float64(140*time.Millisecond)))
		if x < w {
			drawingBitBlt.Call(dc, uintptr(x), 0, uintptr(w-x), uintptr(h), chart.previous.dc, uintptr(x), 0, 0x00cc0020)
		}
	}
	left, right, bottom := chart.plot(hwnd)
	for _, index := range []int{chart.selected, chart.hover} {
		if index >= 0 && index < len(chart.bars) {
			x := left + index*(right-left)/len(chart.bars)
			width := (right - left) / len(chart.bars)
			fillWorkspace(dc, materialRect(x, bottom+1, width, chart.px(2)), colorClay)
		}
	}
	note := chart.hover
	if focus, _, _ := getFocus.Call(); note < 0 && pencilKeyboard && focus == hwnd {
		note = chart.selected
	}
	if note >= 0 && note < len(chart.bars) {
		chart.paintNote(dc, maximum, note)
	}
	drawingBitBlt.Call(windowDC, 0, 0, uintptr(w), uintptr(h), dc, 0, 0, 0x00cc0020)
}

func (chart *historyChart) drawPlot(dc uintptr, maximum time.Duration, average, w, h int) {
	fillWorkspace(dc, materialRect(0, 0, w, h), colorPlot)
	left, right, bottom := chart.plot(chart.handle)
	top := chart.px(14)
	if right <= left || bottom <= top {
		return
	}
	label := func(x, y, w, h int, text string, align uintptr) {
		materialText(dc, chart.font, colorMuted, materialRect(x, y, w, h), text, align)
	}
	for _, y := range []int{top, (top + bottom) / 2, bottom} {
		for x := left; x < right; x += chart.px(10) {
			fillWorkspace(dc, materialRect(x, y, min(chart.px(5), right-x), 1), pencilMix(colorPlot, colorMuted, 23))
		}
	}
	for i, bar := range chart.bars {
		count := len(chart.bars)
		x1, x2 := left+i*(right-left)/count, left+(i+1)*(right-left)/count
		padding := max(1, (x2-x1)/7)
		center := (x1 + x2) / 2
		height := chart.barHeight(bar, maximum, top, bottom)
		if height > 0 {
			pigment := uintptr(colorClay)
			if i%2 == 1 {
				pigment = colorSage
			}
			box := materialRect(x1+padding, bottom-height, max(2, x2-x1-2*padding), height)
			markerSurface(dc, box, chart.scale, 2, 0, pencilMix(colorPaper, pigment, 24), pigment, 1.15, false)
		} else if bar.elapsed > 0 {
			color := uintptr(colorBorder)
			if bar.observed > 0 {
				color = colorSage
			}
			fillWorkspace(dc, materialRect(center-chart.px(2), bottom-chart.px(2), chart.px(4), chart.px(2)), color)
		}
		show := i%3 == 0
		if chart.perHour && right-left < chart.px(400) {
			show = i%6 == 0
		}
		if !chart.perHour {
			show = count <= 12 || i%5 == 0
		}
		if show {
			text := bar.from.Format("1/2")
			if chart.perHour {
				text = bar.from.Format("15") + " 时"
			} else if count > 12 {
				text = bar.from.Format("2 日")
			}
			label(center-chart.px(24), bottom+chart.px(3), chart.px(48), h-bottom-chart.px(3), text, 1)
		}
	}
	if average >= 0 {
		for x := left; x < right; x += chart.px(13) {
			fillWorkspace(dc, materialRect(x, average, min(chart.px(8), right-x), 1), colorMuted)
		}
		label(left+chart.px(4), average-chart.px(17), chart.px(49), chart.px(17), "均值", 0)
	}
	topLabel := fmt.Sprintf("%d 小时", maximum/time.Hour)
	if chart.perHour && !chart.hourTotals {
		topLabel = "60 分钟"
		label(0, (top+bottom)/2-chart.px(11), left-chart.px(8), chart.px(22), "30", 2)
	}
	label(0, top-chart.px(10), left-chart.px(8), chart.px(20), topLabel, 2)
	label(0, bottom-chart.px(10), left-chart.px(8), chart.px(20), "0", 2)
}

func (chart *historyChart) noteBox(dc uintptr, maximum time.Duration, index int) ([4]int32, string, string) {
	bar := chart.bars[index]
	label, value := bucketCaption(bar, chart.perHour), "未采集"
	if bar.observed > 0 {
		value = "前台 " + everydayDuration(bar.foreground)
	} else if bar.elapsed <= 0 {
		value = "尚未到该时段"
	}
	left, right, bottom := chart.plot(chart.handle)
	x := left + (2*index+1)*(right-left)/(2*len(chart.bars))
	width := min(right-chart.px(9), max(chart.px(149), max(pencilTextWidth(dc, chart.font, label), pencilTextWidth(dc, chart.font, value))+chart.px(31)))
	height := chart.px(52)
	x = max(chart.px(3), min(right-width-chart.px(5), x-width/2))
	y := max(chart.px(4), bottom-chart.barHeight(bar, maximum, chart.px(14), bottom)-height-chart.px(6))
	y = min(y, max(chart.px(4), bottom-height-chart.px(6)))
	return materialRect(x, y, width, height), label, value
}

func (chart *historyChart) updateHover(index int) {
	if index == chart.hover {
		return
	}
	chart.hover = index
	// The paper note has overshooting graphite and a displaced shadow.
	// Replace the small chart as one image, including the outgoing note's
	// fringe, instead of estimating a dirty box from the next tooltip.
	invalidateRect.Call(chart.handle, 0, 0)
}

func (chart *historyChart) paintNote(dc uintptr, maximum time.Duration, index int) {
	r, label, value := chart.noteBox(dc, maximum, index)
	markerSurface(dc, r, chart.scale, 5, 4, colorPaper, 0, 1.35, false)
	x, y, w := int(r[0])+chart.px(12), int(r[1]), int(r[2]-r[0])-chart.px(24)
	materialText(dc, chart.font, colorMuted, materialRect(x, y+chart.px(5), w, chart.px(20)), label, 0)
	materialText(dc, chart.font, colorInk, materialRect(x, y+chart.px(26), w, chart.px(20)), value, 0)
}
