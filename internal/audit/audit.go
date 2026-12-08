// Package audit writes structured audit logs for every action
// AndroLink performs. The primary store is SQLite (per the project
// technology spec); if the database cannot be opened, the logger
// falls back to an append-only JSONL file so actions are never lost.
package audit

import (
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"time"

	_ "github.com/mattn/go-sqlite3"
)

// Event is one auditable action.
type Event struct {
	Time   time.Time `json:"time"`
	Device string    `json:"device"`
	Action string    `json:"action"`
	Detail string    `json:"detail"`
	Result string    `json:"result"` // ok / error / denied
}

// Logger is the audit sink used by the controller.
type Logger interface {
	Log(device, action, detail, result string) error
	Recent(limit int) ([]Event, error)
	Close() error
}

type sqliteLogger struct {
	db *sql.DB
}

func (l *sqliteLogger) Log(device, action, detail, result string) error {
	_, err := l.db.Exec(
		"INSERT INTO events(ts, device, action, detail, result) VALUES(?,?,?,?,?)",
		time.Now().UTC().Format(time.RFC3339), device, action, detail, result)
	return err
}

func (l *sqliteLogger) Recent(limit int) ([]Event, error) {
	rows, err := l.db.Query(
		"SELECT ts, device, action, detail, result FROM events ORDER BY id DESC LIMIT ?", limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var events []Event
	for rows.Next() {
		var e Event
		var ts string
		if err := rows.Scan(&ts, &e.Device, &e.Action, &e.Detail, &e.Result); err != nil {
			return nil, err
		}
		e.Time, _ = time.Parse(time.RFC3339, ts)
		events = append(events, e)
	}
	return events, rows.Err()
}

func (l *sqliteLogger) Close() error { return l.db.Close() }

type jsonlLogger struct {
	mu   sync.Mutex
	path string
}

func (l *jsonlLogger) Log(device, action, detail, result string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	f, err := os.OpenFile(l.path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	e := Event{Time: time.Now().UTC(), Device: device, Action: action, Detail: detail, Result: result}
	return json.NewEncoder(f).Encode(e)
}

func (l *jsonlLogger) Recent(limit int) ([]Event, error) {
	data, err := os.ReadFile(l.path)
	if err != nil {
		return nil, err
	}
	var all []Event
	for _, line := range splitLines(string(data)) {
		if line == "" {
			continue
		}
		var e Event
		if json.Unmarshal([]byte(line), &e) == nil {
			all = append(all, e)
		}
	}
	if len(all) > limit {
		all = all[len(all)-limit:]
	}
	// newest first
	for i, j := 0, len(all)-1; i < j; i, j = i+1, j-1 {
		all[i], all[j] = all[j], all[i]
	}
	return all, nil
}

func (l *jsonlLogger) Close() error { return nil }

func splitLines(s string) []string {
	var lines []string
	start := 0
	for i := 0; i < len(s); i++ {
		if s[i] == '\n' {
			lines = append(lines, s[start:i])
			start = i + 1
		}
	}
	if start < len(s) {
		lines = append(lines, s[start:])
	}
	return lines
}

// Open returns a SQLite-backed logger at dbPath, creating the state
// directory as needed, or a JSONL fallback if SQLite is unavailable.
func Open(dbPath string) (Logger, error) {
	if dir := filepath.Dir(dbPath); dir != "" {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, err
		}
	}
	db, err := sql.Open("sqlite3", dbPath)
	if err == nil {
		_, err = db.Exec(`CREATE TABLE IF NOT EXISTS events(
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			ts TEXT NOT NULL, device TEXT, action TEXT, detail TEXT, result TEXT)`)
	}
	if err != nil {
		if db != nil {
			db.Close()
		}
		return &jsonlLogger{path: dbPath + ".jsonl"}, nil
	}
	return &sqliteLogger{db: db}, nil
}
