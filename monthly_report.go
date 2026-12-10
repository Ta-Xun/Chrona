package main

import (
	_ "embed"
	"fmt"
	"html/template"
	"io"
	"math"
	"sort"
	"strings"
	"time"
)

//go:embed monthly_report.html
var monthlyReportHTML string

var monthlyReportTemplate = template.Must(template.New("monthly-report").
	Funcs(template.FuncMap{"mod": func(a, b int) int { return a % b }}).Parse(monthlyReportHTML))

type reportBar struct {
	Label, Detail, State string
	Height               int
}

type reportApp struct {
	Name, Duration string
	Length         int
}

type reportDay struct {
	Date, Coverage, Duration, Apps string
}

type reportView struct {
	Month, AsOf, Foreground, Coverage, Average   string
	PendingIdle, ExcludedIdle, Missing, Recorded string
	Days                                         []reportDay
	DailyBars, HourBars                          []reportBar
	Apps                                         []reportApp
	Background                                   []reportApp
}

func reportDuration(value float64) string {
	return everydayDuration(time.Duration(value * float64(time.Second)))
}

func percent(value, scale float64) int {
	if scale == 0 {
		return 0
	}
	return min(100, max(2, int(math.Round(100*value/scale))))
}

func renderMonthlyHTML(w io.Writer, report monthlyUsageReport) error {
	view := reportView{
		Month: report.From.Format("2006 年 1 月"), AsOf: report.AsOf.Format("2006-01-02 15:04"),
		Coverage:   fmt.Sprintf("%d / %d 天", report.Coverage.RecordedDays, report.Coverage.ElapsedDays),
		Foreground: "暂无记录", Average: "暂无记录",
		PendingIdle: reportDuration(report.Totals.PendingIdleSeconds), ExcludedIdle: reportDuration(report.Totals.ExcludedIdleSeconds),
		Missing: reportDuration(report.Coverage.MissingSeconds), Recorded: reportDuration(report.Coverage.RecordedSeconds),
	}
	if report.Coverage.RecordedDays > 0 {
		view.Foreground = reportDuration(report.Totals.ForegroundSeconds)
	}
	if report.Average != nil {
		view.Average = reportDuration(*report.Average)
	}
	var peakDay, peakHour, peakApp float64
	for _, day := range report.Days {
		peakDay = max(peakDay, day.Totals.ForegroundSeconds)
	}
	for _, hour := range report.Hours {
		peakHour = max(peakHour, hour.ForegroundSeconds)
	}
	for _, app := range report.Apps {
		peakApp = max(peakApp, app.ForegroundSeconds)
	}
	for _, day := range report.Days {
		if day.Coverage == "future" {
			continue
		}
		date, _ := time.Parse(time.DateOnly, day.Date)
		var names []string
		for _, app := range day.TopApps {
			names = append(names, app.Name)
		}
		metric := reportDuration(day.Totals.ForegroundSeconds)
		coverage := reportDuration(day.RecordedSeconds)
		if day.Coverage == "unobserved" {
			metric, coverage = "未采集", "未采集"
		}
		view.Days = append(view.Days, reportDay{date.Format("1 月 2 日"), coverage, metric, strings.Join(names, "、")})
		view.DailyBars = append(view.DailyBars, reportBar{
			Label: date.Format("2"), Detail: date.Format("1 月 2 日") + " · " + metric,
			State: day.Coverage, Height: percent(day.Totals.ForegroundSeconds, peakDay),
		})
	}
	for _, hour := range report.Hours {
		value := reportDuration(hour.ForegroundSeconds)
		state := "recorded"
		if hour.RecordedSeconds == 0 {
			value, state = "未采集", "unobserved"
		}
		view.HourBars = append(view.HourBars, reportBar{
			Label: fmt.Sprintf("%02d", hour.Hour), Detail: fmt.Sprintf("%02d 时 · %s", hour.Hour, value),
			State: state, Height: percent(hour.ForegroundSeconds, peakHour),
		})
	}
	var background []monthApp
	for _, app := range report.Apps {
		if app.ForegroundSeconds > 0 && len(view.Apps) < 8 {
			view.Apps = append(view.Apps, reportApp{app.Name, reportDuration(app.ForegroundSeconds), percent(app.ForegroundSeconds, peakApp)})
		}
		if app.BackgroundSeconds > 0 {
			background = append(background, app)
		}
	}
	sort.SliceStable(background, func(i, j int) bool {
		return background[i].BackgroundSeconds > background[j].BackgroundSeconds
	})
	for _, app := range background[:min(5, len(background))] {
		view.Background = append(view.Background, reportApp{Name: app.Name, Duration: reportDuration(app.BackgroundSeconds)})
	}
	return monthlyReportTemplate.Execute(w, view)
}
