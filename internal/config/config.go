// Package config loads AndroLink's JSON configuration: state
// locations, the command allowlist and SSH targets.
package config

import (
	"encoding/json"
	"os"
	"path/filepath"

	"github.com/z3nGENZ/androlink/internal/ssh"
)

// Config is the on-disk configuration format.
type Config struct {
	StateDir        string       `json:"state_dir"`
	AllowExec       bool         `json:"allow_exec"`
	AllowedCommands []string     `json:"allowed_commands"`
	SSHTargets      []ssh.Target `json:"ssh_targets"`
}

// Default returns the built-in configuration (~/.androlink).
func Default() *Config {
	home, _ := os.UserHomeDir()
	return &Config{StateDir: filepath.Join(home, ".androlink")}
}

// Load reads a config file; a missing file yields the defaults.
func Load(path string) (*Config, error) {
	cfg := Default()
	if path == "" {
		home, _ := os.UserHomeDir()
		path = filepath.Join(home, ".androlink", "config.json")
	}
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return cfg, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(data, cfg); err != nil {
		return nil, err
	}
	if cfg.StateDir == "" {
		cfg.StateDir = Default().StateDir
	}
	return cfg, nil
}

// AuditPath is the SQLite audit database location.
func (c *Config) AuditPath() string { return filepath.Join(c.StateDir, "audit.db") }

// TasksPath is the scheduler's task file.
func (c *Config) TasksPath() string { return filepath.Join(c.StateDir, "tasks.json") }
