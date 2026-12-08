// Package adb implements the ADB transport: device discovery, USB and
// wireless connection management (including pairing), information,
// command execution, file transfer and log collection — all through
// the adb binary with explicit argument lists (never a shell).
package adb

import (
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/z3nGENZ/androlink/internal/transport"
)

// Transport talks to devices through the adb binary.
type Transport struct {
	Binary string // path to adb; "adb" (PATH lookup) by default
}

func New() *Transport { return &Transport{Binary: "adb"} }

func (t *Transport) Name() string { return "adb" }

func (t *Transport) run(args ...string) (string, error) {
	cmd := exec.Command(t.Binary, args...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return string(out), fmt.Errorf("adb %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(string(out)))
	}
	return string(out), nil
}

// ParseDevices parses `adb devices -l` output. Exported for tests.
func ParseDevices(out string) []transport.Device {
	var devices []transport.Device
	for _, line := range strings.Split(out, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 || fields[0] == "List" {
			continue
		}
		serial, state := fields[0], fields[1]
		dev := transport.Device{
			ID:        serial,
			Transport: "adb",
			State:     transport.State(state),
			Via:       "usb",
			LastSeen:  time.Now(),
		}
		if strings.Contains(serial, ":") {
			dev.Via = "wireless"
			dev.Address = serial
		}
		for _, f := range fields[2:] {
			if strings.HasPrefix(f, "model:") {
				dev.Model = strings.ReplaceAll(strings.TrimPrefix(f, "model:"), "_", " ")
			}
		}
		devices = append(devices, dev)
	}
	return devices
}

func (t *Transport) Discover() ([]transport.Device, error) {
	out, err := t.run("devices", "-l")
	if err != nil {
		return nil, err
	}
	return ParseDevices(out), nil
}

// Connect connects to a wireless ADB address (ip:port). USB devices are
// connected by definition; for them this is a no-op reachability check.
func (t *Transport) Connect(id string) error {
	if strings.Contains(id, ":") {
		_, err := t.run("connect", id)
		return err
	}
	return nil
}

func (t *Transport) Disconnect(id string) error {
	if strings.Contains(id, ":") {
		_, err := t.run("disconnect", id)
		return err
	}
	return nil // USB disconnect is physical
}

// Pair performs wireless ADB pairing (Android 11+) with a 6-digit code.
func (t *Transport) Pair(address, code string) error {
	_, err := t.run("pair", address, code)
	return err
}

func (t *Transport) getprop(id, prop string) string {
	out, err := t.run("-s", id, "shell", "getprop", prop)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(out)
}

func (t *Transport) Info(id string) (*transport.Info, error) {
	info := &transport.Info{
		Serial:         id,
		Manufacturer:   t.getprop(id, "ro.product.manufacturer"),
		Model:          t.getprop(id, "ro.product.model"),
		AndroidVersion: t.getprop(id, "ro.build.version.release"),
		APILevel:       t.getprop(id, "ro.build.version.sdk"),
		BuildID:        t.getprop(id, "ro.build.id"),
		BatteryLevel:   -1,
	}
	out, err := t.run("-s", id, "shell", "dumpsys", "battery")
	if err == nil {
		for _, line := range strings.Split(out, "\n") {
			line = strings.TrimSpace(line)
			if strings.HasPrefix(line, "level:") {
				if v, err := strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(line, "level:"))); err == nil {
					info.BatteryLevel = v
				}
			}
		}
	}
	if info.Model == "" {
		return nil, fmt.Errorf("device %s did not answer (unauthorized or offline)", id)
	}
	return info, nil
}

func (t *Transport) Exec(id string, argv ...string) (string, error) {
	args := append([]string{"-s", id, "shell"}, argv...)
	return t.run(args...)
}

// ParseLS parses `ls -la`-style output from Android's toybox ls.
func ParseLS(out string) []transport.FileEntry {
	var entries []transport.FileEntry
	for _, line := range strings.Split(out, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 8 || fields[0] == "total" {
			continue
		}
		mode := fields[0]
		size, _ := strconv.ParseInt(fields[4], 10, 64)
		name := fields[len(fields)-1]
		if name == "." || name == ".." {
			continue
		}
		entries = append(entries, transport.FileEntry{
			Name:  name,
			Size:  size,
			IsDir: strings.HasPrefix(mode, "d"),
			Mode:  mode,
		})
	}
	return entries
}

func (t *Transport) ListFiles(id, path string) ([]transport.FileEntry, error) {
	out, err := t.Exec(id, "ls", "-la", path)
	if err != nil {
		return nil, err
	}
	return ParseLS(out), nil
}

func (t *Transport) Push(id, localPath, remotePath string) error {
	_, err := t.run("-s", id, "push", localPath, remotePath)
	return err
}

func (t *Transport) Pull(id, remotePath, localPath string) error {
	_, err := t.run("-s", id, "pull", remotePath, localPath)
	return err
}

func (t *Transport) Logs(id string) (string, error) {
	return t.run("-s", id, "logcat", "-d", "-t", "1000")
}

func (t *Transport) Healthy(id string) bool {
	out, err := t.run("-s", id, "get-state")
	return err == nil && strings.TrimSpace(out) == "device"
}
