// Command androlink-web is the AndroLink FULL-CONTROL web console.
//
// It serves a dashboard and a JSON API over the same operations the
// CLI performs: device discovery, info/health, file list/push/pull,
// command execution, wireless connect/disconnect, ADB pairing, log
// collection, and scheduled tasks.
//
//   - Reads are GET; every state-changing action is a POST route.
//   - The web server's controller is built with the REAL audit
//     logger and AllowExec enabled (the owner's explicit decision:
//     this console is the control surface, not a viewer). Every
//     action taken through the web — exec, connect, push, pull, log
//     collection, task runs — lands in the same audit log as CLI
//     actions.
//   - HTTP Basic Auth (username "admin" by default) is available on
//     every route and is recommended; the owner may disable it with
//     ANDROLINK_WEB_NO_AUTH=1. The password is read from a file
//     (default ~/.deploy-secrets/androlink-web.pass, first line only)
//     and the server refuses to start without it unless auth is
//     explicitly disabled. That file must never be committed; see
//     deploy/setup-androlink-web.sh, which generates it with mode
//     0600.
//   - The server binds 127.0.0.1:8082 by default.
package main

import (
	"crypto/subtle"
	"encoding/json"
	"flag"
	"fmt"
	"io"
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
	"github.com/z3nGENZ/androlink/internal/scheduler"
	sshtransport "github.com/z3nGENZ/androlink/internal/ssh"
	"github.com/z3nGENZ/androlink/internal/transfer"
	"github.com/z3nGENZ/androlink/internal/transport"
)

const version = "0.2.0"

// server holds the dependencies of the console.
type server struct {
	ctrl     *controller.Controller
	xfer     *transfer.Engine
	auditLog audit.Logger
	username string
	password string // Basic Auth password, from the auth file only; never logged.

	// Full-control dependencies, wired by main(). Any of them may be
	// nil in tests; handlers that need them answer 501 when unset.
	adbT      *adb.Transport
	tasks     *scheduler.Store
	tasksPath string
	stateDir  string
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

// getOnly rejects every non-GET method on read routes.
func getOnly(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET")
			writeError(w, http.StatusMethodNotAllowed, "read route: GET only")
			return
		}
		next(w, r)
	}
}

// postOnly rejects every non-POST method on action routes.
func postOnly(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", "POST")
			writeError(w, http.StatusMethodNotAllowed, "action route: POST only")
			return
		}
		next(w, r)
	}
}

// decodeJSON parses a JSON request body (capped at maxBytes) into v.
// On failure it writes a 400 response and returns false.
func decodeJSON(w http.ResponseWriter, r *http.Request, v any, maxBytes int64) bool {
	r.Body = http.MaxBytesReader(w, r.Body, maxBytes)
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body: "+err.Error())
		return false
	}
	return true
}

// argvFrom returns req argv, splitting the free-form command string
// when argv is empty.
func argvFrom(argv []string, command string) []string {
	if len(argv) > 0 {
		return argv
	}
	return strings.Fields(command)
}

// serveAttachment streams a local file back as a download.
func serveAttachment(w http.ResponseWriter, r *http.Request, path string) {
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", filepath.Base(path)))
	w.Header().Set("Content-Type", "application/octet-stream")
	http.ServeFile(w, r, path)
}

// auth wraps a handler with HTTP Basic Auth, checked before any
// other handling. Constant-time comparison on both fields. An empty
// password (ANDROLINK_WEB_NO_AUTH=1) disables the check entirely.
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
	// Reads (GET only).
	mux.HandleFunc("/", getOnly(s.handleIndex))
	mux.HandleFunc("/api/devices", getOnly(s.handleDevices))
	mux.HandleFunc("/api/devices/{id}/info", getOnly(s.handleDeviceInfo))
	mux.HandleFunc("/api/devices/{id}/health", getOnly(s.handleDeviceHealth))
	mux.HandleFunc("/api/health", getOnly(s.handleHealth))
	mux.HandleFunc("/api/files", getOnly(s.handleFiles))
	mux.HandleFunc("/api/files/pull", getOnly(s.handleFilesPull))
	mux.HandleFunc("/api/audit", getOnly(s.handleAudit))
	mux.HandleFunc("/api/tasks", s.handleTasksDispatch)
	// Actions (POST only).
	mux.HandleFunc("/api/exec", postOnly(s.handleExec))
	mux.HandleFunc("/api/connect", postOnly(s.handleConnect))
	mux.HandleFunc("/api/disconnect", postOnly(s.handleDisconnect))
	mux.HandleFunc("/api/pair", postOnly(s.handlePair))
	mux.HandleFunc("/api/files/push", postOnly(s.handleFilesPush))
	mux.HandleFunc("/api/logs/collect", postOnly(s.handleLogsCollect))
	mux.HandleFunc("/api/tasks/remove", postOnly(s.handleTasksRemove))
	mux.HandleFunc("/api/tasks/run-due", postOnly(s.handleTasksRunDue))
	return s.auth(mux)
}

// handleTasksDispatch routes /api/tasks by method: GET lists tasks,
// POST adds one. (Both live on the same path, so neither getOnly nor
// postOnly applies directly.)
func (s *server) handleTasksDispatch(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet, http.MethodHead:
		s.handleTasksList(w, r)
	case http.MethodPost:
		s.handleTasksAdd(w, r)
	default:
		w.Header().Set("Allow", "GET, POST")
		writeError(w, http.StatusMethodNotAllowed, "tasks route: GET or POST only")
	}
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

// handleFiles lists a remote directory.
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

// --- Actions ---------------------------------------------------------------

type execRequest struct {
	Device  string   `json:"device"`
	Argv    []string `json:"argv"`
	Command string   `json:"command"`
}

// handleExec runs a command on a device (POST /api/exec). Execution
// goes through the controller, so the audit log records it.
func (s *server) handleExec(w http.ResponseWriter, r *http.Request) {
	var req execRequest
	if !decodeJSON(w, r, &req, 1<<20) {
		return
	}
	if req.Device == "" {
		writeError(w, http.StatusBadRequest, "device is required")
		return
	}
	argv := argvFrom(req.Argv, req.Command)
	if len(argv) == 0 {
		writeError(w, http.StatusBadRequest, "argv or command is required")
		return
	}
	if _, err := s.ctrl.Discover(); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	out, err := s.ctrl.Exec(req.Device, argv...)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"device": req.Device, "output": out})
}

type connectRequest struct {
	Address string `json:"address"`
}

// handleConnect connects to a (wireless) device address.
func (s *server) handleConnect(w http.ResponseWriter, r *http.Request) {
	var req connectRequest
	if !decodeJSON(w, r, &req, 1<<20) {
		return
	}
	if req.Address == "" {
		writeError(w, http.StatusBadRequest, "address is required")
		return
	}
	if _, err := s.ctrl.Discover(); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if err := s.ctrl.Connect(req.Address); err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "address": req.Address})
}

type deviceRequest struct {
	Device string `json:"device"`
}

// handleDisconnect disconnects a device.
func (s *server) handleDisconnect(w http.ResponseWriter, r *http.Request) {
	var req deviceRequest
	if !decodeJSON(w, r, &req, 1<<20) {
		return
	}
	if req.Device == "" {
		writeError(w, http.StatusBadRequest, "device is required")
		return
	}
	if _, err := s.ctrl.Discover(); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if err := s.ctrl.Disconnect(req.Device); err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "device": req.Device})
}

type pairRequest struct {
	Address string `json:"address"`
	Code    string `json:"code"`
}

// handlePair pairs with a device over wireless ADB (Android 11+).
func (s *server) handlePair(w http.ResponseWriter, r *http.Request) {
	if s.adbT == nil {
		writeError(w, http.StatusNotImplemented, "adb transport is not available in this server")
		return
	}
	var req pairRequest
	if !decodeJSON(w, r, &req, 1<<20) {
		return
	}
	if req.Address == "" || req.Code == "" {
		writeError(w, http.StatusBadRequest, "address and code are required")
		return
	}
	if err := s.adbT.Pair(req.Address, req.Code); err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "address": req.Address})
}

// handleFilesPush accepts a multipart upload and pushes it to a
// device (POST /api/files/push; form fields: device, remote, file).
func (s *server) handleFilesPush(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 32<<20)
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		writeError(w, http.StatusBadRequest, "multipart form: "+err.Error())
		return
	}
	device := r.FormValue("device")
	remote := r.FormValue("remote")
	if device == "" || remote == "" {
		writeError(w, http.StatusBadRequest, "form fields device and remote are required")
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, "form file field \"file\" is required")
		return
	}
	defer file.Close()
	dir, err := os.MkdirTemp("", "androlink-upload-")
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	defer os.RemoveAll(dir)
	tmpPath := filepath.Join(dir, filepath.Base(header.Filename))
	out, err := os.Create(tmpPath)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	_, copyErr := io.Copy(out, file)
	closeErr := out.Close()
	if copyErr != nil {
		writeError(w, http.StatusInternalServerError, copyErr.Error())
		return
	}
	if closeErr != nil {
		writeError(w, http.StatusInternalServerError, closeErr.Error())
		return
	}
	if _, err := s.ctrl.Discover(); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if err := s.xfer.Push(device, tmpPath, remote); err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "remote": remote})
}

// handleFilesPull pulls one remote file and streams it back as a
// download (GET /api/files/pull?device=ID&path=/remote/path).
func (s *server) handleFilesPull(w http.ResponseWriter, r *http.Request) {
	device := r.URL.Query().Get("device")
	remote := r.URL.Query().Get("path")
	if device == "" || remote == "" {
		writeError(w, http.StatusBadRequest, "query params ?device=DEVICE_ID and ?path=/remote/path are required")
		return
	}
	if _, err := s.ctrl.Discover(); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	dir, err := os.MkdirTemp("", "androlink-pull-")
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	defer os.RemoveAll(dir)
	local := filepath.Join(dir, filepath.Base(remote))
	if err := s.xfer.Pull(device, remote, local); err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	serveAttachment(w, r, local)
}

// handleLogsCollect collects a device's logcat dump into the state
// dir and streams the produced file back as a download.
func (s *server) handleLogsCollect(w http.ResponseWriter, r *http.Request) {
	if s.stateDir == "" {
		writeError(w, http.StatusNotImplemented, "state directory is not configured in this server")
		return
	}
	var req deviceRequest
	if !decodeJSON(w, r, &req, 1<<20) {
		return
	}
	if req.Device == "" {
		writeError(w, http.StatusBadRequest, "device is required")
		return
	}
	if _, err := s.ctrl.Discover(); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	path, err := s.xfer.CollectLogs(req.Device, filepath.Join(s.stateDir, "logs"))
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	serveAttachment(w, r, path)
}

// handleTasksList returns the scheduled tasks.
func (s *server) handleTasksList(w http.ResponseWriter, r *http.Request) {
	if s.tasks == nil {
		writeError(w, http.StatusNotImplemented, "task store is not available in this server")
		return
	}
	tasks := s.tasks.List()
	if tasks == nil {
		tasks = []*scheduler.Task{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"tasks": tasks})
}

type taskAddRequest struct {
	Device    string   `json:"device"`
	Argv      []string `json:"argv"`
	Command   string   `json:"command"`
	EverySecs int      `json:"every_secs"`
}

// handleTasksAdd creates and persists a scheduled task.
func (s *server) handleTasksAdd(w http.ResponseWriter, r *http.Request) {
	if s.tasks == nil {
		writeError(w, http.StatusNotImplemented, "task store is not available in this server")
		return
	}
	var req taskAddRequest
	if !decodeJSON(w, r, &req, 1<<20) {
		return
	}
	if req.Device == "" {
		writeError(w, http.StatusBadRequest, "device is required")
		return
	}
	argv := argvFrom(req.Argv, req.Command)
	if len(argv) == 0 {
		writeError(w, http.StatusBadRequest, "argv or command is required")
		return
	}
	if req.EverySecs <= 0 {
		writeError(w, http.StatusBadRequest, "every_secs must be positive")
		return
	}
	task := &scheduler.Task{
		ID:        fmt.Sprintf("task-%d", time.Now().UnixNano()),
		DeviceID:  req.Device,
		Argv:      argv,
		EverySecs: req.EverySecs,
		Enabled:   true,
	}
	s.tasks.Add(task)
	if err := s.tasks.Save(); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, task)
}

type taskRemoveRequest struct {
	ID string `json:"id"`
}

// handleTasksRemove deletes a scheduled task.
func (s *server) handleTasksRemove(w http.ResponseWriter, r *http.Request) {
	if s.tasks == nil {
		writeError(w, http.StatusNotImplemented, "task store is not available in this server")
		return
	}
	var req taskRemoveRequest
	if !decodeJSON(w, r, &req, 1<<20) {
		return
	}
	if req.ID == "" {
		writeError(w, http.StatusBadRequest, "id is required")
		return
	}
	if !s.tasks.Remove(req.ID) {
		writeError(w, http.StatusNotFound, fmt.Sprintf("task %q not found", req.ID))
		return
	}
	if err := s.tasks.Save(); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "id": req.ID})
}

// handleTasksRunDue runs every due task once, through the controller
// (mirrors `androlink tasks run-due` in cmd/androlink).
func (s *server) handleTasksRunDue(w http.ResponseWriter, r *http.Request) {
	if s.tasks == nil {
		writeError(w, http.StatusNotImplemented, "task store is not available in this server")
		return
	}
	if _, err := s.ctrl.Discover(); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	runner := &scheduler.Runner{Store: s.tasks, Exec: s.ctrl.Exec}
	ran, errs := runner.RunDue(time.Now())
	if ran == nil {
		ran = []string{}
	}
	errMsgs := make(map[string]string, len(errs))
	for id, err := range errs {
		errMsgs[id] = err.Error()
	}
	writeJSON(w, http.StatusOK, map[string]any{"ran": ran, "errors": errMsgs})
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
	auditLog, err := audit.Open(cfg.AuditPath())
	if err != nil {
		fmt.Fprintf(os.Stderr, "androlink-web: audit: %v\n", err)
		os.Exit(1)
	}
	defer auditLog.Close()

	// Full control: the controller gets the real audit logger, and
	// web command execution is authorized (the console IS the control
	// surface; every action is audited).
	adbT := adb.New()
	ctrl := controller.New(auditLog, adbT, sshtransport.New(cfg.SSHTargets))
	ctrl.AllowExec = true
	if len(cfg.AllowedCommands) > 0 {
		ctrl.AllowedCommands = cfg.AllowedCommands
	}
	xfer := &transfer.Engine{Resolve: ctrl.Resolve, Log: func(device, action, detail, result string) {
		_ = auditLog.Log(device, action, detail, result)
	}}

	store, err := scheduler.Load(cfg.TasksPath())
	if err != nil {
		fmt.Fprintf(os.Stderr, "androlink-web: tasks: %v\n", err)
		os.Exit(1)
	}
	if _, err := os.Stat(cfg.TasksPath()); os.IsNotExist(err) {
		if err := store.Save(); err != nil {
			fmt.Fprintf(os.Stderr, "androlink-web: tasks: %v\n", err)
			os.Exit(1)
		}
	}

	srv := newServer(ctrl, xfer, auditLog, *username, password)
	srv.adbT = adbT
	srv.tasks = store
	srv.tasksPath = cfg.TasksPath()
	srv.stateDir = cfg.StateDir
	httpServer := &http.Server{
		Addr:         *addr,
		Handler:      srv.routes(),
		ReadTimeout:  60 * time.Second,
		WriteTimeout: 180 * time.Second,
	}
	fmt.Printf("androlink-web %s (FULL CONTROL) listening on http://%s\n", version, *addr)
	fmt.Println("androlink-web: full control — exec, connect/disconnect, pairing, push/pull, log collection and tasks are exposed; every action is audit-logged.")
	if err := httpServer.ListenAndServe(); err != nil {
		fmt.Fprintf(os.Stderr, "androlink-web: %v\n", err)
		os.Exit(1)
	}
}
