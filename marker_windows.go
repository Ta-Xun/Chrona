package main

import (
	"math"
	"syscall"
	"unsafe"
)

var (
	markerDLL            = syscall.NewLazyDLL("gdiplus.dll")
	markerStart          = markerDLL.NewProc("GdiplusStartup")
	markerStop           = markerDLL.NewProc("GdiplusShutdown")
	markerGraphics       = markerDLL.NewProc("GdipCreateFromHDC")
	markerDeleteGraphics = markerDLL.NewProc("GdipDeleteGraphics")
	markerSmooth         = markerDLL.NewProc("GdipSetSmoothingMode")
	markerOffset         = markerDLL.NewProc("GdipSetPixelOffsetMode")
	markerNewPath        = markerDLL.NewProc("GdipCreatePath")
	markerArc            = markerDLL.NewProc("GdipAddPathArc")
	markerRect           = markerDLL.NewProc("GdipAddPathRectangle")
	markerClose          = markerDLL.NewProc("GdipClosePathFigure")
	markerDeletePath     = markerDLL.NewProc("GdipDeletePath")
	markerBrush          = markerDLL.NewProc("GdipCreateSolidFill")
	markerDeleteBrush    = markerDLL.NewProc("GdipDeleteBrush")
	markerFill           = markerDLL.NewProc("GdipFillPath")
	markerPen            = markerDLL.NewProc("GdipCreatePen1")
	markerDrawLines      = markerDLL.NewProc("GdipDrawLines")
	markerDeletePen      = markerDLL.NewProc("GdipDeletePen")
	markerBitmap         = markerDLL.NewProc("GdipCreateBitmapFromScan0")
	markerPixel          = markerDLL.NewProc("GdipBitmapSetPixel")
	markerTexture        = markerDLL.NewProc("GdipCreateTexture")
	markerDeleteImage    = markerDLL.NewProc("GdipDisposeImage")
	markerToken          uintptr
	markerBrushes        = make(map[[2]uintptr]uintptr)
)

func startMarker() {
	args := struct {
		version            uint32
		hook               uintptr
		noThread, noCodecs uint32
	}{version: 1}
	markerStart.Call(uintptr(unsafe.Pointer(&markerToken)), uintptr(unsafe.Pointer(&args)), 0)
}

func stopMarker() {
	for _, brush := range markerBrushes {
		markerDeleteBrush.Call(brush)
	}
	clear(markerBrushes)
	if markerToken != 0 {
		markerStop.Call(markerToken)
		markerToken = 0
	}
}

func markerFloat(f float32) uintptr { return uintptr(math.Float32bits(f)) }

func markerARGB(color uintptr, opacity uint8) uintptr {
	return uintptr(opacity)<<24 | (color&255)<<16 | color&0xff00 | color>>16&255
}

func markerShape(r [4]int32, radius float32) uintptr {
	var path uintptr
	markerNewPath.Call(0, uintptr(unsafe.Pointer(&path)))
	x, y, w, h := float32(r[0]), float32(r[1]), float32(r[2]-r[0]), float32(r[3]-r[1])
	radius = max(0, min(radius, min(w, h)/2))
	if radius < 1 {
		markerRect.Call(path, markerFloat(x), markerFloat(y), markerFloat(w), markerFloat(h))
		return path
	}
	d := radius * 2
	arc := func(x, y, a float32) {
		markerArc.Call(path, markerFloat(x), markerFloat(y), markerFloat(d), markerFloat(d), markerFloat(a), markerFloat(90))
	}
	arc(x, y, 180)
	arc(x+w-d, y, 270)
	arc(x+w-d, y+h-d, 0)
	arc(x, y+h-d, 90)
	markerClose.Call(path)
	return path
}

func markerSolid(g, path, color uintptr, opacity uint8) {
	var brush uintptr
	markerBrush.Call(markerARGB(color, opacity), uintptr(unsafe.Pointer(&brush)))
	markerFill.Call(g, brush, path)
	markerDeleteBrush.Call(brush)
}

func textureFor(scale int, pigment uintptr) uintptr {
	key := [2]uintptr{uintptr(scale), pigment}
	if cached := markerBrushes[key]; cached != 0 {
		return cached
	}
	side := sketchScale(scale, 12)
	var image, brush uintptr
	markerBitmap.Call(uintptr(side), uintptr(side), 0, 0x26200a, 0, uintptr(unsafe.Pointer(&image))) // 32-bit ARGB
	if image == 0 {
		return 0
	}
	frequency := float64(side) / 3
	for y := range side {
		for x := range side {
			phase := 2 * math.Pi * float64(x) / float64(side)
			grain := math.Sin(phase*2)*.45 + math.Sin(phase*3)*.35
			d := math.Mod(float64(x+y)+grain+frequency, frequency)
			d = min(d, frequency-d)
			crossPeriod := float64(side) / 2
			cross := math.Mod(float64(x-y+side*2), crossPeriod)
			cross = min(cross, crossPeriod-cross)
			pressure := .67 + .17*math.Sin(phase+float64(y)*2*math.Pi/float64(side))
			alpha := max(0.0, 1-d/(float64(scale)/105)) * pressure
			if pigment != colorInk {
				alpha = max(alpha, max(0.0, 1-cross/(float64(scale)/145))*.44)
			}
			markerPixel.Call(image, uintptr(x), uintptr(y), markerARGB(pigment, uint8(255*alpha)))
		}
	}
	markerTexture.Call(image, 0, uintptr(unsafe.Pointer(&brush)))
	markerDeleteImage.Call(image)
	if brush != 0 {
		markerBrushes[key] = brush
	}
	return brush
}

func markerSurface(dc uintptr, r [4]int32, scale, round, depth int, tone, pigment uintptr, edge float32, keycap bool, frames ...int) {
	if dc == 0 || r[2] <= r[0] || r[3] <= r[1] {
		return
	}
	var graphics uintptr
	if markerToken != 0 {
		markerGraphics.Call(dc, uintptr(unsafe.Pointer(&graphics)))
	}
	if graphics == 0 {
		fillWorkspace(dc, r, tone)
		return
	}
	defer markerDeleteGraphics.Call(graphics)
	markerSmooth.Call(graphics, 4)
	markerOffset.Call(graphics, 4)
	radius := float32(round) * float32(scale) / 96
	path := markerShape(r, radius)
	defer markerDeletePath.Call(path)
	if depth > 0 {
		d := int32(sketchScale(scale, depth))
		offset := [4]int32{r[0] + d/2, r[1] + d, r[2] + d/2, r[3] + d}
		if keycap {
			offset[0], offset[2] = r[0], r[2]
		}
		shadow := markerShape(offset, radius)
		if keycap {
			markerSolid(graphics, shadow, colorInk, 255)
		} else {
			if depth >= 7 {
				ambient := markerShape([4]int32{offset[0] - 2, offset[1] - 2, offset[2] + 2, offset[3] + 3}, radius+3)
				markerSolid(graphics, ambient, colorInk, 20)
				markerDeletePath.Call(ambient)
			}
			markerSolid(graphics, shadow, colorInk, 43)
			if brush := textureFor(scale, colorInk); brush != 0 {
				markerFill.Call(graphics, brush, shadow)
			}
		}
		markerDeletePath.Call(shadow)
	}
	markerSolid(graphics, path, tone, 255)
	if pigment != 0 {
		if brush := textureFor(scale, pigment); brush != 0 {
			markerFill.Call(graphics, brush, path)
		}
	}
	if edge > 0 {
		frame := 0
		if len(frames) != 0 {
			frame = frames[0]
		}
		markerTrace(graphics, r, float32(scale)/96, radius, edge, frame)
	}
}

type markerPoint struct{ x, y float32 }

func markerTrace(graphics uintptr, r [4]int32, dpi, radius, width float32, frame int) {
	x, y := float32(r[0]), float32(r[1])
	w, h := float32(r[2]-r[0]), float32(r[3]-r[1])
	if min(w, h) < 4*dpi {
		return
	}
	// Lay construction marks, a heavier stroke, and dry graphite accents
	// separately so a corner can overrun or end short.
	amplitude := min(3.7*dpi, min(w, h)*.16)
	passes := 2
	if min(w, h) > 31*dpi {
		amplitude += .9 * dpi
		passes = 3
	}
	corners := [4]markerPoint{{x, y}, {x + w, y}, {x + w, y + h}, {x, y + h}}
	for pass := range passes {
		var pen uintptr
		opacity := [...]uint8{88, 191, 89}[pass]
		if width < 1 {
			opacity = uint8(int(opacity) * 4 / 5)
		}
		thickness := dpi * (width*[...]float32{.69, 1.04, .54}[pass] + .17)
		markerPen.Call(markerARGB(colorInk, opacity), markerFloat(thickness), 2, uintptr(unsafe.Pointer(&pen)))
		if radius >= min(w, h)*.43 {
			var points [33]markerPoint
			rx, ry := w/2, h/2
			for i := range points {
				angle := 2 * math.Pi * float64(i%32) / 32
				cos, sin := float32(math.Cos(angle)), float32(math.Sin(angle))
				noise := amplitude * (.37*float32(math.Sin(angle*7+float64(pass))) + .16*float32(math.Sin(angle*9+float64(frame))))
				inset := float32(pass) * .5 * dpi
				cx, cy := x+rx, y+ry
				r := min(rx, ry) + noise - inset
				if rx > ry {
					cx += float32(math.Copysign(float64(rx-ry), float64(cos)))
				}
				if ry > rx {
					cy += float32(math.Copysign(float64(ry-rx), float64(sin)))
				}
				points[i] = markerPoint{cx + cos*r, cy + sin*r}
			}
			markerDrawLines.Call(graphics, pen, uintptr(unsafe.Pointer(&points[0])), uintptr(len(points)))
			markerDeletePen.Call(pen)
			continue
		}
		for side, a := range corners {
			b := corners[(side+1)%4]
			length := absMarker(b.x-a.x) + absMarker(b.y-a.y)
			dx, dy := (b.x-a.x)/length, (b.y-a.y)/length
			tail := min(float32(4+((side+pass*2)%4))*dpi, length*.105)
			inside := min(radius*.42, min(w, h)*.15) - float32(pass)*1.08*dpi
			fibres := max(4, min(26, int(length/(10*dpi))))
			var points [27]markerPoint
			for i := 0; i <= fibres; i++ {
				fraction := float32(i) / float32(fibres)
				along := -tail + (length+2*tail)*fraction
				hash := uint32(i+side*37+pass*113+5) * 2654435761
				hash ^= hash >> 14
				grain := float32(int(hash%31)-15) / 15
				bend := float32(math.Sin(float64(fraction)*12.7+float64(side*2+pass))) * .48
				boil := float32(math.Sin(float64(i+side*7+frame*2))) * .13 * float32(frame)
				jitter := inside + (bend+grain*.66+boil)*amplitude
				points[i] = markerPoint{a.x + dx*along - dy*jitter, a.y + dy*along + dx*jitter}
			}
			if pass == 2 {
				// Broken fibres and corner marks remain visible alongside the
				// main contour, with a gap left through the centre.
				fragment := max(2, fibres/4)
				markerDrawLines.Call(graphics, pen, uintptr(unsafe.Pointer(&points[0])), uintptr(fragment))
				start := fibres - fragment + 1
				markerDrawLines.Call(graphics, pen, uintptr(unsafe.Pointer(&points[start])), uintptr(fragment))
			} else {
				markerDrawLines.Call(graphics, pen, uintptr(unsafe.Pointer(&points[0])), uintptr(fibres+1))
			}
		}
		markerDeletePen.Call(pen)
	}
}

func absMarker(n float32) float32 {
	if n < 0 {
		return -n
	}
	return n
}

func markerRecess(dc uintptr, r [4]int32, scale int) {
	markerSurface(dc, r, scale, 5, 0, colorPlot, 0, .65, false)
	thickness := sketchScale(scale, 4)
	for i := range thickness {
		offset := int32(i + 1)
		tone := pencilMix(colorPlot, colorMuted, 21-i*20/thickness)
		fillWorkspace(dc, [4]int32{r[0] + offset, r[1] + offset, r[2] - offset, r[1] + offset + 1}, tone)
		fillWorkspace(dc, [4]int32{r[0] + offset, r[1] + offset, r[0] + offset + 1, r[3] - offset}, tone)
	}
}
