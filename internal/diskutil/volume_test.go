package diskutil

import (
	"strings"
	"testing"
)

func TestDiskFromVolumeUsesBackingModel(t *testing.T) {
	vol := plist(`
		<key>DeviceIdentifier</key><string>disk7s1</string>
		<key>ParentWholeDisk</key><string>disk7</string>
	`)
	whole := plist(`
		<key>DeviceIdentifier</key><string>disk7</string>
		<key>DeviceNode</key><string>/dev/disk7</string>
		<key>MediaName</key><string>300 NVMe 512</string>
		<key>BusProtocol</key><string>USB</string>
		<key>MediaType</key><string>Generic</string>
		<key>DeviceLocation</key><string>External</string>
		<key>Internal</key><false/>
		<key>WholeDisk</key><true/>
		<key>VirtualOrPhysical</key><string>Physical</string>
	`)
	d, err := DiskFromVolume(vol, func(id string) ([]byte, error) {
		if id != "disk7" {
			t.Fatalf("lookup %s", id)
		}
		return whole, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if d.ID != "disk7" || d.SolidState != "SSD" || d.MediaHow != "model" {
		t.Fatalf("%+v", d)
	}
	if !strings.Contains(d.Model, "NVMe") || !strings.Contains(d.MediaDetail, "nvme") {
		t.Fatalf("model %q detail %q", d.Model, d.MediaDetail)
	}
	if d.Protocol != "USB" {
		t.Fatal(d.Protocol)
	}
}

func TestDiskFromVolumeFollowsPhysicalStore(t *testing.T) {
	vol := plist(`
		<key>DeviceIdentifier</key><string>disk5s1</string>
		<key>ParentWholeDisk</key><string>disk5</string>
	`)
	container := plist(`
		<key>DeviceIdentifier</key><string>disk5</string>
		<key>MediaName</key><string>AppleAPFSMedia</string>
		<key>VirtualOrPhysical</key><string>Virtual</string>
		<key>Content</key><string>Apple_APFS</string>
		<key>APFSPhysicalStores</key>
		<array><dict><key>DeviceIdentifier</key><string>disk4s2</string></dict></array>
	`)
	physical := plist(`
		<key>DeviceIdentifier</key><string>disk4</string>
		<key>DeviceNode</key><string>/dev/disk4</string>
		<key>MediaName</key><string>300 NVMe 512</string>
		<key>BusProtocol</key><string>USB</string>
		<key>MediaType</key><string>Generic</string>
		<key>DeviceLocation</key><string>External</string>
		<key>Internal</key><false/>
		<key>VirtualOrPhysical</key><string>Physical</string>
	`)
	d, err := DiskFromVolume(vol, func(id string) ([]byte, error) {
		switch id {
		case "disk5":
			return container, nil
		case "disk4":
			return physical, nil
		default:
			t.Fatalf("lookup %s", id)
			return nil, nil
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	if d.ID != "disk4" || d.SolidState != "SSD" || d.Node != "/dev/disk4" {
		t.Fatalf("%+v", d)
	}
}

func plist(body string) []byte {
	return []byte(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>` + body + `</dict></plist>`)
}
