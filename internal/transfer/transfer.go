// Package transfer implements file operations between the Linux
// workstation and devices, delegating to the device’s transport
// (ADB push/pull, or SFTP for SSH devices) and auditing each move.
package transfer

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/z3nGENZ/androlink/internal/transport"
)

// Engine performs transfers through resolved transports.
type Engine struct {
	Resolve func(id string) (*transport.Device, transport.Transport, error)
	Log     func(device, action, detail, result string)
}

func (e *Engine) log(device, action, detail string, err error) {
	if e.Log == nil {
		return
	}
	result := "ok"
	if err != nil {
		result = "error: " + err.Error()
	}
	e.Log(device, action, detail, result)
}

// List returns the entries of a remote directory.
func (e *Engine) List(id, path string) ([]transport.FileEntry, error) {
	d, t, err := e.Resolve(id)
	if err != nil {
		return nil, err
	}
	entries, err := t.ListFiles(d.ID, path)
	e.log(d.ID, "files.list", path, err)
	return entries, err
}

// Push copies a local file to the device.
func (e *Engine) Push(id, localPath, remotePath string) error {
	d, t, err := e.Resolve(id)
	if err != nil {
		return err
	}
	if _, err := os.Stat(localPath); err != nil {
		e.log(d.ID, "files.push", localPath+" -> "+remotePath, err)
		return err
	}
	err = t.Push(d.ID, localPath, remotePath)
	e.log(d.ID, "files.push", localPath+" -> "+remotePath, err)
	return err
}

// Pull copies a remote file to the local machine.
func (e *Engine) Pull(id, remotePath, localPath string) error {
	d, t, err := e.Resolve(id)
	if err != nil {
		return err
	}
	if dir := filepath.Dir(localPath); dir != "" {
		_ = os.MkdirAll(dir, 0o755)
	}
	err = t.Pull(d.ID, remotePath, localPath)
	e.log(d.ID, "files.pull", remotePath+" -> "+localPath, err)
	return err
}

// CollectLogs pulls a device's logcat dump into a local directory,
// named by device and timestamp.
func (e *Engine) CollectLogs(id, outDir string) (string, error) {
	d, t, err := e.Resolve(id)
	if err != nil {
		return "", err
	}
	logs, err := t.Logs(d.ID)
	if err != nil {
		e.log(d.ID, "logs.collect", outDir, err)
		return "", err
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return "", err
	}
	name := fmt.Sprintf("logcat-%s-%s.txt", sanitize(d.ID), time.Now().Format("20060102-150405"))
	path := filepath.Join(outDir, name)
	if err := os.WriteFile(path, []byte(logs), 0o600); err != nil {
		e.log(d.ID, "logs.collect", path, err)
		return "", err
	}
	e.log(d.ID, "logs.collect", path, nil)
	return path, nil
}

func sanitize(id string) string {
	out := make([]rune, 0, len(id))
	for _, r := range id {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			out = append(out, r)
		} else {
			out = append(out, '_')
		}
	}
	return string(out)
}
