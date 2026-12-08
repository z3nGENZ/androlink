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
	// Note: controller gets a nil audit logger, exactly like production,
	// so web reads never write audit events.
	ctrl := controller.New(nil, &fakeTransport{})
	xfer := &transfer.Engine{Resolve: ctrl.Resolve, Log: func(_, _, _, _ string) {}}
	srv := newServer(ctrl, xfer, log, "admin", "test-password")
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

func TestReadOnlyMethodsRejected(t *testing.T) {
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

// TestNoMutatingRoutesExist: none of the mutating CLI actions may be
// reachable over HTTP, whatever the method.
func TestNoMutatingRoutesExist(t *testing.T) {
	ts := newTestServer(t)
	defer ts.Close()
	paths := []string{
		"/api/exec", "/api/connect", "/api/disconnect", "/api/pair",
		"/api/files/push", "/api/files/pull", "/api/logs/collect",
		"/api/tasks", "/api/tasks/run-due",
	}
	for _, p := range paths {
		for _, method := range []string{http.MethodGet, http.MethodPost} {
			resp := getAuthed(t, ts, method, p)
			resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				t.Errorf("%s %s: got 200, mutating route must not exist", method, p)
			}
		}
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

func TestFilesListIsReadOnlyView(t *testing.T) {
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
