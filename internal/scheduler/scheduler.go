// Package scheduler runs recurring device tasks (for example a
// periodic log collection or health command) on an interval. Tasks
// persist as JSON in the state directory; execution always goes
// through the controller, so authorization and audit rules apply to
// scheduled work exactly as they do to interactive work.
package scheduler

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"time"
)

// Task is one scheduled job.
type Task struct {
	ID         string    `json:"id"`
	DeviceID   string    `json:"device_id"`
	Argv       []string  `json:"argv"`
	EverySecs  int       `json:"every_secs"`
	Enabled    bool      `json:"enabled"`
	LastRun    time.Time `json:"last_run,omitempty"`
	RunCount   int       `json:"run_count"`
}

// Due reports whether the task should run at `now`.
func (t *Task) Due(now time.Time) bool {
	if !t.Enabled || t.EverySecs <= 0 {
		return false
	}
	if t.LastRun.IsZero() {
		return true
	}
	return now.Sub(t.LastRun) >= time.Duration(t.EverySecs)*time.Second
}

// Store persists tasks to a JSON file.
type Store struct {
	Path  string
	Tasks []*Task
}

// Load reads the task file, returning an empty store when absent.
func Load(path string) (*Store, error) {
	s := &Store{Path: path}
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(data, &s.Tasks); err != nil {
		return nil, fmt.Errorf("task file %s is corrupt: %w", path, err)
	}
	return s, nil
}

// Save writes the tasks back to disk.
func (s *Store) Save() error {
	if dir := filepath.Dir(s.Path); dir != "" {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return err
		}
	}
	data, err := json.MarshalIndent(s.Tasks, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(s.Path, data, 0o600)
}

// Add inserts or replaces a task by ID.
func (s *Store) Add(t *Task) {
	for i, existing := range s.Tasks {
		if existing.ID == t.ID {
			s.Tasks[i] = t
			return
		}
	}
	s.Tasks = append(s.Tasks, t)
}

// Remove deletes a task by ID.
func (s *Store) Remove(id string) bool {
	for i, t := range s.Tasks {
		if t.ID == id {
			s.Tasks = append(s.Tasks[:i], s.Tasks[i+1:]...)
			return true
		}
	}
	return false
}

// List returns tasks sorted by ID.
func (s *Store) List() []*Task {
	out := make([]*Task, len(s.Tasks))
	copy(out, s.Tasks)
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// Runner executes due tasks through an ExecFunc (the controller).
type Runner struct {
	Store *Store
	Exec  func(deviceID string, argv ...string) (string, error)
}

// RunDue executes every due task once and persists run stamps.
func (r *Runner) RunDue(now time.Time) (ran []string, errs map[string]error) {
	errs = make(map[string]error)
	for _, t := range r.Store.Tasks {
		if !t.Due(now) {
			continue
		}
		_, err := r.Exec(t.DeviceID, t.Argv...)
		if err != nil {
			errs[t.ID] = err
			continue
		}
		t.LastRun = now
		t.RunCount++
		ran = append(ran, t.ID)
	}
	_ = r.Store.Save()
	return ran, errs
}

// Run loops forever, checking for due tasks every few seconds. It is
// the daemon mode behind `androlink scheduler run`.
func (r *Runner) Run(stop <-chan struct{}) {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-stop:
			return
		case now := <-ticker.C:
			r.RunDue(now)
		}
	}
}
