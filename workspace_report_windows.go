package main

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"
)

const (
	reportFrontID      = 301
	reportBackID       = 302
	reportDaysID       = 303
	reportChartDaysID  = 306
	reportChartHoursID = 307
	reportRunningID    = 308
)

type reportResult struct {
	span usageReportRange
	data rangeUsageReport
	err  error
}

type reportPane struct {
	picker                        datePicker
	title, note, chartLabel, list uintptr
	labels, values                [3]uintptr
	tabs                          [4]uintptr
	charts                        [2]uintptr
	chart                         *historyChart
	listStyle                     materialList
	compactValue                  uintptr
	tab                           int
	hourly                        bool
	loading                       bool
	data                          rangeUsageReport
	cache                         map[usageReportRange]rangeUsageReport
	applied                       [][4]string
	renderedSpan                  usageReportRange
	headings                      [4]string
	requests                      chan usageReportRange
	replies                       chan reportResult
}

func (ui *workspaceUI) initReport() error {
	p := &ui.report
	p.requests = make(chan usageReportRange, 1)
	p.cache = make(map[usageReportRange]rangeUsageReport)
	p.replies = make(chan reportResult, 1)
	p.title = ui.label(pageReport, "用量报告", false, true)
	p.compactValue = paperFont(paperFaces.title, ui.scale, 21, 600)
	requested := p.picker.span
	p.picker = ui.createPicker(pageReport, periodToday)
	if !requested.Start.IsZero() {
		p.picker.span = requested
	}
	p.note = ui.label(pageReport, "", true, false)
	p.chartLabel = ui.label(pageReport, "前台用量趋势", false, false)
	sendMessage.Call(p.chartLabel, wmSetFont, ui.strong, 0)
	ui.whiteLabels[p.chartLabel] = true
	p.charts[0] = ui.action(pageReport, "按天", reportChartDaysID, false)
	p.charts[1] = ui.action(pageReport, "按小时", reportChartHoursID, false)
	for i, title := range []string{"前台使用", "已采集", "采集日均"} {
		p.labels[i] = ui.label(pageReport, title, true, false)
		p.values[i] = ui.label(pageReport, "—", false, true)
		ui.whiteLabels[p.labels[i]], ui.whiteLabels[p.values[i]] = true, true
	}
	for i, title := range []string{"前台排行", "后台驻留", "每日明细", "运行时长"} {
		ids := [...]uintptr{reportFrontID, reportBackID, reportDaysID, reportRunningID}
		p.tabs[i] = ui.action(pageReport, title, ids[i], false)
	}
	p.list = ui.control(ui.body, "SysListView32", "", wsTabStop|0x0001|0x0004|0x0008|0x0040|0x8000, 304, ui.font)
	if p.list == 0 {
		return fmt.Errorf("创建报告明细列表失败")
	}
	ui.groups[pageReport] = append(ui.groups[pageReport], p.list)
	for i := range 4 {
		setListHeading(p.list, i, "", true)
	}
	setListHeading(p.list, 4, "用量对比", true)
	sendMessage.Call(p.list, lvmSetExStyle, 0, 0x14020)
	p.listStyle = styleMaterialList(p.list, ui.font, ui.strong, ui.scale)
	p.listStyle.rankColumn(4)
	chart, err := createHistoryChart(ui.body, ui.instance, ui.className+"-Report", ui.scale, nil)
	if err != nil {
		return err
	}
	p.chart = chart
	chart.font = ui.font
	ui.groups[pageReport] = append(ui.groups[pageReport], chart.handle)
	ctx, database, body, requests, replies := ui.ctx, ui.database, ui.body, p.requests, p.replies
	go func() {
		for {
			select {
			case span := <-requests:
				data, err := queryUsageRange(database, time.Now(), span)
				select {
				case replies <- reportResult{span, data, err}:
					postMessage.Call(body, workspaceReport, 0, 0)
				case <-ctx.Done():
					return
				}
			case <-ctx.Done():
				return
			}
		}
	}()
	return nil
}

func (ui *workspaceUI) openReport(span usageReportRange) {
	ui.report.picker.span = span
	ui.navigate(pageReport)
}

func (ui *workspaceUI) layoutReport(width, height int) {
	p := &ui.report
	x, inner := ui.centered(width, 1420)
	px := ui.px
	moveControl(p.title, x, px(25), min(inner, px(155)), px(42))
	ui.layoutPicker(&p.picker, x, px(77))
	cell := inner / 3
	for i := range p.labels {
		left := x + i*cell + px(17)
		moveControl(p.labels[i], left, px(145), cell-px(28), px(21))
		moveControl(p.values[i], left, px(171), cell-px(28), px(36))
		font := ui.titleFont
		if inner < px(600) && p.compactValue != 0 {
			font = p.compactValue
		}
		if current, _, _ := sendMessage.Call(p.values[i], 0x31, 0, 0); current != font {
			sendMessage.Call(p.values[i], wmSetFont, font, 1)
		}
	}
	plot := ui.reportPlotHeight(height)
	moveControl(p.chartLabel, x+px(17), px(229), inner-px(185), px(22))
	for i, tab := range p.charts {
		moveControl(tab, x+inner-px(151-67*i), px(229), px(62), px(24))
	}
	moveControl(p.chart.handle, x+px(8), px(253), inner-px(16), plot)
	footer := px(266) + plot
	moveControl(p.note, x+px(23), footer, inner-px(23), px(23))
	for i, tab := range p.tabs {
		moveControl(tab, x+px(110*i), footer+px(33), px(103), px(32))
	}
	top := footer + px(74)
	moveControl(p.list, x+px(5), top+px(5), inner-px(10), height-top-px(21))
	room := inner - px(33)
	cols := [5]int{room * 34 / 100, room * 18 / 100, room * 15 / 100, room * 16 / 100, room * 17 / 100}
	if p.tab == 2 {
		cols = [5]int{room * 23 / 100, room * 20 / 100, room * 20 / 100, room * 37 / 100, 0}
	} else if inner < px(560) {
		cols = [5]int{room * 36 / 100, room * 26 / 100, room * 17 / 100, room * 21 / 100, 0}
	}
	for i, size := range cols {
		setMaterialColumnWidth(p.list, i, size)
	}
}

func (ui *workspaceUI) paintReport(dc uintptr, width, height int) {
	x, inner := ui.centered(width, 1420)
	px, plot := ui.px, ui.reportPlotHeight(height)
	cell := inner / 3
	if ui.liveLayout {
		for i := range 3 {
			ui.panel(dc, x+i*cell+px(5), px(123), cell-px(11), px(91))
		}
		drawResizeCard(dc, materialRect(x, px(224), inner, px(38)+plot), colorPlot, ui.scale)
		top := px(340) + plot
		drawResizeCard(dc, materialRect(x, top, inner, height-top-px(15)), colorLedger, ui.scale)
		return
	}
	art := min(px(250), inner-px(171))
	sketchChapter(dc, x+inner-art, px(3), art, ui.scale, pageReport)
	sketchHeaderGesture(dc, max(x+px(176), x+inner-art-px(420)), x+inner-art-px(5), px(16), ui.scale, pageReport)
	for i := range 3 {
		stockX := x + i*cell + px(3)
		backer := materialRect(stockX, px(124), cell-px(11), px(90))
		sketchTilt(dc, backer, float64(1-i%2*2)*1.15, func() {
			markerSurface(dc, backer, ui.scale, 1, 1, pencilMix(colorBacking, pagePigments[pageReport].wash, 30), 0, .45, false)
		})
		ui.panel(dc, x+i*cell, px(123), cell-px(11), px(91))
		tab := materialRect(x+i*cell+px(18), px(118), px(33), px(9))
		sketchTilt(dc, tab, float64(4-4*i), func() {
			markerSurface(dc, tab, ui.scale, 1, 0, pencilMix(colorBacking, pagePigments[pageReport].wash, 53), pagePigments[pageReport].wash, .45, false)
		})
	}
	markerRecess(dc, materialRect(x, px(224), inner, px(38)+plot), ui.scale)
	top := px(340) + plot
	markerSurface(dc, materialRect(x, top, inner, height-top-px(15)), ui.scale, 6, 3, colorLedger, 0, .65, false)
}

func (ui *workspaceUI) reportActivityRect() [4]int32 {
	width, height := clientSize(ui.body)
	x, _ := ui.centered(width, 1420)
	return materialRect(x+ui.px(1), ui.px(275)+ui.reportPlotHeight(height), ui.px(21), ui.px(10))
}

func (ui *workspaceUI) reportPlotHeight(height int) int {
	return max(ui.px(78), min(ui.px(146), (height-ui.px(167))/4))
}

func (ui *workspaceUI) loadReport() {
	p := &ui.report
	writeDisplayText(p.title, p.picker.span.Period.reportName())
	ui.renderPicker(&p.picker)
	span := p.picker.span
	cached, ok := p.cache[span]
	if ok && time.Since(cached.AsOf) < 4*time.Minute {
		if p.renderedSpan == span && p.data.AsOf.Equal(cached.AsOf) {
			p.loading = false
			return
		}
		p.data = cached
		p.loading = false
	} else {
		p.loading = true
	}
	ui.renderReport()
	if !ok && p.data.From.IsZero() {
		writeDisplayText(p.note, "正在读取用量…")
	}
	select {
	case <-p.requests:
	default:
	}
	p.requests <- p.picker.span
}

func (ui *workspaceUI) receiveReport() {
	p := &ui.report
	select {
	case result := <-p.replies:
		if result.err == nil && !ui.suspended {
			if len(p.cache) >= 9 {
				clear(p.cache)
			}
			p.cache[result.span] = result.data
		}
		if ui.suspended || ui.page != pageReport || result.span != p.picker.span {
			return
		}
		p.loading = false
		invalidateDrawing(ui.body, ui.reportActivityRect())
		if result.err != nil {
			writeDisplayText(p.note, "读取用量失败，可以切换日期或重新打开报告。")
			return
		}
		p.data = result.data
		ui.renderReport()
	default:
	}
}

func (ui *workspaceUI) renderReport() {
	p, report := &ui.report, ui.report.data
	if !p.loading && !report.From.IsZero() {
		p.renderedSpan = p.picker.span
	}
	front, recorded, average := "—", "—", "—"
	thirdLabel := "采集日均"
	if p.picker.span.Period == periodToday {
		thirdLabel = "前台应用"
	}
	writeDisplayText(p.labels[2], thirdLabel)
	if !report.From.IsZero() {
		recorded = reportDuration(report.Coverage.RecordedSeconds)
		front = "暂无记录"
		if report.Coverage.RecordedSeconds > 0 {
			front = reportDuration(report.Totals.ForegroundSeconds)
		}
		if report.Average != nil {
			average = reportDuration(*report.Average)
		}
		if p.picker.span.Period == periodToday {
			var apps int
			for _, app := range report.Apps {
				if app.ForegroundSeconds > 0 {
					apps++
				}
			}
			average = fmt.Sprintf("%d 个", apps)
		}
	}
	for i, value := range []string{front, recorded, average} {
		writeDisplayText(p.values[i], value)
	}
	ui.renderReportChart()
	ui.renderReportTable()
}

func (ui *workspaceUI) renderReportChart() {
	p, report := &ui.report, ui.report.data
	oneDay := p.picker.span.Period == periodToday
	perHour := oneDay || p.hourly
	for i, tab := range p.charts {
		ui.buttonStyle[tab] = (i == 1) == perHour
		setControlVisible(tab, ui.page == pageReport && !oneDay)
		invalidateRect.Call(tab, 0, 0)
	}
	p.chart.hourTotals = !oneDay && perHour
	var bars []usageBucket
	caption := "每日前台用量  ·  灰色短线为未采集"
	if perHour {
		caption = "分时前台用量  ·  灰色短线为未采集"
	}
	writeDisplayText(p.chartLabel, caption)
	if !report.From.IsZero() && perHour {
		for _, hour := range report.Hours {
			start := time.Date(report.From.Year(), report.From.Month(), report.From.Day(), hour.Hour, 0, 0, 0, report.From.Location())
			elapsed := max(0, min(time.Hour, report.AsOf.Sub(start)))
			if !oneDay {
				elapsed = max(time.Second, reportSeconds(hour.RecordedSeconds))
			}
			bars = append(bars, usageBucket{timeRange: timeRange{start, start.Add(time.Hour)},
				elapsed: elapsed, observed: reportSeconds(hour.RecordedSeconds), foreground: reportSeconds(hour.ForegroundSeconds)})
		}
	} else if !report.From.IsZero() {
		for i, day := range report.Days {
			start := report.From.AddDate(0, 0, i)
			bars = append(bars, usageBucket{timeRange: timeRange{start, start.AddDate(0, 0, 1)},
				elapsed: reportSeconds(day.RecordedSeconds + day.MissingSeconds), observed: reportSeconds(day.RecordedSeconds),
				foreground: reportSeconds(day.Totals.ForegroundSeconds)})
		}
	}
	p.chart.set(bars, perHour, -1)
}

func reportSeconds(value float64) time.Duration {
	return time.Duration(value * float64(time.Second))
}

func (ui *workspaceUI) renderReportTable() {
	p := &ui.report
	if report := p.data; !report.From.IsZero() {
		note := "未采集 " + reportDuration(report.Coverage.MissingSeconds)
		if p.tab == 3 {
			note = "运行时长按本地午夜划分 · 补计部分的前后台状态未知"
		}
		writeDisplayText(p.note, note)
	}
	for i, tab := range p.tabs {
		ui.buttonStyle[tab] = i == p.tab
		invalidateRect.Call(tab, 0, 0)
	}
	rows, headings, bars := usageReportRows(p.data.usageBreakdown, p.tab)
	if p.tab == 2 {
		p.listStyle.visual(4, false, 0b0110, -1, nil)
	} else {
		p.listStyle.visual(5, len(rows) != 0, 0b1110, 4, bars)
	}
	if len(rows) == 0 && !p.data.From.IsZero() {
		rows = append(rows, [4]string{"这段时间暂无记录"})
	}
	changedHeadings := p.headings != headings
	if changedHeadings {
		p.headings = headings
		for col, heading := range headings {
			setListHeading(p.list, col, heading, false)
		}
	}
	if slices.Equal(p.applied, rows) {
		if changedHeadings {
			width, height := clientSize(ui.body)
			ui.layoutReport(width, height)
		}
		return
	}
	if len(p.applied) != len(rows) {
		sendMessage.Call(p.list, 0x000b, 0, 0)
		defer func() { sendMessage.Call(p.list, 0x000b, 1, 0); invalidateRect.Call(p.list, 0, 0) }()
	}
	for row := len(p.applied) - 1; row >= len(rows); row-- {
		sendMessage.Call(p.list, lvmDeleteItem, uintptr(row), 0)
	}
	for row, cells := range rows {
		for col, value := range cells {
			if row >= len(p.applied) || p.applied[row][col] != value {
				setListCell(p.list, row, col, value, row >= len(p.applied) && col == 0)
			}
		}
	}
	p.applied = append(p.applied[:0], rows...)
	if changedHeadings {
		width, height := clientSize(ui.body)
		ui.layoutReport(width, height)
	}
}

func usageReportRows(report usageBreakdown, tab int) ([][4]string, [4]string, []float64) {
	var rows [][4]string
	var bars []float64
	switch tab {
	case 1:
		apps := slices.Clone(report.Apps)
		slices.SortStableFunc(apps, func(a, b monthApp) int { return cmp.Compare(b.BackgroundSeconds, a.BackgroundSeconds) })
		for _, app := range apps {
			if app.BackgroundSeconds > 0 {
				rows = append(rows, [4]string{app.Name, reportDuration(app.BackgroundSeconds),
					reportDuration(app.ForegroundSeconds), fmt.Sprintf("%d 天", app.ForegroundDays)})
				bars = append(bars, app.BackgroundSeconds)
			}
		}
		return rows, [4]string{"应用", "后台驻留", "前台使用", "前台天数"}, bars
	case 2:
		for _, day := range report.Days {
			if day.Coverage == "future" {
				continue
			}
			front, coverage := reportDuration(day.Totals.ForegroundSeconds), reportDuration(day.RecordedSeconds)
			if day.Coverage == "unobserved" {
				front, coverage = "未采集", "未采集"
			}
			var names []string
			for _, app := range day.TopApps {
				names = append(names, app.Name)
			}
			rows = append(rows, [4]string{day.Date, front, coverage, strings.Join(names, "、")})
		}
		return rows, [4]string{"日期", "前台使用", "采集时长", "主要应用"}, nil
	case 3:
		apps := slices.Clone(report.Apps)
		slices.SortStableFunc(apps, func(a, b monthApp) int { return cmp.Compare(b.RunningSeconds, a.RunningSeconds) })
		for _, app := range apps {
			if app.RunningSeconds > 0 {
				rows = append(rows, [4]string{app.Name, reportDuration(app.RunningSeconds),
					reportDuration(app.InferredRunningSeconds), reportDuration(app.ForegroundSeconds)})
				bars = append(bars, app.RunningSeconds)
			}
		}
		return rows, [4]string{"应用", "运行时长", "其中补计", "前台使用"}, bars
	default:
		for _, app := range report.Apps {
			if app.ForegroundSeconds > 0 {
				rows = append(rows, [4]string{app.Name, reportDuration(app.ForegroundSeconds),
					fmt.Sprintf("%d 天", app.ForegroundDays), reportDuration(app.BackgroundSeconds)})
				bars = append(bars, app.ForegroundSeconds)
			}
		}
		return rows, [4]string{"应用", "前台使用", "前台天数", "后台驻留"}, bars
	}
}
