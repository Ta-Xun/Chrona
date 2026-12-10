package main

import (
	"bytes"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestReportAndLocalAPIUseTheSameReviewedUsage(t *testing.T) {
	path := filepath.Join(t.TempDir(), "usage.sqlite3")
	db, err := openDatabase(path, true)
	if err != nil {
		t.Fatal(err)
	}
	defer db.close()
	now := time.Date(2026, 12, 4, 12, 0, 0, 0, time.Local)
	start := now.Add(-3 * time.Hour)
	const run = "report-fixture"
	if err := db.startRun(run, start); err != nil {
		t.Fatal(err)
	}
	app := application{key: `c:\private\chrome.exe`, name: "chrome"}
	r := newRecorder()
	r.spans = []span{{app, "foreground", start, start.Add(time.Hour)}}
	idleStart := start.Add(10 * time.Minute)
	r.idle = []timeRange{{idleStart, idleStart.Add(20 * time.Minute)}}
	r.last = start.Add(time.Hour)
	if err := db.save(run, r, true); err != nil {
		t.Fatal(err)
	}
	if err := db.reviewIdle(idleReviewCommand{idleReviewKey{run, "app:Google Chrome", idleStart.UnixNano()}, idleExclude}); err != nil {
		t.Fatal(err)
	}

	const token = "fixture"
	handler := apiHandler(path, token, func() time.Time { return now })
	request := func(method, host, route, auth string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, "http://"+host+route, nil)
		if auth != "" {
			req.Header.Set("Authorization", "Bearer "+auth)
		}
		result := httptest.NewRecorder()
		handler.ServeHTTP(result, req)
		return result
	}
	for _, check := range []struct {
		method, host, route, auth string
		status                    int
	}{
		{http.MethodGet, "127.0.0.1", "/v1/usage/month", "", http.StatusUnauthorized},
		{http.MethodGet, "example.net", "/v1/usage/month", token, http.StatusForbidden},
		{http.MethodPost, "127.0.0.1", "/v1/usage/month", token, http.StatusMethodNotAllowed},
		{"GET", "127.0.0.1", "/v1/usage/month?month=2026-13", token, 400},
		{"GET", "127.0.0.1", "/v1/usage/day?date=2026-12-04&app_id=123", token, 400},
		{"GET", "127.0.0.1", "/v1/usage/day?date=2026-12-04&app_id=000000000000000000000000", token, 404},
	} {
		got := request(check.method, check.host, check.route, check.auth)
		if got.Code != check.status {
			t.Errorf("%s: got %d, want %d", check.route, got.Code, check.status)
		}
	}
	month := request("GET", "127.0.0.1", "/v1/usage/month?month=2026-12", token)
	var report monthlyUsageReport
	if err := json.Unmarshal(month.Body.Bytes(), &report); err != nil || month.Code != 200 ||
		report.Totals.ForegroundSeconds != 2400 || report.Totals.ExcludedIdleSeconds != 1200 || len(report.Apps) != 1 {
		t.Fatalf("unexpected month API: status=%d totals=%+v apps=%d (%v)", month.Code, report.Totals, len(report.Apps), err)
	}
	if month.Header().Get("Cache-Control") != "no-store" || strings.Contains(month.Body.String(), "chrome.exe") {
		t.Fatal("month API could be cached or leaked an internal path")
	}
	day := request("GET", "127.0.0.1", "/v1/usage/day?date=2026-12-04&app_id="+report.Apps[0].ID, token)
	var daily dailyUsageReport
	if err := json.Unmarshal(day.Body.Bytes(), &daily); err != nil || day.Code != 200 ||
		daily.Totals.ForegroundSeconds != 2400 || daily.Segments == nil ||
		len(*daily.Segments) != 3 || (*daily.Segments)[1].IdleReview != "exclude" {
		t.Fatalf("unexpected day API: status=%d total=%+v segments=%v (%v)", day.Code, daily.Totals, daily.Segments, err)
	}
	for _, check := range []struct {
		period usagePeriod
		unit   string
		days   int
	}{
		{periodToday, "day", 1}, {periodWeek, "week", 7}, {periodMonth, "month", 31},
	} {
		rangeReport, err := queryUsageRange(path, now, newUsageReportRange(check.period, now))
		if err != nil || rangeReport.Period != check.unit || len(rangeReport.Days) != check.days ||
			rangeReport.Coverage.RecordedDays != 1 || rangeReport.Totals != report.Totals ||
			rangeReport.Hours[9].ForegroundSeconds != 2400 {
			t.Errorf("%s report gave %d days, coverage %+v and totals %+v: %v",
				check.unit, len(rangeReport.Days), rangeReport.Coverage, rangeReport.Totals, err)
		}
	}
	report.Apps[0].Name = "<script>alert(1)</script>"
	var html bytes.Buffer
	if err := renderMonthlyHTML(&html, report); err != nil {
		t.Fatal(err)
	}
	output := html.String()
	if !strings.Contains(output, "40 分 00 秒") || !strings.Contains(output, "20 分 00 秒") ||
		!strings.Contains(output, "&lt;script&gt;") || strings.Contains(output, "<script>") || strings.Contains(output, "ZgotmplZ") {
		t.Fatal("HTML report totals, escaping or chart styles are incorrect")
	}
}

func TestLocalAPIListensOnLoopbackWithFixtureToken(t *testing.T) {
	dir := t.TempDir()
	tokenPath := filepath.Join(dir, "fixture.token")
	fixture := strings.Repeat("12", 32)
	if err := os.WriteFile(tokenPath, []byte(fixture+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	api, err := openLocalAPI(filepath.Join(dir, "empty.sqlite3"), tokenPath, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer api.close()
	if address := api.listener.Addr().(*net.TCPAddr); !address.IP.IsLoopback() {
		t.Fatal("API is bound outside loopback")
	}
	done := make(chan error, 1)
	go func() { done <- api.serve() }()
	client := &http.Client{Timeout: 3 * time.Second, Transport: &http.Transport{}}
	defer client.CloseIdleConnections()
	request, err := http.NewRequest(http.MethodGet, "http://"+api.listener.Addr().String()+"/v1/usage/month?month=2026-12", nil)
	if err != nil {
		t.Fatal(err)
	}
	response, err := client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthenticated request returned %d", response.StatusCode)
	}
	request = request.Clone(request.Context())
	request.Header.Set("Authorization", "Bearer "+fixture)
	response, err = client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	var report monthlyUsageReport
	decodeErr := json.NewDecoder(response.Body).Decode(&report)
	response.Body.Close()
	if decodeErr != nil || response.StatusCode != http.StatusOK || report.Month != "2026-12" {
		t.Fatalf("authenticated request returned %d for month %q: %v", response.StatusCode, report.Month, decodeErr)
	}
	api.close()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
