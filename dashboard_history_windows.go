package main

import (
	"fmt"
	"time"
	"unsafe"
)

type listNotificationHeader struct {
	window, id uintptr
	code       int32
}

func (view *dashboardWindow) handleListClick(address uintptr) {
	var header listNotificationHeader
	copyMemory.Call(uintptr(unsafe.Pointer(&header)), address, unsafe.Sizeof(header))
	if header.window != view.list {
		return
	}
	if view.detail.key != "" {
		return
	}
	row := -1
	switch header.code {
	case -2: // NM_CLICK
		var hit struct {
			header      listNotificationHeader
			row, column int32
		}
		copyMemory.Call(uintptr(unsafe.Pointer(&hit)), address, unsafe.Sizeof(hit))
		if hit.column == 0 {
			row = int(hit.row)
		}
	case -4: // NM_RETURN
		index, _, _ := sendMessage.Call(view.list, 0x100C, ^uintptr(0), 2)
		row = int(int32(index))
	}
	if row >= 0 && row < len(view.renderedApps) {
		view.openApp(view.renderedApps[row])
	}
}

func (view *dashboardWindow) pickBucket(index int) {
	if view.loading || index < 0 || index >= len(view.latest.bars) {
		return
	}
	if view.detail.key != "" {
		if view.detailBucket == index {
			return
		}
		view.detailBucket = index
		view.renderAppDetail()
		return
	} else if !view.industrial {
		view.selectedBucket = index
	}
	view.render()
}

func (view *dashboardWindow) openApp(app appUsage) {
	if view.loading || app.key == "" {
		return
	}
	date := view.latest.from
	if !view.period.byHour() {
		date = view.latest.now
	}
	if view.selectedBucket >= 0 && view.selectedBucket < len(view.latest.bars) {
		date = view.latest.bars[view.selectedBucket].from
		// Opening an app from a future cell still keeps the trend anchored to today.
		if date.After(view.latest.now) {
			date = view.latest.now
		}
	}
	date, _ = periodToday.bounds(date)
	if view.drawer == nil {
		drawer, err := view.newDrawer()
		if err != nil {
			showDashboardError(err)
			return
		}
		view.drawer = drawer
	}
	view.drawer.show(dashboardDetail{key: app.key, name: app.name, anchor: date})
	view.request()
}

func (view *dashboardWindow) backToOverview() {
	if view.drawer != nil {
		view.drawer.closeAnimated()
	}
}

func (view *dashboardWindow) renderAppDetail() {
	view.listStyle.visual(4, false, 0b0100, -1, nil)
	view.renderedApps = view.renderedApps[:0]
	setControlVisible(view.clearBucket, false)
	writeDisplayText(view.total, "—")
	writeDisplayText(view.metricLabel, "所选日期  ·  前台使用")
	writeDisplayText(view.metricNote, "近 7 天记录")
	writeDisplayText(view.chartLabel, "近 7 天前台用量  ·  点选日期查看片段")
	data := view.latest
	if view.loading || data.err != nil || len(data.bars) == 0 {
		text := "正在读取应用详情"
		if !view.loading && data.err != nil {
			text = "读取记录失败 · " + data.err.Error()
		}
		writeDisplayText(view.status, text)
		writeDisplayText(view.chartStatus, "")
		view.chart.set(nil, false, -1)
		view.renderRows(nil)
		return
	}
	index := min(view.detailBucket, len(data.bars)-1)
	bar := data.bars[index]
	pieces := piecesDuring(data.dailyPieces, bar.timeRange)
	rows := make([][6]string, 0, len(pieces))
	var background, living time.Duration
	for _, item := range pieces {
		living += item.end.Sub(item.start)
		label := "前台使用"
		switch item.kind {
		case "background":
			label = "后台驻留"
			background += item.end.Sub(item.start)
		case "unknown":
			label = "状态未知"
		case residentUnobserved:
			label = "运行补计"
		}
		if item.choice == idleExclude {
			label = "历史扣除"
		}
		end := item.end.In(bar.from.Location()).Format("15:04:05")
		if item.end.Equal(bar.to) {
			end = "次日 " + end
		}
		rows = append(rows, [6]string{item.start.In(bar.from.Location()).Format("15:04:05"), end,
			everydayDuration(item.end.Sub(item.start)), label, ""})
	}
	if living > 0 {
		writeDisplayText(view.metricNote, "运行时长 "+everydayDuration(living))
	}
	dayLabel := bucketCaption(bar, false)
	if bar.observed == 0 {
		writeDisplayText(view.total, "暂无记录")
		writeDisplayText(view.status, dayLabel+"  ·  "+bucketCoverage(bar))
	} else {
		writeDisplayText(view.total, everydayDuration(bar.foreground))
		status := fmt.Sprintf("%s  ·  前台 %s  ·  后台 %s",
			dayLabel, everydayDuration(bar.foreground), everydayDuration(background))
		writeDisplayText(view.status, status)
	}
	note := fmt.Sprintf("%s  ·  %d 个片段", bucketCoverage(bar), len(rows))
	writeDisplayText(view.chartStatus, note)
	view.chart.set(data.bars, false, index)
	view.renderRows(rows)
}

func bucketCaption(bar usageBucket, perHour bool) string {
	if perHour {
		return bar.from.Format("15:04") + "–" + bar.to.Format("15:04")
	}
	return bar.from.Format("1 月 2 日")
}

func bucketCoverage(bar usageBucket) string {
	switch {
	case bar.elapsed <= 0:
		return "尚未到该时段"
	case bar.observed <= 0:
		return "未采集"
	case bar.unknown > 0 && bar.observed+2*time.Second < bar.elapsed:
		return "已采集 " + everydayDuration(bar.observed) + "，部分前台状态未知，其余未采集"
	case bar.observed+2*time.Second < bar.elapsed:
		return "已采集 " + everydayDuration(bar.observed) + "，其余未采集"
	case bar.unknown > 0:
		return "已采集，部分前台状态未知"
	default:
		return "已采集"
	}
}
