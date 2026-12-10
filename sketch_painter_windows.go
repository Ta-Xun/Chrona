package main

import (
	"math"
	"runtime"
	"syscall"
	"unsafe"
)

const (
	colorCanvas  = 0xc5d9e4 // #E4D9C5
	colorRail    = 0xcee1eb // #EBE1CE
	colorPaper   = 0xf7fdff // #FFFDF7
	colorLedger  = 0xecf6fa // #FAF6EC
	colorPlot    = 0xd8e7ef // #EFE7D8
	colorBacking = 0xd5e6ef // #EFE6D5
	colorInk     = 0x15181d // #1D1815
	colorMuted   = 0x3b434b // #4B433B
	colorClay    = 0x526ec6 // #C66E52
	colorSage    = 0x81937e // #7E9381
	colorPencil  = 0x7e8994
	colorBorder  = 0xc9d1dc
	colorField   = 0xdef0f7
	colorTint    = 0xd7e8f4
)

var (
	saveSketchDC          = gdi.NewProc("SaveDC")
	restoreSketchDC       = gdi.NewProc("RestoreDC")
	sketchViewport        = gdi.NewProc("SetViewportOrgEx")
	paperGlaze            = syscall.NewLazyDLL("msimg32.dll").NewProc("AlphaBlend")
	sketchMultiLine       = gdi.NewProc("PolyPolyline")
	sketchMemoryDC        = gdi.NewProc("CreateCompatibleDC")
	sketchDeleteDC        = gdi.NewProc("DeleteDC")
	sketchBitmap          = gdi.NewProc("CreateCompatibleBitmap")
	sketchPattern         = gdi.NewProc("CreatePatternBrush")
	sketchBrushOrigin     = gdi.NewProc("SetBrushOrgEx")
	sketchTextExtent      = gdi.NewProc("GetTextExtentPoint32W")
	sketchParent          = user.NewProc("GetParent")
	sketchExclude         = gdi.NewProc("ExcludeClipRect")
	sketchOffset          = gdi.NewProc("OffsetViewportOrgEx")
	drawingBitBlt         = gdi.NewProc("BitBlt")
	drawingGraphicsMode   = gdi.NewProc("SetGraphicsMode")
	drawingWorldTransform = gdi.NewProc("SetWorldTransform")
)

type pencilPoint struct{ x, y int32 }

type pencilPath struct {
	points  []pencilPoint
	lengths []uint32
}

type pencilPathKey struct{ width, height, scale, variant, shape int }

var pencilPaths = make(map[pencilPathKey][3][3]pencilPath)
var pencilPens = make(map[[2]uintptr]uintptr)

func bakedPencil(key pencilPathKey, frame int, bake func(int) [3]pencilPath) [3]pencilPath {
	frames, ok := pencilPaths[key]
	if !ok {
		if len(pencilPaths) >= 440 {
			clear(pencilPaths)
		}
		for f := range 3 {
			frames[f] = bake(f)
		}
		pencilPaths[key] = frames
	}
	return frames[frame%3]
}

func sketchScale(scale, n int) int { return max(1, (scale*n+48)/96) }

func pencilNoise(seed int) int {
	n := uint32(seed) + 0x74a53c19
	n ^= n >> 16
	n *= 0x7feb352d
	n ^= n >> 15
	n *= 0x846ca68b
	return int((n ^ (n >> 16)) & 0x7fffffff)
}

func pencilMix(a, b uintptr, amount int) uintptr {
	var mixed uintptr
	for shift := 0; shift < 24; shift += 8 {
		left, right := int((a>>shift)&255), int((b>>shift)&255)
		mixed |= uintptr((left*(100-amount)+right*amount)/100) << shift
	}
	return mixed
}

func pencilLines(dc uintptr, points []pencilPoint, lengths []uint32, color uintptr, width int) {
	if len(points) < 2 || len(lengths) == 0 {
		return
	}
	key := [2]uintptr{color, uintptr(width)}
	pen := pencilPens[key]
	if pen == 0 {
		pen, _, _ = createPen.Call(0, uintptr(width), color)
		if len(pencilPens) < 160 {
			pencilPens[key] = pen
		} else {
			defer deleteGDI.Call(pen)
		}
	}
	old, _, _ := selectGDI.Call(dc, pen)
	sketchMultiLine.Call(dc, uintptr(unsafe.Pointer(&points[0])), uintptr(unsafe.Pointer(&lengths[0])), uintptr(len(lengths)))
	selectGDI.Call(dc, old)
}

func pencilSegment(dc uintptr, from, to pencilPoint, ink uintptr, scale, seed int) {
	jitter := sketchScale(scale, 1)
	points := []pencilPoint{from, {
		(from.x+to.x)/2 + int32(pencilNoise(seed)%3-1)*int32(jitter),
		(from.y+to.y)/2 + int32(pencilNoise(seed+9)%3-1)*int32(jitter),
	}, to}
	pencilLines(dc, points, []uint32{3}, ink, 1)
}

func sketchPaper(dc uintptr, r [4]int32, tone uintptr, scale int) {
	if dc == 0 || r[2] <= r[0] || r[3] <= r[1] {
		return
	}
	if tone == colorCanvas || tone == colorRail {
		sketchCachedPaper(dc, r, tone, scale)
		return
	}
	fillWorkspace(dc, r, tone)
}

func paintPaperTile(dc uintptr, size int32, tone uintptr, scale int) {
	fillWorkspace(dc, [4]int32{0, 0, size, size}, tone)
	step := int32(sketchScale(scale, 22))
	var points []pencilPoint
	var lengths []uint32
	for x := int32(0); tone == colorCanvas && x < size; x += step {
		points = append(points, pencilPoint{x, 0}, pencilPoint{x, size})
		lengths = append(lengths, 2)
	}
	for y := int32(0); tone == colorCanvas && y < size; y += step {
		points = append(points, pencilPoint{0, y}, pencilPoint{size, y})
		lengths = append(lengths, 2)
	}
	pencilLines(dc, points, lengths, pencilMix(tone, colorMuted, 11), 1)
	points, lengths = points[:0], lengths[:0]
	for i := range int(size / 2) {
		x, y := int32(pencilNoise(i*119)%int(size)), int32(pencilNoise(i*157+9)%int(size))
		points = append(points, pencilPoint{x, y}, pencilPoint{x + int32(i%3+1), y + int32(i%2)})
		lengths = append(lengths, 2)
	}
	pencilLines(dc, points, lengths, pencilMix(tone, colorMuted, 6), 1)
}

// Each pass samples long edges at irregular intervals. The marks stay fixed
// until an interactive component selects one of the three pencil frames.
func sketchBox(dc uintptr, r [4]int32, ink uintptr, scale, frame, overhang int) {
	w, h := int(r[2]-r[0]), int(r[3]-r[1])
	if w < 3 || h < 3 {
		return
	}
	key := pencilPathKey{w, h, scale, overhang, 0}
	path := bakedPencil(key, frame, func(frame int) [3]pencilPath {
		return bakeBox(w, h, scale, frame, overhang)
	})
	major := 1
	if overhang >= 3 {
		major = sketchScale(scale, 2)
	}
	sketchOffset.Call(dc, uintptr(r[0]), uintptr(r[1]), 0)
	for pass, stroke := range path {
		strength := [...]int{39, 88, 53}[pass]
		width := 1
		if pass == 1 {
			width = major
		}
		pencilLines(dc, stroke.points, stroke.lengths, pencilMix(colorPaper, ink, strength), width)
	}
	sketchOffset.Call(dc, uintptr(-r[0]), uintptr(-r[1]), 0)
}

func bakeBox(w, h, scale, frame, overhang int) (path [3]pencilPath) {
	seed := w*97 + h*37 + frame*313
	reach := overhang * scale / 96
	jitter := sketchScale(scale, 1)
	if overhang >= 4 {
		jitter = sketchScale(scale, 2)
	}
	edges := [][4]int{
		{0, 0, w, 0}, {w, 0, 0, h}, {w, h, -w, 0}, {0, h, 0, -h},
	}
	for pass := range 3 {
		var points []pencilPoint
		var lengths []uint32
		for i, e := range edges {
			count := max(3, min(22, max(absInt(e[2]), absInt(e[3]))/sketchScale(scale, 32)))
			drift := (pass - 1) * jitter
			for k := 0; k <= count; k++ {
				n := pencilNoise(seed + pass*131 + i*41 + k*17)
				x, y := e[0]+e[2]*k/count, e[1]+e[3]*k/count
				bump := (n%5-2)*jitter/2 + drift
				extension := 0
				if k == 0 {
					extension = -reach * (2 + n%4) / 5
				} else if k == count {
					extension = reach * (3 + n%3) / 5
				}
				if e[2] != 0 {
					x += extension * e[2] / w
					y += bump
				} else {
					y += extension * e[3] / h
					x += bump
				}
				points = append(points, pencilPoint{int32(x), int32(y)})
			}
			lengths = append(lengths, uint32(count+1))
		}
		path[pass] = pencilPath{points, lengths}
	}
	return
}

func sketchLoop(dc uintptr, r [4]int32, ink uintptr, scale, frame int, capsule bool) {
	w, h := float64(r[2]-r[0]), float64(r[3]-r[1])
	if w <= 2 || h <= 2 {
		return
	}
	shape := 1
	if capsule {
		shape = 2
	}
	paths := bakedPencil(pencilPathKey{int(w), int(h), scale, 0, shape}, frame, func(frame int) (result [3]pencilPath) {
		for pass := range 2 {
			points := make([]pencilPoint, 25)
			for i := range 24 {
				angle := float64(i) * 2 * math.Pi / 24
				sn, cs := math.Sincos(angle)
				x := cs * w / 2
				if capsule && w > h {
					x = cs*h/2 + math.Copysign((w-h)/2, cs)
				}
				noise := float64(pencilNoise(i*27+pass*109+frame*71)%5-2) / 5
				jitter := (noise + .48*math.Sin(angle*3+float64(pass+frame))) * float64(scale) / 96
				points[i] = pencilPoint{int32(w/2 + x + jitter), int32(h/2 + sn*h/2 - jitter)}
			}
			points[24] = points[0]
			result[pass] = pencilPath{points, []uint32{25}}
		}
		return
	})
	sketchOffset.Call(dc, uintptr(r[0]), uintptr(r[1]), 0)
	for pass, stroke := range paths[:2] {
		width := 1
		if pass == 1 {
			width = sketchScale(scale, 2)
		}
		pencilLines(dc, stroke.points, stroke.lengths, pencilMix(colorPaper, ink, 47+pass*37), width)
	}
	sketchOffset.Call(dc, uintptr(-r[0]), uintptr(-r[1]), 0)
}

func sketchHatch(dc uintptr, r [4]int32, color uintptr, scale, frame, strength int) {
	drawHatch(dc, r, color, scale, frame, strength, false)
}

func sketchCross(dc uintptr, r [4]int32, color uintptr, scale, frame, strength int) {
	drawHatch(dc, r, color, scale, frame, strength, false)
	tone := color
	if strength > 75 {
		tone = pencilMix(color, colorInk, 30)
	}
	secondary := r
	secondary[1] = r[1] + (r[3]-r[1])/2
	drawHatch(dc, secondary, tone, scale, frame, strength*2/3, true)
}

func drawHatch(dc uintptr, r [4]int32, color uintptr, scale, frame, strength int, reverse bool) {
	w, h := int(r[2]-r[0]), int(r[3]-r[1])
	if w < 1 || h < 1 || strength <= 0 {
		return
	}
	shape := 3
	if reverse {
		shape = 4
	}
	paths := bakedPencil(pencilPathKey{w, h, scale, 0, shape}, frame, func(frame int) [3]pencilPath {
		step, spread := sketchScale(scale, 3), sketchScale(scale, 2)
		if reverse {
			step += sketchScale(scale, 2)
		}
		var strong, light []pencilPoint
		var strongCounts, lightCounts []uint32
		// Clip the long diagonal strokes mathematically so strokes on hundreds of
		// table rows do not require repeatedly changing the GDI clip region.
		for start := -h; start < w; start += step {
			noise := pencilNoise(start + frame*83 + w*17 + h*31)
			x := start + noise%3 - 1
			top := max(0, -x)
			bottom := min(h, w-x)
			if bottom-top < max(2, spread) {
				continue
			}
			top += noise % spread
			bottom -= (noise / 7) % spread
			a := pencilPoint{int32(x + top), int32(h - top)}
			b := pencilPoint{int32(x + bottom), int32(h - bottom)}
			if reverse {
				a.x, b.x = int32(w)-a.x, int32(w)-b.x
			}
			m := pencilPoint{(a.x+b.x)/2 + int32(noise%3-1), (a.y + b.y) / 2}
			if noise%4 == 0 {
				light, lightCounts = append(light, a, m, b), append(lightCounts, 3)
			} else {
				strong, strongCounts = append(strong, a, m, b), append(strongCounts, 3)
			}
		}
		return [3]pencilPath{{light, lightCounts}, {strong, strongCounts}}
	})
	sketchOffset.Call(dc, uintptr(r[0]), uintptr(r[1]), 0)
	pencilLines(dc, paths[0].points, paths[0].lengths, pencilMix(colorPaper, color, strength/2), 1)
	pencilLines(dc, paths[1].points, paths[1].lengths, pencilMix(colorPaper, color, strength), sketchScale(scale, 1))
	sketchOffset.Call(dc, uintptr(-r[0]), uintptr(-r[1]), 0)
}

func sketchPanel(dc uintptr, r [4]int32, scale int) {
	markerSurface(dc, r, scale, 5, 4, colorPaper, 0, .8, false)
}

func sketchTape(dc uintptr, x, y, width, height, scale int) {
	r := materialRect(x, y, width, height)
	sketchPaper(dc, r, pencilMix(colorPaper, colorSage, 18), scale)
	sketchCross(dc, r, colorSage, scale, 1, 60)
	sketchBox(dc, r, colorPencil, scale, 1, 2)
}

func sketchTilt(dc uintptr, bounds [4]int32, degrees float64, paint func()) {
	saved, _, _ := saveSketchDC.Call(dc)
	if saved == 0 {
		paint()
		return
	}
	defer restoreSketchDC.Call(dc, saved)
	s, c := math.Sincos(degrees * math.Pi / 180)
	x, y := float64(bounds[0]+bounds[2])/2, float64(bounds[1]+bounds[3])/2
	matrix := [6]float32{float32(c), float32(s), float32(-s), float32(c), float32(x - c*x + s*y), float32(y - s*x - c*y)}
	drawingGraphicsMode.Call(dc, 2) // GM_ADVANCED
	drawingWorldTransform.Call(dc, uintptr(unsafe.Pointer(&matrix[0])))
	paint()
}

func paperBrush(hwnd uintptr, scale int, tone uintptr) uintptr {
	if tone != colorCanvas && tone != colorRail {
		brush, _, _ := createBrush.Call(tone)
		return brush
	}
	screen, _, _ := getControlDC.Call(hwnd)
	defer releaseControlDC.Call(hwnd, screen)
	if brush := newPaperPattern(screen, scale, tone); brush != 0 {
		return brush
	}
	brush, _, _ := createBrush.Call(tone)
	return brush
}

func newPaperPattern(screen uintptr, scale int, tone uintptr) uintptr {
	offscreen, _, _ := sketchMemoryDC.Call(screen)
	step := uintptr(sketchScale(scale, 22) * 4)
	bitmap, _, _ := sketchBitmap.Call(screen, step, step)
	if offscreen == 0 || bitmap == 0 {
		if bitmap != 0 {
			deleteGDI.Call(bitmap)
		}
		if offscreen != 0 {
			sketchDeleteDC.Call(offscreen)
		}
		return 0
	}
	previous, _, _ := selectGDI.Call(offscreen, bitmap)
	paintPaperTile(offscreen, int32(step), tone, scale)
	selectGDI.Call(offscreen, previous)
	brush, _, _ := sketchPattern.Call(bitmap)
	deleteGDI.Call(bitmap)
	sketchDeleteDC.Call(offscreen)
	return brush
}

func alignPaperBrush(dc, child, paper uintptr, yOffset int) {
	var origin pencilPoint
	drawingMapPoints.Call(child, paper, uintptr(unsafe.Pointer(&origin)), 1)
	sketchBrushOrigin.Call(dc, uintptr(-origin.x), uintptr(int32(yOffset)-origin.y), 0)
	setBkMode.Call(dc, 1)
}

func sketchControlPaper(dc, hwnd uintptr, r [4]int32, tone uintptr, scale int) {
	if tone != colorCanvas && tone != colorRail {
		fillWorkspace(dc, r, tone)
		return
	}
	parent, _, _ := sketchParent.Call(hwnd)
	var origin pencilPoint
	drawingMapPoints.Call(hwnd, parent, uintptr(unsafe.Pointer(&origin)), 1)
	if outer, _, _ := sketchParent.Call(parent); outer == 0 && origin.y >= int32(sketchScale(scale, sketchCaptionHeight)) && tone != colorCanvas {
		origin.y -= int32(sketchScale(scale, sketchCaptionHeight))
	}
	saved, _, _ := saveSketchDC.Call(dc)
	if saved == 0 {
		sketchPaper(dc, r, tone, scale)
		return
	}
	sketchBrushOrigin.Call(dc, uintptr(-origin.x), uintptr(-origin.y), 0)
	sketchPaper(dc, r, tone, scale)
	restoreSketchDC.Call(dc, saved)
}

func pencilTextWidth(dc, font uintptr, caption string) int {
	text, err := syscall.UTF16FromString(caption)
	if err != nil {
		return 0
	}
	var size [2]int32
	old, _, _ := selectGDI.Call(dc, font)
	sketchTextExtent.Call(dc, uintptr(unsafe.Pointer(&text[0])), uintptr(len(text)-1), uintptr(unsafe.Pointer(&size[0])))
	selectGDI.Call(dc, old)
	runtime.KeepAlive(text)
	return int(size[0])
}

func absInt(n int) int {
	if n < 0 {
		return -n
	}
	return n
}
