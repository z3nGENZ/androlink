// Package controller is the AndroLink core: it owns the transports,
// tracks connection state and health for every known device, enforces
// explicit authorization for command execution, and audits every
// action it performs.
package controller

import (
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/z3nGENZ/androlink/internal/audit"
	"github.com/z3nGENZ/androlink/internal/transport"
)

// Controller coordinates all transports and devices.
type Controller struct {
	transports map[string]transport.Transport
	audit      audit.Logger

	// AllowExec must be set (CLI --yes or config) before Exec runs
	// anything on a device. This is the explicit authorization gate.
	AllowExec bool
	// AllowedCommands, when non-empty, is an allowlist of first words.
	AllowedCommands []string

	mu      sync.Mutex
	devices map[string]*transport.Device // key: transport + "/" + id
	health  map[string]bool
}

// New builds a controller over the given transports.
func New(auditLog audit.Logger, transports ...transport.Transport) *Controller {
	c := &Controller{
		transports: make(map[string]transport.Transport),
		audit:      auditLog,
		devices:    make(map[string]*transport.Device),
		health:     make(map[string]bool),
	}
	for _, t := range transports {
		c.transports[t.Name()] = t
	}
	return c
}

func keyOf(d transport.Device) string { return d.Transport + "/" + d.ID }

func (c *Controller) log(device, action, detail, result string) {
	if c.audit != nil {
		_ = c.audit.Log(device, action, detail, result)
	}
}

// Discover refreshes the device registry from every transport and
// returns the merged, sorted device list.
func (c *Controller) Discover() ([]transport.Device, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	seen := make(map[string]bool)
	for _, t := range c.transports {
		found, err := t.Discover()
		if err != nil {
			c.log("", "discover", t.Name(), "error: "+err.Error())
			continue
		}
		for i := range found {
			d := found[i]
			seen[keyOf(d)] = true
			c.devices[keyOf(d)] = &d
		}
	}
	var out []transport.Device
	for k, d := range c.devices {
		if seen[k] {
			out = append(out, *d)
		}
	}
	sort.Slice(out, func(i, j int) bool { return keyOf(out[i]) < keyOf(out[j]) })
	c.log("", "discover", fmt.Sprintf("%d device(s)", len(out)), "ok")
	return out, nil
}

// Resolve finds a device by bare ID (unique across transports) or by
// "transport/id". Bare IDs are the normal CLI form.
func (c *Controller) Resolve(id string) (*transport.Device, transport.Transport, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if d, ok := c.devices[id]; ok {
		return d, c.transports[d.Transport], nil
	}
	var match *transport.Device
	for _, d := range c.devices {
		if d.ID == id {
			if match != nil {
				return nil, nil, fmt.Errorf("device id %q is ambiguous; use transport/id", id)
			}
			match = d
		}
	}
	if match == nil {
		return nil, nil, fmt.Errorf("device %q not found (run: androlink devices)", id)
	}
	return match, c.transports[match.Transport], nil
}

func (c *Controller) Connect(id string) error {
	d, t, err := c.Resolve(id)
	if err != nil {
		// Wireless connect happens before discovery: accept raw addresses.
		if strings.Contains(id, ":") {
			if at, ok := c.transports["adb"]; ok {
				err = at.Connect(id)
				c.log(id, "connect", "wireless", resultOf(err))
				return err
			}
		}
		return err
	}
	err = t.Connect(d.ID)
	c.log(d.ID, "connect", d.Transport, resultOf(err))
	return err
}

func (c *Controller) Disconnect(id string) error {
	d, t, err := c.Resolve(id)
	if err != nil {
		return err
	}
	err = t.Disconnect(d.ID)
	c.log(d.ID, "disconnect", d.Transport, resultOf(err))
	return err
}

func (c *Controller) Info(id string) (*transport.Info, error) {
	d, t, err := c.Resolve(id)
	if err != nil {
		return nil, err
	}
	info, err := t.Info(d.ID)
	c.log(d.ID, "info", d.Transport, resultOf(err))
	return info, err
}

// Exec runs a command on a device — only with explicit authorization.
func (c *Controller) Exec(id string, argv ...string) (string, error) {
	d, t, err := c.Resolve(id)
	if err != nil {
		return "", err
	}
	joined := strings.Join(argv, " ")
	if !c.AllowExec {
		c.log(d.ID, "exec", joined, "denied")
		return "", fmt.Errorf("command execution needs explicit authorization (pass --yes)")
	}
	if len(c.AllowedCommands) > 0 && len(argv) > 0 {
		allowed := false
		for _, a := range c.AllowedCommands {
			if argv[0] == a {
				allowed = true
			}
		}
		if !allowed {
			c.log(d.ID, "exec", joined, "denied")
			return "", fmt.Errorf("command %q is not in the configured allowlist", argv[0])
		}
	}
	out, err := t.Exec(d.ID, argv...)
	c.log(d.ID, "exec", joined, resultOf(err))
	return out, err
}

// Health refreshes and returns the reachability of every known device.
func (c *Controller) Health() map[string]bool {
	devices, _ := c.Discover()
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make(map[string]bool)
	for _, d := range devices {
		ok := false
		if t, exists := c.transports[d.Transport]; exists && d.State == transport.StateOnline {
			ok = t.Healthy(d.ID)
		}
		c.health[d.ID] = ok
		out[d.ID] = ok
	}
	c.log("", "health", fmt.Sprintf("%d device(s) checked", len(out)), "ok")
	return out
}

// AuditRecent exposes the audit trail to the CLI.
func (c *Controller) AuditRecent(limit int) ([]audit.Event, error) {
	if c.audit == nil {
		return nil, fmt.Errorf("audit log is disabled")
	}
	return c.audit.Recent(limit)
}

func resultOf(err error) string {
	if err != nil {
		return "error: " + err.Error()
	}
	return "ok"
}

var _ = time.Now // state timestamps are stamped by transports
