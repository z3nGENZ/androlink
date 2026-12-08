// Package transport defines the common interface every device
// transport (ADB, SSH) implements, plus the shared device model and
// connection state tracking types.
package transport

import "time"

// State is the connection state of a device.
type State string

const (
	StateOnline       State = "device"       // ADB authorized / SSH reachable
	StateUnauthorized State = "unauthorized" // seen but not authorized
	StateOffline      State = "offline"
	StateUnknown      State = "unknown"
)

// Device is one Android device as seen through a transport.
type Device struct {
	ID        string // transport-specific unique id (ADB serial, SSH target name)
	Transport string // "adb" or "ssh"
	Model     string
	State     State
	Via       string // "usb" or "wireless" (ADB), "network" (SSH)
	Address   string // wireless address or SSH host, when applicable
	LastSeen  time.Time
}

// Info is the normalized device information returned by transports.
type Info struct {
	Serial         string `json:"serial"`
	Manufacturer   string `json:"manufacturer"`
	Model          string `json:"model"`
	AndroidVersion string `json:"android_version"`
	APILevel       string `json:"api_level"`
	BuildID        string `json:"build_id"`
	BatteryLevel   int    `json:"battery_level"` // -1 when unknown
}

// FileEntry is one entry of a remote directory listing.
type FileEntry struct {
	Name  string `json:"name"`
	Size  int64  `json:"size"`
	IsDir bool   `json:"is_dir"`
	Mode  string `json:"mode"`
}

// Transport is the contract for a device communication backend.
//
// Exec is a raw capability: callers must go through the controller,
// which enforces explicit authorization before any command runs.
type Transport interface {
	Name() string
	Discover() ([]Device, error)
	Connect(id string) error
	Disconnect(id string) error
	Info(id string) (*Info, error)
	Exec(id string, argv ...string) (string, error)
	ListFiles(id, path string) ([]FileEntry, error)
	Push(id, localPath, remotePath string) error
	Pull(id, remotePath, localPath string) error
	Logs(id string) (string, error)
	Healthy(id string) bool
}
