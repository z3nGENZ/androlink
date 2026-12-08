package tests

import (
	"testing"

	"github.com/z3nGENZ/androlink/internal/adb"
	"github.com/z3nGENZ/androlink/internal/transport"
)

func TestParseDevicesUSBAndWireless(t *testing.T) {
	out := "List of devices attached\n" +
		"ZN5226SP6H\tdevice product:portov_g model:moto_g67_power_5G device:portov transport_id:3\n" +
		"192.168.1.20:5555\tdevice model:Pixel_8\n" +
		"emulator-5554\toffline\n"
	devices := adb.ParseDevices(out)
	if len(devices) != 3 {
		t.Fatalf("expected 3 devices, got %d", len(devices))
	}
	if devices[0].Via != "usb" || devices[0].Model != "moto g67 power 5G" {
		t.Errorf("usb device parsed wrong: %+v", devices[0])
	}
	if devices[1].Via != "wireless" || devices[1].State != transport.StateOnline {
		t.Errorf("wireless device parsed wrong: %+v", devices[1])
	}
	if devices[2].State != transport.StateOffline {
		t.Errorf("offline state parsed wrong: %+v", devices[2])
	}
}

func TestParseLS(t *testing.T) {
	out := "total 8\n" +
		"drwxrwx--x 2 root sdcard_rw 4096 2026-01-01 10:00 Download\n" +
		"-rw-rw---- 1 root sdcard_rw 2048 2026-01-01 10:00 photo.jpg\n"
	entries := adb.ParseLS(out)
	if len(entries) != 2 {
		t.Fatalf("expected 2 entries, got %d", len(entries))
	}
	if !entries[0].IsDir || entries[0].Name != "Download" {
		t.Errorf("dir entry wrong: %+v", entries[0])
	}
	if entries[1].IsDir || entries[1].Size != 2048 {
		t.Errorf("file entry wrong: %+v", entries[1])
	}
}
