package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"sort"
	"time"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "Chrona：", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	command := "dashboard"
	if len(args) > 0 {
		command, args = args[0], args[1:]
	}
	if command == "help" || command == "-h" || command == "--help" {
		fmt.Println("用法：Chrona dashboard | collect | report | timeline | month | api | startup | quit（各命令支持 -h）")
		return nil
	}
	if command != "dashboard" && command != "collect" && command != "report" && command != "timeline" &&
		command != "month" && command != "api" && command != "startup" && command != "quit" {
		return fmt.Errorf("未知命令 %q，运行 help 查看用法", command)
	}
	flags := flag.NewFlagSet(command, flag.ContinueOnError)
	base := os.Getenv("LOCALAPPDATA")
	if base == "" {
		var err error
		base, err = os.UserConfigDir()
		if err != nil {
			return err
		}
	}
	defaultDatabase := filepath.Join(base, "AppClock", "usage.sqlite3")
	databasePath := flags.String("db", defaultDatabase, "SQLite 数据库路径")
	if command == "quit" {
		if err := flags.Parse(args); err != nil {
			return flagResult(err)
		}
		if flags.NArg() != 0 {
			return errors.New("请使用 quit -db 指定要退出的面板数据库")
		}
		return quitDashboard(*databasePath)
	}
	if command == "startup" {
		enable := flags.Bool("enable", false, "开启并验证 Chrona 的登录启动")
		disable := flags.Bool("disable", false, "关闭 Chrona 的登录启动")
		if err := flags.Parse(args); err != nil {
			return flagResult(err)
		}
		if flags.NArg() != 0 || *enable && *disable {
			return errors.New("请单独使用 startup -enable、startup -disable，或 startup 查看状态")
		}
		manager, err := currentStartupManager()
		if err != nil {
			return err
		}
		if *enable || *disable {
			if err = manager.set(*enable); err != nil {
				return err
			}
		}
		state, err := manager.state()
		if err != nil {
			return err
		}
		return json.NewEncoder(os.Stdout).Encode(struct {
			Name    string `json:"name"`
			Enabled bool   `json:"enabled"`
			Note    string `json:"note"`
		}{startupValueName, state.enabled, state.note})
	}
	if command == "dashboard" {
		hidden := flags.Bool("tray", false, "启动后直接进入系统托盘")
		if err := flags.Parse(args); err != nil {
			return flagResult(err)
		}
		if flags.NArg() > 0 {
			return errors.New("请使用 -db 指定面板数据库")
		}
		mode := "visible"
		if *hidden {
			mode = "tray"
		}
		writeStartupEvent(*databasePath, "launch", mode)
		err := showDashboard(*databasePath, *hidden, *databasePath == defaultDatabase)
		if err != nil {
			writeStartupEvent(*databasePath, "launch_error", err.Error())
			showDashboardError(err)
		}
		return err
	}
	if command == "month" {
		now := time.Now()
		month := flags.String("month", now.Format("2006-01"), "要查询的本地月份 YYYY-MM")
		format := flags.String("format", "json", "输出格式 json 或 html")
		if err := flags.Parse(args); err != nil {
			return flagResult(err)
		}
		if flags.NArg() > 0 {
			return errors.New("请使用 -month 指定月份")
		}
		if *format != "json" && *format != "html" {
			return errors.New("格式应为 json 或 html")
		}
		date, err := parseUsageDate(*month, now, periodMonth)
		if err != nil {
			return err
		}
		report, err := queryUsageMonth(*databasePath, now, date)
		if err != nil {
			return err
		}
		if *format == "html" {
			return renderMonthlyHTML(os.Stdout, report)
		}
		out := json.NewEncoder(os.Stdout)
		out.SetIndent("", "  ")
		return out.Encode(report)
	}
	if command == "api" {
		port := flags.Int("port", defaultAPIPort, "本机 API 的监听端口")
		token := flags.String("token-file", "", "令牌文件，默认与数据库同目录")
		if err := flags.Parse(args); err != nil {
			return flagResult(err)
		}
		if flags.NArg() > 0 || *port < 0 || *port > 65535 {
			return errors.New("API 参数无效，请使用 -port 指定端口")
		}
		if *token == "" {
			*token = filepath.Join(filepath.Dir(*databasePath), "api.token")
		}
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
		defer stop()
		return runLocalAPI(ctx, *databasePath, *token, *port)
	}
	if command == "collect" {
		interval := flags.Duration("scan", 3*time.Second, "进程扫描间隔")
		duration := flags.Duration("duration", 0, "测试时自动停止。0 表示运行到 Ctrl+C")
		if err := flags.Parse(args); err != nil {
			return flagResult(err)
		}
		if flags.NArg() > 0 || *interval < 250*time.Millisecond || *duration < 0 {
			return errors.New("采集参数无效。扫描间隔至少为 250ms")
		}
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
		defer stop()
		if *duration > 0 {
			var cancel context.CancelFunc
			ctx, cancel = context.WithTimeout(ctx, *duration)
			defer cancel()
		}
		return collect(ctx, *databasePath, *interval)
	}
	filter := flags.String("app", "", "按应用名或路径筛选")
	date := flags.String("date", time.Now().Format(time.DateOnly), "本地日期 YYYY-MM-DD")
	if err := flags.Parse(args); err != nil {
		return flagResult(err)
	}
	if flags.NArg() > 0 {
		return errors.New("请使用 -app 筛选应用")
	}
	day, err := time.ParseInLocation(time.DateOnly, *date, time.Local)
	if err != nil {
		return fmt.Errorf("无效日期 %q", *date)
	}
	db, err := openDatabase(*databasePath, false)
	if err != nil {
		return err
	}
	defer db.close()
	return printReport(db, day, *filter, command == "timeline")
}

func flagResult(err error) error {
	if errors.Is(err, flag.ErrHelp) {
		return nil
	}
	return err
}

type collector struct {
	r          *recorder
	processes  map[uint32]processInfo
	session    uint32
	focus      uint32
	focusAt    time.Time
	locked     bool
	scanValid  bool
	scanSeen   bool
	lastWall   time.Time
	lastAwake  time.Duration
	awakeKnown bool
	idle       idleDetector
}

func collect(parent context.Context, filename string, interval time.Duration) (err error) {
	return collectControlled(parent, filename, interval, nil, nil)
}

func collectControlled(parent context.Context, filename string, interval time.Duration, pauseCommands <-chan bool, startedRecording func()) (err error) {
	if err := os.MkdirAll(filepath.Dir(filename), 0700); err != nil {
		return err
	}
	lock, err := acquireCollector(filename)
	if err != nil {
		return err
	}
	defer lock.Close()
	session, ok := sessionOf(uint32(os.Getpid()))
	if !ok {
		return errors.New("无法识别当前 Windows 会话")
	}
	db, err := openDatabase(filename, true)
	if err != nil {
		return err
	}
	defer db.close()
	var id [16]byte
	if _, err := rand.Read(id[:]); err != nil {
		return err
	}
	runID := hex.EncodeToString(id[:])
	started := time.Now()
	if err := db.startRun(runID, started); err != nil {
		return err
	}
	ctx, stopDesktop := context.WithCancel(parent)
	defer stopDesktop()
	notices := make(chan desktopNotice, 1024)
	desktopDone := make(chan error, 1)
	go func() {
		desktopDone <- desktopEvents(ctx, notices, func(message string) {
			fmt.Fprintln(os.Stderr, message)
		})
	}()
	c := collector{r: newRecorder(), session: session}
	c.measureClock(started)
	c.r.note(started, "recording_started")
	c.scan(started)
	if err := db.save(runID, c.r, false); err != nil {
		return err
	}
	fmt.Printf("开始采集，Windows 会话 %d\n本地数据 %s\n按 Ctrl+C 结束。\n", session, filename)
	if startedRecording != nil {
		startedRecording()
	}
	defer func() {
		now := time.Now()
		c.measureClock(now)
		c.sampleIdle(now)
		c.r.checkpoint(now)
		c.r.note(c.r.last, "recording_stopped")
		err = errors.Join(err, db.save(runID, c.r, true))
	}()
	scans := time.NewTicker(interval)
	defer scans.Stop()
	saves := time.NewTicker(5 * time.Second)
	defer saves.Stop()
	paused := false
	observeNotice := func(notice desktopNotice) {
		if !paused {
			c.handle(notice)
		} else if notice.kind == "lock" || notice.kind == "unlock" {
			c.locked = notice.kind == "lock"
		}
	}
	drainNotices := func() {
		for range len(notices) {
			observeNotice(<-notices)
		}
	}
	for {
		select {
		case <-ctx.Done():
			drainNotices()
			return nil
		case desktopErr := <-desktopDone:
			if desktopErr != nil {
				fmt.Fprintf(os.Stderr, "窗口事件不可用，将使用定期扫描：%v\n", desktopErr)
			}
			desktopDone = nil
		case notice := <-notices:
			observeNotice(notice)
		case pause := <-pauseCommands:
			if pause == paused {
				continue
			}
			drainNotices()
			now := time.Now()
			if pause {
				c.measureClock(now)
				c.sampleIdle(now)
				c.idle = idleDetector{}
				c.r.pause(now, "user_paused")
			} else {
				c.measureClock(now)
				c.r.resume(now, "user_resumed")
				c.scan(now)
			}
			paused = pause
			if err := db.save(runID, c.r, false); err != nil {
				return err
			}
		case <-scans.C:
			if paused {
				continue
			}
			drainNotices()
			now := time.Now()
			c.measureClock(now)
			c.scan(now)
		case <-saves.C:
			drainNotices()
			now := time.Now()
			c.measureClock(now)
			c.sampleIdle(now)
			c.r.checkpoint(now)
			if err := db.save(runID, c.r, false); err != nil {
				return err
			}
		}
	}
}

func (c *collector) measureClock(now time.Time) {
	awake, available := awakeTime()
	previous := c.lastWall
	wallDelta := now.UTC().Sub(previous.UTC())
	awakeDelta := awake - c.lastAwake
	clockDiscontinuity := available && c.awakeKnown &&
		(wallDelta-awakeDelta > 4*time.Second || awakeDelta-wallDelta > 4*time.Second)
	c.lastWall, c.lastAwake, c.awakeKnown = now, awake, available
	if clockDiscontinuity && !c.r.suspended {
		c.idle = idleDetector{}
		c.r.pause(previous, "clock_gap")
		c.r.resume(now, "recording_resumed")
		c.scanValid = false
	}
}

func (c *collector) scan(at time.Time) {
	if c.r.suspended {
		return
	}
	processes, err := scanProcesses(c.session, c.processes)
	if err != nil {
		if !c.scanSeen || c.scanValid {
			c.r.note(at, "scan_unavailable")
		}
		c.scanSeen = true
		c.scanValid = false
		c.idle = idleDetector{}
		c.observe(at)
		return
	}
	c.scanSeen = true
	c.scanValid = true
	c.processes = processes
	c.focus = foregroundPID()
	at = time.Now()
	c.focusAt = at
	c.observe(at)
	c.sampleIdle(at)
}

func (c *collector) sampleIdle(at time.Time) {
	if c.locked || c.r.suspended || !c.scanValid {
		c.idle = idleDetector{}
		return
	}
	if tick, age, ok := lastInputAge(); ok {
		c.r.idle = append(c.r.idle, c.idle.sample(at, tick, age)...)
	} else {
		c.idle = idleDetector{}
	}
}

func (c *collector) observe(at time.Time) {
	apps, focus, known := summarizeProcesses(c.processes, c.focus)
	if c.locked {
		focus, known = "", true
	}
	c.r.observe(at, apps, focus, known && c.scanValid)
}

func (c *collector) handle(notice desktopNotice) {
	switch notice.kind {
	case "sleep":
		if !c.r.suspended {
			c.idle = idleDetector{}
			c.r.pause(notice.at, "sleep")
		}
	case "wake":
		if c.r.suspended {
			c.r.resume(notice.at, "wake")
			c.measureClock(time.Now())
			c.scan(notice.at)
		}
	case "lock", "unlock":
		c.idle = idleDetector{}
		c.locked = notice.kind == "lock"
		c.r.note(notice.at, notice.kind)
		if !c.locked {
			c.focus = foregroundPID()
			c.focusAt = notice.at
		}
		c.observe(notice.at)
	case "focus":
		if c.r.suspended || c.locked || notice.at.Before(c.focusAt) {
			return
		}
		c.measureClock(time.Now())
		c.focus = notice.pid
		c.focusAt = notice.at
		if c.processes != nil && notice.pid != 0 && notice.pid != uint32(os.Getpid()) {
			_, exists := c.processes[notice.pid]
			if session, ok := sessionOf(notice.pid); !exists && ok && session == c.session {
				info := inspectProcess(notice.pid, "", processInfo{})
				if info.name != "" {
					c.processes[notice.pid] = info
				}
			}
		}
		c.observe(notice.at)
	}
}

func printReport(db *database, day time.Time, filter string, timeline bool) error {
	end := day.AddDate(0, 0, 1)
	now := time.Now()
	spans, err := db.spansIn(day, end, filter)
	if err != nil {
		return err
	}
	window := timeRange{day, end}
	if now.Before(end) {
		window.to = now
	}
	if window.to.After(day) {
		_, unavailable, err := db.coverageIn(window)
		if err != nil {
			return err
		}
		evidence, err := db.residenceIn(window, now, unavailable)
		if err != nil {
			return err
		}
		filtered := evidence[:0]
		for _, item := range evidence {
			if matchingApp(item.app.key, item.app.name, filter) {
				filtered = append(filtered, item)
			}
		}
		spans = withResidence(spans, filtered)
	}
	fmt.Println(day.Format(time.DateOnly))
	if timeline {
		events, err := db.eventsIn(day, end, filter)
		if err != nil {
			return err
		}
		printTimeline(spans, events)
	} else {
		printSummary(spans)
	}
	if len(spans) == 0 {
		fmt.Println("所选日期和应用没有可统计的时段。")
	}
	return nil
}

func printSummary(spans []span) {
	rows := summarizeUsage(spans, nil)
	fmt.Println("应用 | 运行时长 | 其中补计 | 前台 | 后台驻留 | 状态未知")
	for _, row := range rows {
		fmt.Printf("%s | %s | %s | %s | %s | %s\n", row.name, formatDuration(row.resident), formatDuration(row.backfilled),
			formatDuration(row.foreground), formatDuration(row.background), formatDuration(row.unknown))
	}
}

func printTimeline(spans []span, events []event) {
	type line struct {
		at   time.Time
		text string
	}
	var lines []line
	for _, item := range events {
		label := map[string]string{
			"detected": "首次发现", "exit": "已退出（观察时间）", "recording_started": "开始记录",
			"recording_stopped": "停止记录", "sleep": "进入睡眠", "wake": "唤醒", "lock": "锁屏",
			"unlock": "解锁", "clock_gap": "时钟或睡眠断档", "recording_resumed": "恢复记录",
			"scan_unavailable":      "进程扫描暂不可用",
			"recording_interrupted": "上次采集的最后确认时间 · 此后有断档",
			"user_paused":           "手动暂停",
			"user_resumed":          "手动继续",
		}[item.kind]
		if item.detail == "process_creation" {
			label += " · 进程启动 " + item.at.Local().Format(time.DateTime)
		}
		lines = append(lines, line{item.observed, label + " " + item.app.name})
	}
	for _, item := range spans {
		label := map[string]string{"foreground": "前台", "background": "后台驻留", "unknown": "状态未知", residentUnobserved: "运行补计（状态未知）"}[item.kind]
		lines = append(lines, line{item.start, fmt.Sprintf("至 %s  %s  %s  %s",
			item.end.Local().Format("15:04:05.000"), item.app.name, label, formatDuration(item.end.Sub(item.start)))})
	}
	sort.SliceStable(lines, func(i, j int) bool { return lines[i].at.Before(lines[j].at) })
	for _, item := range lines {
		fmt.Printf("%s  %s\n", item.at.Local().Format("15:04:05.000"), item.text)
	}
}

func formatDuration(d time.Duration) string {
	if d > 0 && d < 100*time.Millisecond {
		return "<0.1s"
	}
	return d.Round(100 * time.Millisecond).String()
}
