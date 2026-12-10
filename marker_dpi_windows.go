package main

var (
	setNotebookDPIContext = user.NewProc("SetProcessDpiAwarenessContext")
	legacyNotebookDPI     = user.NewProc("SetProcessDPIAware")
	getNotebookDPI        = user.NewProc("GetDpiForWindow")
)

func enableNotebookDPI() {
	if setNotebookDPIContext.Find() == nil {
		if ok, _, _ := setNotebookDPIContext.Call(^uintptr(3)); ok != 0 { // PER_MONITOR_AWARE_V2
			return
		}
	}
	legacyNotebookDPI.Call()
}

func notebookDPI(hwnd uintptr, fallback int) int {
	if getNotebookDPI.Find() == nil {
		if dpi, _, _ := getNotebookDPI.Call(hwnd); dpi != 0 {
			return int(dpi)
		}
	}
	return fallback
}

func (view *dashboardWindow) changeDPI(scale int, bounds [4]int32) {
	if scale == 0 || view.scale == scale {
		return
	}
	view.scale = scale
	if view.panelReady {
		view.finishPaperTurn()
		view.ground.close()
		view.overviewPaper.close()
		ui := view.workspace
		ui.railSheet.close()
		ui.reportPaper.close()
		ui.muralPaper.close()
		ui.scale = scale
		deleteGDI.Call(ui.canvas)
		deleteGDI.Call(ui.rail)
		ui.canvas = paperBrush(view.handle, scale, colorCanvas)
		ui.rail = paperBrush(view.handle, scale, colorRail)
		replaced := make(map[uintptr]uintptr)
		rescaleFont := func(font *uintptr, face string, size, weight int) {
			if *font != 0 {
				old := *font
				*font = paperFont(face, scale, size, weight)
				replaced[old] = *font
			}
		}
		rescaleFont(&view.font, paperFaces.body, 15, 600)
		rescaleFont(&view.strong, paperFaces.title, 16, 700)
		rescaleFont(&view.titleFont, paperFaces.title, 33, 600)
		rescaleFont(&view.metricNumber, paperFaces.number, 42, 700)
		rescaleFont(&view.metricUnit, paperFaces.body, 19, 600)
		rescaleFont(&view.metricCompact, paperFaces.number, 29, 700)
		rescaleFont(&ui.report.compactValue, paperFaces.title, 21, 600)
		ui.font, ui.strong, ui.titleFont = view.font, view.strong, view.titleFont
		view.chart.updateDPI(scale, view.font)
		view.listStyle.updateDPI(scale, view.font, view.strong)
		if ui.report.chart != nil {
			ui.report.chart.updateDPI(scale, view.font)
			ui.report.listStyle.updateDPI(scale, view.font, view.strong)
		}
		if d := view.drawer; d != nil {
			p := &d.pane
			p.scale, p.font, p.strong, p.titleFont = scale, view.font, view.strong, view.titleFont
			p.metricNumber, p.metricUnit, p.metricCompact = view.metricNumber, view.metricUnit, view.metricCompact
			p.chart.updateDPI(scale, view.font)
			p.listStyle.updateDPI(scale, view.font, view.strong)
		}
		replaceControlFonts(view.handle, replaced)
		for font := range replaced {
			deleteGDI.Call(font)
		}
	}
	paperWindowPos.Call(view.handle, 0, uintptr(bounds[0]), uintptr(bounds[1]), uintptr(bounds[2]-bounds[0]), uintptr(bounds[3]-bounds[1]), 0x14)
}

func replaceControlFonts(parent uintptr, fonts map[uintptr]uintptr) {
	child, _, _ := paperChildWindow.Call(parent, 5)
	for child != 0 {
		current, _, _ := sendMessage.Call(child, 0x31, 0, 0) // WM_GETFONT
		if replacement := fonts[current]; replacement != 0 {
			sendMessage.Call(child, wmSetFont, replacement, 0)
		}
		replaceControlFonts(child, fonts)
		child, _, _ = paperChildWindow.Call(child, 2)
	}
}

func (chart *historyChart) updateDPI(scale int, font uintptr) {
	chart.scale, chart.font = scale, font
	chart.raster.close()
	chart.composed.close()
	chart.previous.close()
	chart.signature = 0
}

func (style *materialList) updateDPI(scale int, font, strong uintptr) {
	table := materialTables[style.handle]
	if table == nil {
		return
	}
	table.scale, table.font, table.strong = scale, font, strong
	for _, owned := range []uintptr{table.mono, table.small, table.smallMono} {
		deleteGDI.Call(owned)
	}
	table.mono = paperFont(paperFaces.latin, scale, 15, 600)
	table.small = paperFont(paperFaces.body, scale, 14, 600)
	table.smallMono = paperFont(paperFaces.latin, scale, 13, 600)
	if rows, _, _ := imageListCreate.Call(1, uintptr(sketchScale(scale, 48)), 0x20, 1, 1); rows != 0 {
		sendMessage.Call(style.handle, 0x1003, 1, rows)
		if style.rows != 0 {
			imageListDestroy.Call(style.rows)
		}
		style.rows = rows
	}
}
