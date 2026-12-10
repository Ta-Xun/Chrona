package main

import "time"

type usagePeriod int

const (
	periodToday usagePeriod = iota
	periodYesterday
	periodWeek
	periodMonth
)

func (p usagePeriod) byHour() bool {
	return p == periodToday || p == periodYesterday
}

func (p usagePeriod) bounds(now time.Time) (time.Time, time.Time) {
	year, month, day := now.Date()
	today := time.Date(year, month, day, 0, 0, 0, 0, now.Location())
	switch p {
	case periodYesterday:
		return today.AddDate(0, 0, -1), today
	case periodWeek:
		daysSinceMonday := (int(today.Weekday()) + 6) % 7
		monday := today.AddDate(0, 0, -daysSinceMonday)
		return monday, monday.AddDate(0, 0, 7)
	case periodMonth:
		first := time.Date(year, month, 1, 0, 0, 0, 0, now.Location())
		return first, first.AddDate(0, 1, 0)
	default:
		return today, today.AddDate(0, 0, 1)
	}
}

func (p usagePeriod) label() string {
	switch p {
	case periodYesterday:
		return "昨天"
	case periodWeek:
		return "本周"
	case periodMonth:
		return "本月"
	default:
		return "今天"
	}
}

func (p usagePeriod) reportName() string {
	switch p {
	case periodWeek:
		return "周报"
	case periodMonth:
		return "月报"
	default:
		return "日报"
	}
}
