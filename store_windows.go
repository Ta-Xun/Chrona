package main

import (
	"errors"
	"fmt"
	"runtime"
	"syscall"
	"time"
	"unsafe"
)

var sqlite = syscall.NewLazyDLL("winsqlite3.dll")

var (
	copyMemory = kernel.NewProc("RtlMoveMemory")
	stringSize = kernel.NewProc("lstrlenA")
	sqlOpen    = sqlite.NewProc("sqlite3_open_v2")
	sqlClose   = sqlite.NewProc("sqlite3_close_v2")
	sqlTimeout = sqlite.NewProc("sqlite3_busy_timeout")
	sqlPrepare = sqlite.NewProc("sqlite3_prepare_v2")
	sqlText    = sqlite.NewProc("sqlite3_bind_text")
	sqlNumber  = sqlite.NewProc("sqlite3_bind_int64")
	sqlStep    = sqlite.NewProc("sqlite3_step")
	sqlReset   = sqlite.NewProc("sqlite3_reset")
	sqlFinal   = sqlite.NewProc("sqlite3_finalize")
	sqlError   = sqlite.NewProc("sqlite3_errmsg")
	sqlColText = sqlite.NewProc("sqlite3_column_text")
	sqlColSize = sqlite.NewProc("sqlite3_column_bytes")
	sqlColInt  = sqlite.NewProc("sqlite3_column_int64")
)

type database struct {
	handle uintptr
}

type statement struct {
	db     *database
	handle uintptr
}

const (
	sqliteOK   = 0
	sqliteRow  = 100
	sqliteDone = 101
)

func openDatabase(path string, writer bool) (*database, error) {
	if err := sqlite.Load(); err != nil {
		return nil, err
	}
	flags := uintptr(1) // Read only.
	if writer {
		flags = 2 | 4 // Read/write and create.
	}
	name, err := syscall.BytePtrFromString(path)
	if err != nil {
		return nil, err
	}
	db := &database{}
	result, _, _ := sqlOpen.Call(uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(&db.handle)), flags, 0)
	runtime.KeepAlive(name)
	if result != sqliteOK {
		err := db.failure("打开数据库", result)
		db.close()
		return nil, err
	}
	sqlTimeout.Call(db.handle, 3000)
	if !writer {
		return db, nil
	}
	for _, query := range []string{
		"PRAGMA journal_mode=WAL",
		"PRAGMA synchronous=NORMAL",
		`CREATE TABLE IF NOT EXISTS runs (
			id TEXT PRIMARY KEY, started INTEGER NOT NULL, heartbeat INTEGER NOT NULL, ended INTEGER
		)`,
		`CREATE TABLE IF NOT EXISTS spans (
			run TEXT NOT NULL, app TEXT NOT NULL, name TEXT NOT NULL, kind TEXT NOT NULL,
			started INTEGER NOT NULL, ended INTEGER NOT NULL, PRIMARY KEY (run, app, started)
		) WITHOUT ROWID`,
		"CREATE INDEX IF NOT EXISTS span_end ON spans (ended)",
		`CREATE TABLE IF NOT EXISTS events (
			run TEXT NOT NULL, occurred INTEGER NOT NULL, observed INTEGER NOT NULL,
			app TEXT NOT NULL, name TEXT NOT NULL, kind TEXT NOT NULL, detail TEXT NOT NULL
		)`,
		"CREATE INDEX IF NOT EXISTS event_observed ON events (observed)",
		"CREATE INDEX IF NOT EXISTS event_run_observed ON events (run, observed)",
		"CREATE INDEX IF NOT EXISTS event_creation_observed ON events (observed) WHERE kind='detected' AND detail='process_creation'",
		`CREATE TABLE IF NOT EXISTS idle_windows (
			run TEXT NOT NULL, started INTEGER NOT NULL, ended INTEGER NOT NULL,
			PRIMARY KEY (run, started)
		) WITHOUT ROWID`,
		"CREATE INDEX IF NOT EXISTS idle_windows_end ON idle_windows(ended)",
		`CREATE TABLE IF NOT EXISTS idle_reviews (
			run TEXT NOT NULL, started INTEGER NOT NULL, app TEXT NOT NULL,
			choice TEXT NOT NULL CHECK (choice IN ('keep', 'exclude')),
			PRIMARY KEY (run, started, app)
		) WITHOUT ROWID`,
	} {
		if err := db.exec(query); err != nil {
			db.close()
			return nil, err
		}
	}
	return db, nil
}

func (db *database) close() {
	if db.handle != 0 {
		sqlClose.Call(db.handle)
	}
}

func (db *database) failure(action string, code uintptr) error {
	if db.handle == 0 {
		return fmt.Errorf("%s: SQLite %d", action, int32(code))
	}
	message, _, _ := sqlError.Call(db.handle)
	return fmt.Errorf("%s: SQLite %d (%s)", action, int32(code), sqliteString(message, -1))
}

// SQLite retains ownership of the source. Copy it before the statement advances.
func sqliteString(address uintptr, length int) string {
	if address == 0 {
		return ""
	}
	if length < 0 {
		size, _, _ := stringSize.Call(address)
		length = int(size)
	}
	if length == 0 {
		return ""
	}
	result := make([]byte, length)
	copyMemory.Call(uintptr(unsafe.Pointer(&result[0])), address, uintptr(length))
	return string(result)
}

func (db *database) prepare(query string) (*statement, error) {
	bytes, err := syscall.BytePtrFromString(query)
	if err != nil {
		return nil, err
	}
	stmt := &statement{db: db}
	result, _, _ := sqlPrepare.Call(db.handle, uintptr(unsafe.Pointer(bytes)), ^uintptr(0), uintptr(unsafe.Pointer(&stmt.handle)), 0)
	runtime.KeepAlive(bytes)
	if result != sqliteOK {
		return nil, db.failure("准备 SQL", result)
	}
	return stmt, nil
}

func (s *statement) close() { sqlFinal.Call(s.handle) }

func (s *statement) bind(args ...any) error {
	for i, value := range args {
		position := uintptr(i + 1)
		var result uintptr
		switch value := value.(type) {
		case string:
			bytes, err := syscall.BytePtrFromString(value)
			if err != nil {
				return err
			}
			// SQLITE_TRANSIENT asks SQLite to copy the string during this call.
			result, _, _ = sqlText.Call(s.handle, position, uintptr(unsafe.Pointer(bytes)), uintptr(len(value)), ^uintptr(0))
			runtime.KeepAlive(bytes)
		case int64:
			result, _, _ = sqlNumber.Call(s.handle, position, uintptr(value))
		default:
			return fmt.Errorf("不支持的 SQLite 参数 %T", value)
		}
		if result != sqliteOK {
			return s.db.failure("绑定 SQL 参数", result)
		}
	}
	return nil
}

func (s *statement) next() (bool, error) {
	result, _, _ := sqlStep.Call(s.handle)
	switch result {
	case sqliteRow:
		return true, nil
	case sqliteDone:
		return false, nil
	default:
		return false, s.db.failure("执行 SQL", result)
	}
}

func (s *statement) text(index int) string {
	pointer, _, _ := sqlColText.Call(s.handle, uintptr(index))
	size, _, _ := sqlColSize.Call(s.handle, uintptr(index))
	return sqliteString(pointer, int(size))
}

func (s *statement) number(index int) int64 {
	result, _, _ := sqlColInt.Call(s.handle, uintptr(index))
	return int64(result)
}

func (s *statement) insert(args ...any) error {
	defer sqlReset.Call(s.handle)
	if err := s.bind(args...); err != nil {
		return err
	}
	_, err := s.next()
	return err
}

func (db *database) exec(query string, args ...any) error {
	stmt, err := db.prepare(query)
	if err != nil {
		return err
	}
	defer stmt.close()
	if err := stmt.bind(args...); err != nil {
		return err
	}
	for {
		more, err := stmt.next()
		if !more || err != nil {
			return err
		}
	}
}

func (db *database) transaction(change func() error) (err error) {
	if err = db.exec("BEGIN IMMEDIATE"); err != nil {
		return err
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, db.exec("ROLLBACK"))
		}
	}()
	if err = change(); err != nil {
		return err
	}
	return db.exec("COMMIT")
}

func (db *database) startRun(run string, now time.Time) error {
	return db.transaction(func() error {
		if err := db.exec(`INSERT INTO events
			SELECT id, heartbeat, heartbeat, '', '', 'recording_interrupted', ''
			FROM runs WHERE ended IS NULL`); err != nil {
			return err
		}
		if err := db.exec("UPDATE runs SET ended=heartbeat WHERE ended IS NULL"); err != nil {
			return err
		}
		return db.exec("INSERT INTO runs (id, started, heartbeat) VALUES (?, ?, ?)", run, now.UnixNano(), now.UnixNano())
	})
}

func (db *database) save(run string, r *recorder, end bool) error {
	if err := db.transaction(func() error {
		return db.writeBatch(run, r, end)
	}); err != nil {
		return err
	}
	r.spans = r.spans[:0]
	r.events = r.events[:0]
	r.idle = r.idle[:0]
	return nil
}

func (db *database) writeBatch(run string, r *recorder, end bool) error {
	spans, err := db.prepare(`INSERT INTO spans VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT (run, app, started) DO UPDATE SET ended=excluded.ended`)
	if err != nil {
		return err
	}
	defer spans.close()
	for _, item := range r.spans {
		if err = spans.insert(run, item.app.key, item.app.name, item.kind, item.start.UnixNano(), item.end.UnixNano()); err != nil {
			return err
		}
	}
	events, err := db.prepare("INSERT INTO events VALUES (?, ?, ?, ?, ?, ?, ?)")
	if err != nil {
		return err
	}
	defer events.close()
	for _, item := range r.events {
		if err = events.insert(run, item.at.UnixNano(), item.observed.UnixNano(), item.app.key, item.app.name, item.kind, item.detail); err != nil {
			return err
		}
	}
	if len(r.idle) > 0 {
		idle, err := db.prepare(`INSERT INTO idle_windows VALUES (?, ?, ?)
			ON CONFLICT (run, started) DO UPDATE SET ended=excluded.ended`)
		if err != nil {
			return err
		}
		defer idle.close()
		for _, item := range r.idle {
			if err := idle.insert(run, item.from.UnixNano(), item.to.UnixNano()); err != nil {
				return err
			}
		}
	}
	stamp := r.last.UnixNano()
	if end {
		return db.exec("UPDATE runs SET heartbeat=?, ended=? WHERE id=?", stamp, stamp, run)
	}
	return db.exec("UPDATE runs SET heartbeat=? WHERE id=?", stamp, run)
}

func (db *database) idleWindowsIn(period timeRange) ([]idleWindow, error) {
	check, err := db.prepare("SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name IN ('idle_windows','idle_reviews')")
	if err != nil {
		return nil, err
	}
	found, err := check.next()
	available := found && check.number(0) == 2
	check.close()
	if err != nil || !available {
		return nil, err
	}
	stmt, err := db.prepare(`SELECT w.run, w.started, w.ended, COALESCE(d.app,''), COALESCE(d.choice,'')
		FROM idle_windows w LEFT JOIN idle_reviews d ON d.run=w.run AND d.started=w.started
		WHERE w.ended > ? AND w.started < ? ORDER BY w.started,w.run,d.app`)
	if err != nil {
		return nil, err
	}
	defer stmt.close()
	if err := stmt.bind(period.from.UnixNano(), period.to.UnixNano()); err != nil {
		return nil, err
	}
	var windows []idleWindow
	for {
		found, err := stmt.next()
		if err != nil || !found {
			return windows, err
		}
		run, start, end := stmt.text(0), stmt.number(1), stmt.number(2)
		last := len(windows) - 1
		if last < 0 || windows[last].run != run || windows[last].from.UnixNano() != start {
			windows = append(windows, idleWindow{timeRange{time.Unix(0, start), time.Unix(0, end)}, run, make(map[string]idleChoice)})
			last++
		}
		if app := stmt.text(3); app != "" {
			windows[last].choices[app] = idleChoice(stmt.text(4))
		}
	}
}

func (db *database) reviewIdle(command idleReviewCommand) error {
	key := command.key
	if command.choice == idlePending {
		return db.exec("DELETE FROM idle_reviews WHERE run=? AND started=? AND app=?", key.run, key.started, key.app)
	}
	return db.exec(`INSERT INTO idle_reviews (run, started, app, choice)
		SELECT ?, ?, ?, ? WHERE EXISTS(SELECT 1 FROM idle_windows WHERE run=? AND started=?)
		ON CONFLICT (run, started, app) DO UPDATE SET choice=excluded.choice`,
		key.run, key.started, key.app, string(command.choice), key.run, key.started)
}

func (db *database) spansIn(start, end time.Time, filter string) ([]span, error) {
	stmt, err := db.prepare(`SELECT app, name, kind, MAX(started, ?), MIN(ended, ?)
		FROM spans WHERE ended > ? AND started < ? ORDER BY started, app`)
	if err != nil {
		return nil, err
	}
	defer stmt.close()
	if err := stmt.bind(start.UnixNano(), end.UnixNano(), start.UnixNano(), end.UnixNano()); err != nil {
		return nil, err
	}
	var result []span
	for {
		more, err := stmt.next()
		if !more || err != nil {
			return result, err
		}
		app, name := stmt.text(0), stmt.text(1)
		if matchingApp(app, name, filter) {
			result = append(result, span{application{key: app, name: name}, stmt.text(2),
				time.Unix(0, stmt.number(3)), time.Unix(0, stmt.number(4))})
		}
	}
}

func (db *database) eventsIn(start, end time.Time, filter string) ([]event, error) {
	stmt, err := db.prepare(`SELECT occurred, observed, app, name, kind, detail
		FROM events WHERE observed >= ? AND observed < ? ORDER BY observed, rowid`)
	if err != nil {
		return nil, err
	}
	defer stmt.close()
	if err := stmt.bind(start.UnixNano(), end.UnixNano()); err != nil {
		return nil, err
	}
	var result []event
	for {
		more, err := stmt.next()
		if !more || err != nil {
			return result, err
		}
		app, name := stmt.text(2), stmt.text(3)
		if app == "" || matchingApp(app, name, filter) {
			result = append(result, event{time.Unix(0, stmt.number(0)), time.Unix(0, stmt.number(1)),
				application{key: app, name: name}, stmt.text(4), stmt.text(5)})
		}
	}
}

func (db *database) coverageIn(window timeRange) (observed, unavailable []timeRange, err error) {
	stmt, err := db.prepare(`SELECT r.id, r.started, COALESCE(r.ended, r.heartbeat), COALESCE(e.kind,''), e.observed
		FROM runs r LEFT JOIN events e ON e.run=r.id AND e.observed < ?
			 AND e.kind IN ('sleep','wake','clock_gap','recording_resumed','user_paused','user_resumed')
		WHERE r.started < ? AND COALESCE(r.ended,r.heartbeat) > ?
		ORDER BY r.started,r.id,e.observed,e.rowid`)
	if err != nil {
		return nil, nil, err
	}
	defer stmt.close()
	if err := stmt.bind(window.to.UnixNano(), window.to.UnixNano(), window.from.UnixNano()); err != nil {
		return nil, nil, err
	}
	var id string
	var run timeRange
	var opened time.Time
	var closed time.Time
	appendUntil := func(at time.Time) {
		if opened.IsZero() {
			return
		}
		clipped := window.intersection(run).intersection(timeRange{opened, at})
		if clipped.to.After(clipped.from) {
			observed = append(observed, clipped)
		}
		opened = time.Time{}
	}
	appendClosedUntil := func(at time.Time) {
		if closed.IsZero() {
			return
		}
		clipped := window.intersection(run).intersection(timeRange{closed, at})
		if clipped.to.After(clipped.from) {
			unavailable = append(unavailable, clipped)
		}
		closed = time.Time{}
	}
	for {
		found, err := stmt.next()
		if err != nil {
			return nil, nil, err
		}
		if !found {
			appendUntil(run.to)
			appendClosedUntil(run.to)
			return observed, unavailable, nil
		}
		if next := stmt.text(0); next != id {
			appendUntil(run.to)
			appendClosedUntil(run.to)
			id = next
			run = timeRange{time.Unix(0, stmt.number(1)), time.Unix(0, stmt.number(2))}
			opened = run.from
		}
		at := time.Unix(0, stmt.number(4))
		switch stmt.text(3) {
		case "sleep", "clock_gap", "user_paused":
			appendUntil(at)
			if closed.IsZero() {
				closed = at
			}
		case "wake", "recording_resumed", "user_resumed":
			if opened.IsZero() {
				appendClosedUntil(at)
				opened = at
			}
		}
	}
}
