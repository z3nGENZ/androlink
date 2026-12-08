package main

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/z3nGENZ/androlink/internal/audit"
	"github.com/z3nGENZ/androlink/internal/controller"
	"github.com/z3nGENZ/androlink/internal/scheduler"
	"github.com/z3nGENZ/androlink/internal/transfer"
	"github.com/z3nGENZ/androlink/internal/transport"
)

type fakeTransport struct{}

func (f *fakeTransport) Name() string { return "fake" }
func (f *fakeTransport) Discover() ([]transport.Device, error) {
	return []transport.Device{{ID: "dev1", Transport: "fake", Model: "FakePhone", State: transport.StateOnline, Via: "usb"}}, nil
}
func (f *fakeTransport) Connect(id string) error    { return nil }
func (f *fakeTransport) Disconnect(id string) error { return nil }
func (f *fakeTransport) Info(id string) (*transport.Info, error) {
	return &transport.Info{Serial: id, Model: "FakePhone", BatteryLevel: 77}, nil
}
func (f *fakeTransport) Exec(id string, argv ...string) (string, error) { return "ok", nil }
func (f *fakeTransport) ListFiles(id, path string) ([]transport.FileEntry, error) {
	return []transport.FileEntry{{Name: "a.txt", Size: 3}}, nil
}
func (f *fakeTransport) Push(id, l, r string) error { return nil }
func (f *fakeTransport) Pull(id, r, l string) error { return nil }
func (f *fakeTransport) Logs(id string) (string, error) {
	return "log line", nil
}
func (f *fakeTransport) Healthy(id string) bool { return true }

func newTestServer(t *testing.T) *httptest.Server {
	t.Helper()
	log, err := audit.Open(filepath.Join(t.TempDir(), "audit.db"))
	if err != nil {
		t.Fatalf("audit open: %v", err)
	}
	_ = log.Log("dev1", "exec", "getprop x", "ok")
	t.Cleanup(func() { log.Close() })
	// Note: controller gets a nil audit logger in tests, so test
	// traffic never writes audit events (production wires the real
	// logger; see main()).
	ctrl := controller.New(nil, &fakeTransport{})
	ctrl.AllowExec = true
	xfer := &transfer.Engine{Resolve: ctrl.Resolve, Log: func(_, _, _, _ string) {}}
	srv := newServer(ctrl, xfer, log, "admin", "test-password")
	store, err := scheduler.Load(filepath.Join(t.TempDir(), "tasks.json"))
	if err != nil {
		t.Fatalf("scheduler load: %v", err)
	}
	srv.tasks = store
	srv.tasksPath = store.Path
	srv.stateDir = t.TempDir()
	return httptest.NewServer(srv.routes())
}

func basicAuth(user, pass string) string {
	return "Basic " + base64.StdEncoding.EncodeToString([]byte(user+":"+pass))
}

func TestAuthRequired(t *testing.T) {
	ts := newTestServer(t)
	defer ts.Close()

	for _, tc := range []struct {
		name string
		auth string
		want int
	}{
		{"no credentials", "", http.StatusUnauthorized},
		{"wrong password", basicAuth("admin", "nope"), http.StatusUnauthorized},
		{"wrong user", basicAuth("root", "test-password"), http.StatusUnauthorized},
		{"correct", basicAuth("admin", "test-password"), http.StatusOK},
	} {
		req, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/devices", nil)
		if tc.auth != "" {
			req.Header.Set("Authorization", tc.auth)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		resp.Body.Close()
		if resp.StatusCode != tc.want {
			t.Errorf("%s: got %d, want %d", tc.name, resp.StatusCode, tc.want)
		}
	}
}

func getAuthed(t *testing.T, ts *httptest.Server, method, path string) *http.Response {
	t.Helper()
	req, _ := http.NewRequest(method, ts.URL+path, nil)
	req.Header.Set("Authorization", basicAuth("admin", "test-password"))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

// TestReadRoutesRejectPost: read routes stay GET-only even though
// the console is now full-control; actions live on their own POST
// routes.
func TestReadRoutesRejectPost(t *testing.T) {
	ts := newTestServer(t)
	defer ts.Close()
	for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodDelete, http.MethodPatch} {
		resp := getAuthed(t, ts, method, "/api/devices")
		resp.Body.Close()
		if resp.StatusCode != http.StatusMethodNotAllowed {
			t.Errorf("%s /api/devices: got %d, want 405", method, resp.StatusCode)
		}
	}
}

func postAuthed(t *testing.T, ts *httptest.Server, path, body string) *http.Response {
	t.Helper()
	req, _ := http.NewRequest(http.MethodPost, ts.URL+path, strings.NewReader(body))
	req.Header.Set("Authorization", basicAuth("admin", "test-password"))
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

// TestExecAction: POST /api/exec runs a command through the
// controller (AllowExec is enabled in newTestServer, like production)
// and returns the output.
func TestExecAction(t *testing.T) {
	ts := newTestServer(t)
	defer ts.Close()

	resp := postAuthed(t, ts, "/api/exec", `{"device":"dev1","argv":["echo","hi"]}`)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("exec argv: got %d, want 200", resp.StatusCode)
	}
	var body struct {
		Device string `json:"device"`
		Output string `json:"output"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if body.Device != "dev1" || body.Output != "ok" {
		t.Fatalf("exec argv: %+v", body)
	}

	// The free-form command form is split into argv.
	resp2 := postAuthed(t, ts, "/api/exec", `{"device":"dev1","command":"echo hi"}`)
	defer resp2.Body.Close()
	if resp2.StatusCode != http.StatusOK {
		t.Fatalf("exec command: got %d, want 200", resp2.StatusCode)
	}

	// GET on an action route is rejected.
	resp3 := getAuthed(t, ts, http.MethodGet, "/api/exec")
	defer resp3.Body.Close()
	if resp3.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("GET /api/exec: got %d, want 405", resp3.StatusCode)
	}
}

// TestExecRequiresAuth: actions sit behind the same Basic Auth as
// reads.
func TestExecRequiresAuth(t *testing.T) {
	ts := newTestServer(t)
	defer ts.Close()
	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/exec", strings.NewReader(`{"device":"dev1","argv":["echo"]}`))
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("exec without auth: got %d, want 401", resp.StatusCode)
	}
}

// TestConnectAction: POST /api/connect reaches the controller.
func TestConnectAction(t *testing.T) {
	ts := newTestServer(t)
	defer ts.Close()
	resp := postAuthed(t, ts, "/api/connect", `{"address":"dev1"}`)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("connect: got %d, want 200", resp.StatusCode)
	}
}

// TestTasksRoundtrip: add → list → run-due → remove, all over HTTP,
// against a real scheduler store in a temp dir.
func TestTasksRoundtrip(t *testing.T) {
	ts := newTestServer(t)
	defer ts.Close()

	resp := postAuthed(t, ts, "/api/tasks", `{"device":"dev1","command":"echo hi","every_secs":60}`)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("tasks add: got %d, want 200", resp.StatusCode)
	}
	var task scheduler.Task
	if err := json.NewDecoder(resp.Body).Decode(&task); err != nil {
		t.Fatal(err)
	}
	if task.ID == "" || task.DeviceID != "dev1" || !task.Enabled {
		t.Fatalf("tasks add: %+v", task)
	}
	if len(task.Argv) != 2 || task.Argv[0] != "echo" || task.Argv[1] != "hi" {
		t.Fatalf("tasks add argv: %+v", task.Argv)
	}

	resp2 := getAuthed(t, ts, http.MethodGet, "/api/tasks")
	defer resp2.Body.Close()
	var listBody struct {
		Tasks []*scheduler.Task `json:"tasks"`
	}
	if err := json.NewDecoder(resp2.Body).Decode(&listBody); err != nil {
		t.Fatal(err)
	}
	if len(listBody.Tasks) != 1 || listBody.Tasks[0].ID != task.ID {
		t.Fatalf("tasks list: %+v", listBody.Tasks)
	}

	// A fresh task is due immediately; run-due executes it via the
	// fake transport and reports it as ran.
	resp3 := postAuthed(t, ts, "/api/tasks/run-due", `{}`)
	defer resp3.Body.Close()
	if resp3.StatusCode != http.StatusOK {
		t.Fatalf("tasks run-due: got %d, want 200", resp3.StatusCode)
	}
	var runBody struct {
		Ran    []string          `json:"ran"`
		Errors map[string]string `json:"errors"`
	}
	if err := json.NewDecoder(resp3.Body).Decode(&runBody); err != nil {
		t.Fatal(err)
	}
	if len(runBody.Ran) != 1 || runBody.Ran[0] != task.ID {
		t.Fatalf("tasks run-due: %+v", runBody)
	}

	resp4 := postAuthed(t, ts, "/api/tasks/remove", `{"id":"`+task.ID+`"}`)
	defer resp4.Body.Close()
	if resp4.StatusCode != http.StatusOK {
		t.Fatalf("tasks remove: got %d, want 200", resp4.StatusCode)
	}

	resp5 := getAuthed(t, ts, http.MethodGet, "/api/tasks")
	defer resp5.Body.Close()
	var emptyBody struct {
		Tasks []*scheduler.Task `json:"tasks"`
	}
	if err := json.NewDecoder(resp5.Body).Decode(&emptyBody); err != nil {
		t.Fatal(err)
	}
	if len(emptyBody.Tasks) != 0 {
		t.Fatalf("tasks after remove: %+v", emptyBody.Tasks)
	}
}

func TestDevicesEndpoint(t *testing.T) {
	ts := newTestServer(t)
	defer ts.Close()
	resp := getAuthed(t, ts, http.MethodGet, "/api/devices")
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("devices: got %d", resp.StatusCode)
	}
	var body struct {
		Devices []transport.Device `json:"devices"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if len(body.Devices) != 1 || body.Devices[0].ID != "dev1" {
		t.Fatalf("devices: %+v", body.Devices)
	}
}

func TestInfoAndHealthEndpoints(t *testing.T) {
	ts := newTestServer(t)
	defer ts.Close()

	resp := getAuthed(t, ts, http.MethodGet, "/api/devices/dev1/info")
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("info: got %d", resp.StatusCode)
	}
	var info transport.Info
	if err := json.NewDecoder(resp.Body).Decode(&info); err != nil {
		t.Fatal(err)
	}
	if info.Model != "FakePhone" || info.BatteryLevel != 77 {
		t.Fatalf("info: %+v", info)
	}

	resp2 := getAuthed(t, ts, http.MethodGet, "/api/devices/dev1/health")
	defer resp2.Body.Close()
	var health struct {
		Device  string `json:"device"`
		Healthy bool   `json:"healthy"`
	}
	if err := json.NewDecoder(resp2.Body).Decode(&health); err != nil {
		t.Fatal(err)
	}
	if !health.Healthy || health.Device != "dev1" {
		t.Fatalf("health: %+v", health)
	}

	resp3 := getAuthed(t, ts, http.MethodGet, "/api/devices/nope/info")
	defer resp3.Body.Close()
	if resp3.StatusCode != http.StatusNotFound {
		t.Fatalf("unknown device info: got %d, want 404", resp3.StatusCode)
	}
}

func TestFilesListEndpoint(t *testing.T) {
	ts := newTestServer(t)
	defer ts.Close()
	resp := getAuthed(t, ts, http.MethodGet, "/api/files?device=dev1&path=/sdcard")
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("files: got %d", resp.StatusCode)
	}
	var body struct {
		Entries []transport.FileEntry `json:"entries"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if len(body.Entries) != 1 || body.Entries[0].Name != "a.txt" {
		t.Fatalf("files: %+v", body.Entries)
	}
	// Missing device param is a client error, not a listing.
	resp2 := getAuthed(t, ts, http.MethodGet, "/api/files")
	defer resp2.Body.Close()
	if resp2.StatusCode != http.StatusBadRequest {
		t.Fatalf("files without device: got %d, want 400", resp2.StatusCode)
	}
}

func TestAuditEndpoint(t *testing.T) {
	ts := newTestServer(t)
	defer ts.Close()
	resp := getAuthed(t, ts, http.MethodGet, "/api/audit?limit=10")
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("audit: got %d", resp.StatusCode)
	}
	var body struct {
		Events []audit.Event `json:"events"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if len(body.Events) != 1 || body.Events[0].Action != "exec" {
		t.Fatalf("audit: %+v", body.Events)
	}
}

// TestWebReadsDoNotWriteAudit: polling the dashboard must not add
// discover/info events to the audit trail.
func TestWebReadsDoNotWriteAudit(t *testing.T) {
	ts := newTestServer(t)
	defer ts.Close()
	for _, p := range []string{"/api/devices", "/api/devices/dev1/info", "/api/health", "/api/files?device=dev1&path=/sdcard"} {
		resp := getAuthed(t, ts, http.MethodGet, p)
		resp.Body.Close()
	}
	resp := getAuthed(t, ts, http.MethodGet, "/api/audit?limit=10")
	defer resp.Body.Close()
	var body struct {
		Events []audit.Event `json:"events"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	// Only the one event seeded in newTestServer may exist.
	if len(body.Events) != 1 {
		t.Fatalf("web reads wrote audit events: %+v", body.Events)
	}
}

func TestDashboardServesHTML(t *testing.T) {
	ts := newTestServer(t)
	defer ts.Close()
	resp := getAuthed(t, ts, http.MethodGet, "/")
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("index: got %d", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
		t.Fatalf("index content-type: %s", ct)
	}
}

func TestReadPasswordFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "pass")
	if err := os.WriteFile(path, []byte("s3cret\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := readPasswordFile(path)
	if err != nil || got != "s3cret" {
		t.Fatalf("readPasswordFile: got %q err %v", got, err)
	}
	if _, err := readPasswordFile(filepath.Join(dir, "missing")); err == nil {
		t.Fatal("missing auth file must error")
	}
}
