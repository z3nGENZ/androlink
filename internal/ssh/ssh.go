// Package ssh implements the SSH transport for Android environments
// that expose an SSH server (e.g. Termux with sshd). It drives the
// system OpenSSH client (ssh/sftp) in batch mode — key-based auth
// only, no passwords are ever handled by AndroLink.
package ssh

import (
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/z3nGENZ/androlink/internal/transport"
)

// Target is one configured SSH endpoint.
type Target struct {
	Name string `json:"name"` // device id used on the CLI
	User string `json:"user"`
	Host string `json:"host"`
	Port int    `json:"port"`
}

// Transport talks to configured SSH targets.
type Transport struct {
	Targets []Target
}

func New(targets []Target) *Transport { return &Transport{Targets: targets} }

func (t *Transport) Name() string { return "ssh" }

func (t *Transport) target(id string) (*Target, error) {
	for i := range t.Targets {
		if t.Targets[i].Name == id {
			return &t.Targets[i], nil
		}
	}
	return nil, fmt.Errorf("ssh target %q is not configured", id)
}

func (tg *Target) dest() string { return fmt.Sprintf("%s@%s", tg.User, tg.Host) }

func (t *Transport) sshArgs(tg *Target) []string {
	return []string{"-o", "BatchMode=yes", "-o", "ConnectTimeout=8",
		"-p", strconv.Itoa(tg.Port)}
}

func (t *Transport) runSSH(tg *Target, remoteArgs ...string) (string, error) {
	args := append(t.sshArgs(tg), tg.dest())
	args = append(args, remoteArgs...)
	cmd := exec.Command("ssh", args...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return string(out), fmt.Errorf("ssh %s: %w", tg.Name, err)
	}
	return string(out), nil
}

func (t *Transport) Discover() ([]transport.Device, error) {
	var devices []transport.Device
	for _, tg := range t.Targets {
		dev := transport.Device{
			ID:        tg.Name,
			Transport: "ssh",
			Via:       "network",
			Address:   fmt.Sprintf("%s:%d", tg.Host, tg.Port),
			State:     transport.StateUnknown,
			LastSeen:  time.Now(),
		}
		if t.Healthy(tg.Name) {
			dev.State = transport.StateOnline
		} else {
			dev.State = transport.StateOffline
		}
		devices = append(devices, dev)
	}
	return devices, nil
}

func (t *Transport) Connect(id string) error {
	if !t.Healthy(id) {
		return fmt.Errorf("ssh target %s is not reachable", id)
	}
	return nil
}

func (t *Transport) Disconnect(id string) error { return nil } // SSH is connectionless here

func (t *Transport) Info(id string) (*transport.Info, error) {
	tg, err := t.target(id)
	if err != nil {
		return nil, err
	}
	out, err := t.runSSH(tg, "getprop", "ro.product.model", "2>/dev/null", "||", "uname", "-a")
	if err != nil {
		return nil, err
	}
	info := &transport.Info{Serial: id, Model: strings.TrimSpace(strings.SplitN(out, "\n", 2)[0]), BatteryLevel: -1}
	if v, err := t.runSSH(tg, "getprop", "ro.build.version.release"); err == nil {
		info.AndroidVersion = strings.TrimSpace(v)
	}
	return info, nil
}

func (t *Transport) Exec(id string, argv ...string) (string, error) {
	tg, err := t.target(id)
	if err != nil {
		return "", err
	}
	return t.runSSH(tg, argv...)
}

func (t *Transport) ListFiles(id, path string) ([]transport.FileEntry, error) {
	out, err := t.Exec(id, "ls", "-la", path)
	if err != nil {
		return nil, err
	}
	var entries []transport.FileEntry
	for _, line := range strings.Split(out, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 9 || fields[0] == "total" {
			continue
		}
		size, _ := strconv.ParseInt(fields[4], 10, 64)
		entries = append(entries, transport.FileEntry{
			Name:  fields[len(fields)-1],
			Size:  size,
			IsDir: strings.HasPrefix(fields[0], "d"),
			Mode:  fields[0],
		})
	}
	return entries, nil
}

func (t *Transport) sftp(id string, batch string) error {
	tg, err := t.target(id)
	if err != nil {
		return err
	}
	args := []string{"-o", "BatchMode=yes", "-P", strconv.Itoa(tg.Port), "-b", "-", tg.dest()}
	cmd := exec.Command("sftp", args...)
	cmd.Stdin = strings.NewReader(batch)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("sftp %s: %w: %s", id, err, strings.TrimSpace(string(out)))
	}
	return nil
}

func (t *Transport) Push(id, localPath, remotePath string) error {
	return t.sftp(id, fmt.Sprintf("put %s %s\n", localPath, remotePath))
}

func (t *Transport) Pull(id, remotePath, localPath string) error {
	return t.sftp(id, fmt.Sprintf("get %s %s\n", remotePath, localPath))
}

func (t *Transport) Logs(id string) (string, error) {
	return t.Exec(id, "logcat", "-d", "-t", "1000")
}

func (t *Transport) Healthy(id string) bool {
	_, err := t.Exec(id, "true")
	return err == nil
}
