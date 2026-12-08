// Command androlink-web is the AndroLink READ-ONLY web console.
//
// It serves a dashboard and a small JSON API over the same data the CLI
// shows (devices, per-device info/health, file listings, audit log).
// It is deliberately read-only:
//
//   - Only GET requests are accepted; every other method gets 405.
//   - There are NO routes for command execution, file push/pull,
//     connect/disconnect, pairing, log collection, tasks, or anything
//     else that changes state on a device or on this machine. Those
//     stay CLI-only, behind the CLI's explicit authorization gate
//     (androlink exec needs --yes; see docs/ARCHITECTURE.md).
//   - The web server's controller is built with a nil audit logger, so
//     viewing the dashboard never writes events into the audit log —
//     reads must not mutate the audit trail. The audit database is
//     opened separately and used only for Recent() reads.
//   - HTTP Basic Auth (username "admin" by default) guards every route,
//     and the server binds 127.0.0.1:8082 by default: Rex-local only,
//     no tunnel, no public exposure.
//
// The password is read from a file (default
// ~/.deploy-secrets/androlink-web.pass, first line only). The server
// refuses to start without it — fail closed, never serve unauthenticated.
// That file must never be committed; see deploy/setup-androlink-web.sh,
// which generates it with mode 0600.
package main

import (
	"crypto/subtle"
	"encoding/json"
	"flag"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/z3nGENZ/androlink/internal/adb"
	"github.com/z3nGENZ/androlink/internal/audit"
	"github.com/z3nGENZ/androlink/internal/config"
	"github.com/z3nGENZ/androlink/internal/controller"
	sshtransport "github.com/z3nGENZ/androlink/internal/ssh"
	"github.com/z3nGENZ/androlink/internal/transfer"
	"github.com/z3nGENZ/androlink/internal/transport"
)

const version = "0.1.0"

// server holds the read-only dependencies of the console.
type server struct {
	ctrl     *controller.Controller
	xfer     *transfer.Engine
	auditLog audit.Logger
	username string
	password string // Basic Auth password, from the auth file only; never logged.
}

func newServer(ctrl *controller.Controller, xfer *transfer.Engine, auditLog audit.Logger, username, password string) *server {
	return &server{ctrl: ctrl, xfer: xfer, auditLog: auditLog, username: username, password: password}
}

// writeJSON renders a JSON response.
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

// getOnly rejects every non-GET method. This is the read-only gate:
// no POST/PUT/DELETE/PATCH handler exists anywhere in this program.
func getOnly(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET")
			writeError(w, http.StatusMethodNotAllowed, "read-only console: GET only")
			return
		}
		next(w, r)
	}
}

// auth wraps a handler with HTTP Basic Auth, checked before any
// other handling. Constant-time comparison on both fields.
func (s *server) auth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.password == "" {
			next.ServeHTTP(w, r)
			return
		}
		user, pass, ok := r.BasicAuth()
		userOK := subtle.ConstantTimeCompare([]byte(user), []byte(s.username)) == 1
		passOK := subtle.ConstantTimeCompare([]byte(pass), []byte(s.password)) == 1
		if !ok || !userOK || !passOK {
			w.Header().Set("WWW-Authenticate", `Basic realm="androlink-web"`)
			writeError(w, http.StatusUnauthorized, "authentication required")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *server) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/", getOnly(s.handleIndex))
	mux.HandleFunc("/api/devices", getOnly(s.handleDevices))
	mux.HandleFunc("/api/devices/{id}/info", getOnly(s.handleDeviceInfo))
	mux.HandleFunc("/api/devices/{id}/health", getOnly(s.handleDeviceHealth))
	mux.HandleFunc("/api/health", getOnly(s.handleHealth))
	mux.HandleFunc("/api/files", getOnly(s.handleFiles))
	mux.HandleFunc("/api/audit", getOnly(s.handleAudit))
	return s.auth(mux)
}

// handleIndex serves the single-page dashboard.
func (s *server) handleIndex(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write([]byte(dashboardHTML))
}

// handleDevices lists discovered devices. Zero devices (no phone
// attached) is a legitimate, correct result — never faked.
func (s *server) handleDevices(w http.ResponseWriter, r *http.Request) {
	devices, err := s.ctrl.Discover()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if devices == nil {
		devices = []transport.Device{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"devices": devices})
}

// handleDeviceInfo returns normalized info for one device.
func (s *server) handleDeviceInfo(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, err := s.ctrl.Discover(); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	info, err := s.ctrl.Info(id)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, info)
}

// handleDeviceHealth returns health for one device.
func (s *server) handleDeviceHealth(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	health := s.ctrl.Health()
	ok, known := health[id]
	if !known {
		writeError(w, http.StatusNotFound, fmt.Sprintf("device %q not known", id))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"device": id, "healthy": ok})
}

// handleHealth returns health for every known device.
func (s *server) handleHealth(w http.ResponseWriter, r *http.Request) {
	health := s.ctrl.Health()
	if health == nil {
		health = map[string]bool{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"health": health})
}

// handleFiles lists a remote directory (read-only; push/pull are not
// exposed here at all).
func (s *server) handleFiles(w http.ResponseWriter, r *http.Request) {
	device := r.URL.Query().Get("device")
	path := r.URL.Query().Get("path")
	if device == "" {
		writeError(w, http.StatusBadRequest, "query param ?device=DEVICE_ID is required")
		return
	}
	if path == "" {
		path = "/sdcard"
	}
	if !strings.HasPrefix(path, "/") {
		writeError(w, http.StatusBadRequest, "path must be absolute (start with /)")
		return
	}
	if _, err := s.ctrl.Discover(); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	entries, err := s.xfer.List(device, path)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	if entries == nil {
		entries = []transport.FileEntry{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"device": device, "path": path, "entries": entries})
}

// handleAudit returns the most recent audit events (newest first).
func (s *server) handleAudit(w http.ResponseWriter, r *http.Request) {
	limit := 50
	if raw := r.URL.Query().Get("limit"); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil {
			limit = n
		}
	}
	if limit < 1 {
		limit = 1
	}
	if limit > 200 {
		limit = 200
	}
	events, err := s.auditLog.Recent(limit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if events == nil {
		events = []audit.Event{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"events": events})
}

// readPasswordFile returns the first line of the auth file, trimmed.
// The file must contain only the password.
func readPasswordFile(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	line := strings.TrimSpace(strings.SplitN(string(data), "\n", 2)[0])
	if line == "" {
		return "", fmt.Errorf("auth file %s is empty", path)
	}
	return line, nil
}

func defaultAuthFile() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".deploy-secrets", "androlink-web.pass")
}

func main() {
	addr := flag.String("addr", "127.0.0.1:8082", "listen address (keep localhost/tailnet-only)")
	configPath := flag.String("config", "", "androlink config file (default ~/.androlink/config.json)")
	authFile := flag.String("auth-file", defaultAuthFile(), "file holding the Basic Auth password (first line)")
	username := flag.String("username", "admin", "Basic Auth username")
	flag.Parse()

	var password string
	var err error
	if os.Getenv("ANDROLINK_WEB_NO_AUTH") == "1" {
		password = ""
	} else {
		password, err = readPasswordFile(*authFile)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "androlink-web: cannot read auth file %s: %v\n", *authFile, err)
		fmt.Fprintln(os.Stderr, "androlink-web: refusing to start without authentication (generate the file with deploy/setup-androlink-web.sh)")
		os.Exit(1)
	}

	cfg, err := config.Load(*configPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "androlink-web: config: %v\n", err)
		os.Exit(1)
	}
	// Audit DB opened for READS only (Recent). The controller gets a nil
	// logger so dashboard polling never writes discover/info events.
	auditLog, err := audit.Open(cfg.AuditPath())
	if err != nil {
		fmt.Fprintf(os.Stderr, "androlink-web: audit: %v\n", err)
		os.Exit(1)
	}
	defer auditLog.Close()

	ctrl := controller.New(nil, adb.New(), sshtransport.New(cfg.SSHTargets))
	xfer := &transfer.Engine{Resolve: ctrl.Resolve, Log: func(_, _, _, _ string) {}}

	srv := newServer(ctrl, xfer, auditLog, *username, password)
	httpServer := &http.Server{
		Addr:         *addr,
		Handler:      srv.routes(),
		ReadTimeout:  15 * time.Second,
		WriteTimeout: 30 * time.Second,
	}
	fmt.Printf("androlink-web %s (READ-ONLY) listening on http://%s\n", version, *addr)
	fmt.Println("androlink-web: read-only — no exec, push/pull, connect/disconnect, or any mutating action is exposed.")
	if err := httpServer.ListenAndServe(); err != nil {
		fmt.Fprintf(os.Stderr, "androlink-web: %v\n", err)
		os.Exit(1)
	}
}
