package tests

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/z3nGENZ/androlink/internal/audit"
	"github.com/z3nGENZ/androlink/internal/controller"
	"github.com/z3nGENZ/androlink/internal/scheduler"
	"github.com/z3nGENZ/androlink/internal/transport"
)

// fakeTransport is an in-memory transport for controller tests.
type fakeTransport struct{ execOut string }

func (f *fakeTransport) Name() string { return "fake" }
func (f *fakeTransport) Discover() ([]transport.Device, error) {
	return []transport.Device{{ID: "dev1", Transport: "fake", Model: "FakePhone", State: transport.StateOnline, Via: "usb"}}, nil
}
func (f *fakeTransport) Connect(id string) error    { return nil }
func (f *fakeTransport) Disconnect(id string) error { return nil }
func (f *fakeTransport) Info(id string) (*transport.Info, error) {
	return &transport.Info{Serial: id, Model: "FakePhone", BatteryLevel: 77}, nil
}
func (f *fakeTransport) Exec(id string, argv ...string) (string, error) { return f.execOut, nil }
func (f *fakeTransport) ListFiles(id, path string) ([]transport.FileEntry, error) {
	return []transport.FileEntry{{Name: "a.txt", Size: 3}}, nil
}
func (f *fakeTransport) Push(id, l, r string) error { return nil }
func (f *fakeTransport) Pull(id, r, l string) error { return nil }
func (f *fakeTransport) Logs(id string) (string, error) {
	return "log line", nil
}
func (f *fakeTransport) Healthy(id string) bool { return true }

func newTestController(t *testing.T) (*controller.Controller, audit.Logger) {
	t.Helper()
	log, err := audit.Open(filepath.Join(t.TempDir(), "audit.db"))
	if err != nil {
		t.Fatalf("audit open: %v", err)
	}
	t.Cleanup(func() { log.Close() })
	return controller.New(log, &fakeTransport{execOut: "ok-output"}), log
}

func TestExecRequiresAuthorization(t *testing.T) {
	ctrl, _ := newTestController(t)
	if _, err := ctrl.Discover(); err != nil {
		t.Fatal(err)
	}
	if _, err := ctrl.Exec("dev1", "getprop", "ro.product.model"); err == nil {
		t.Fatal("exec without authorization must fail")
	}
	ctrl.AllowExec = true
	out, err := ctrl.Exec("dev1", "getprop", "ro.product.model")
	if err != nil || out != "ok-output" {
		t.Fatalf("authorized exec failed: out=%q err=%v", out, err)
	}
}

func TestExecAllowlist(t *testing.T) {
	ctrl, _ := newTestController(t)
	ctrl.AllowExec = true
	ctrl.AllowedCommands = []string{"getprop"}
	if _, err := ctrl.Discover(); err != nil {
		t.Fatal(err)
	}
	if _, err := ctrl.Exec("dev1", "rm", "-rf", "/"); err == nil {
		t.Fatal("non-allowlisted command must be denied")
	}
	if _, err := ctrl.Exec("dev1", "getprop", "x"); err != nil {
		t.Fatalf("allowlisted command must run: %v", err)
	}
}

func TestAuditTrail(t *testing.T) {
	ctrl, log := newTestController(t)
	if _, err := ctrl.Discover(); err != nil {
		t.Fatal(err)
	}
	ctrl.AllowExec = true
	if _, err := ctrl.Exec("dev1", "getprop", "x"); err != nil {
		t.Fatal(err)
	}
	events, err := log.Recent(10)
	if err != nil {
		t.Fatalf("recent: %v", err)
	}
	found := false
	for _, e := range events {
		if e.Action == "exec" && strings.Contains(e.Detail, "getprop") && e.Result == "ok" {
			found = true
		}
	}
	if !found {
		t.Fatalf("exec event missing from audit trail: %+v", events)
	}
}

func TestSchedulerDueAndRun(t *testing.T) {
	store, err := scheduler.Load(filepath.Join(t.TempDir(), "tasks.json"))
	if err != nil {
		t.Fatal(err)
	}
	task := &scheduler.Task{ID: "t1", DeviceID: "dev1", Argv: []string{"getprop"}, EverySecs: 60, Enabled: true}
	store.Add(task)
	if !task.Due(time.Now()) {
		t.Fatal("never-run task must be due")
	}
	ran := 0
	runner := &scheduler.Runner{Store: store, Exec: func(deviceID string, argv ...string) (string, error) {
		ran++
		return "", nil
	}}
	done, errs := runner.RunDue(time.Now())
	if len(done) != 1 || len(errs) != 0 || ran != 1 {
		t.Fatalf("run-due wrong: done=%v errs=%v ran=%d", done, errs, ran)
	}
	if task.Due(time.Now()) {
		t.Fatal("task must not be due again immediately")
	}
}
