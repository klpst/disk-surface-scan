package diskutil

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func load(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func testCatalog(t *testing.T) *Catalog {
	t.Helper()
	infos := map[string][]byte{
		"disk0": load(t, "info_disk0.plist"),
		"disk2": load(t, "info_disk2.plist"),
		"disk3": load(t, "info_disk3.plist"),
	}
	cat, err := BuildCatalog(load(t, "list.plist"), infos, load(t, "info_root.plist"))
	if err != nil {
		t.Fatal(err)
	}
	return cat
}

func TestBuildCatalogProtectsBootChain(t *testing.T) {
	cat := testCatalog(t)
	if !cat.BootDetectionComplete {
		t.Fatal("boot detection incomplete")
	}
	if !cat.BootIDs["disk0"] || !cat.BootIDs["disk3"] || !cat.BootIDs["disk0s2"] {
		t.Fatalf("boot ids %+v", cat.BootIDs)
	}
	if cat.BootIDs["disk2"] {
		t.Fatal("external disk marked boot")
	}
	d0, ok := cat.Find("disk0")
	if !ok || !d0.System || !d0.Internal || d0.Where != "internal" || d0.SolidState != "SSD" {
		t.Fatalf("disk0 %+v", d0)
	}
	if d0.RawNode != "/dev/rdisk0" || d0.BlockSize != 4096 || d0.Protocol != "Apple Fabric" {
		t.Fatalf("disk0 nodes %+v", d0)
	}
	d2, ok := cat.Find("disk2")
	if !ok {
		t.Fatal("missing disk2")
	}
	if d2.System || d2.Internal || d2.Where != "external" || d2.SolidState != "HDD" {
		t.Fatalf("disk2 %+v", d2)
	}
	if d2.Model != "HGST HTS725050A7E630" || d2.Size != 500107862016 || d2.Protocol != "USB" {
		t.Fatalf("disk2 identity %+v", d2)
	}
	if len(d2.Mounts) != 1 || d2.Mounts[0] != "/Volumes/OLDHDD" {
		t.Fatalf("mounts %+v", d2.Mounts)
	}
	d3, ok := cat.Find("disk3")
	if !ok || !d3.System || !d3.Boot {
		t.Fatalf("synthesized boot disk %+v", d3)
	}
	// VirtualOrPhysical is Virtual, but Internal is also true. Where follows
	// Virtual first so a disk image is visible as virtual, and System still
	// refuses it because it is internal and on the boot chain.
	if d3.Where != "virtual" || !d3.Virtual || !d3.Container {
		t.Fatalf("disk3 where %+v", d3)
	}
	if len(d3.PhysicalStores) != 1 || d3.PhysicalStores[0] != "disk0" {
		t.Fatalf("disk3 stores %+v", d3.PhysicalStores)
	}
}

func TestRefuseAndErase(t *testing.T) {
	cat := testCatalog(t)
	d0, _ := cat.Find("disk0")
	d2, _ := cat.Find("disk2")
	if err := RefuseReason(d0, true, false); err == nil {
		t.Fatal("internal disk should be refused")
	}
	if err := RefuseReason(d0, true, true); err != nil {
		t.Fatal(err)
	}
	d3, _ := cat.Find("disk3")
	err := RefuseReason(d3, true, true)
	if err == nil || !strings.Contains(err.Error(), "disk0") || !strings.Contains(err.Error(), "APFS container") {
		t.Fatalf("container should be refused even with --allow-system-disk: %v", err)
	}
	if err := RefuseReason(d2, true, false); err != nil {
		t.Fatal(err)
	}
	if err := RefuseReason(d2, false, false); err == nil {
		t.Fatal("unknown boot disk should fail closed")
	}
	if err := EraseBlocked("disk2", d2.Mounts); err == nil || !strings.Contains(err.Error(), "diskutil unmountDisk disk2") {
		t.Fatalf("erase block: %v", err)
	}
	if err := EraseBlocked("disk2", nil); err != nil {
		t.Fatal(err)
	}
}

func TestAlternatePhysicalStoreKey(t *testing.T) {
	const root = `<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0"><dict>
<key>DeviceIdentifier</key><string>disk3s5</string>
<key>APFSPhysicalStores</key>
<array><dict><key>APFSPhysicalStore</key><string>disk1s2</string></dict></array>
</dict></plist>`
	v, err := Parse([]byte(root))
	if err != nil {
		t.Fatal(err)
	}
	ids := bootIDs(v)
	if !ids["disk1"] || !ids["disk1s2"] || !ids["disk3"] {
		t.Fatalf("%v", ids)
	}
}

func TestParseDiskArg(t *testing.T) {
	cases := map[string]string{
		"disk2":         "disk2",
		"/dev/disk2":    "disk2",
		"/dev/rdisk2":   "disk2",
		"  /dev/disk12": "disk12",
	}
	for in, want := range cases {
		got, ok := ParseDiskArg(in)
		if !ok || got != want {
			t.Fatalf("ParseDiskArg(%q) = %q %v", in, got, ok)
		}
	}
	for _, in := range []string{"disk2s1", "/dev/disk2s1", "rdisk", "sda", "/tmp/disk.img", ""} {
		if _, ok := ParseDiskArg(in); ok {
			t.Fatalf("ParseDiskArg(%q) should fail", in)
		}
	}
}

func TestMountsFromList(t *testing.T) {
	mounts, err := MountsFromList(load(t, "list.plist"), "disk2")
	if err != nil {
		t.Fatal(err)
	}
	if len(mounts) != 1 || mounts[0] != "/Volumes/OLDHDD" {
		t.Fatalf("%v", mounts)
	}
}

func TestListFormat(t *testing.T) {
	var b strings.Builder
	WriteList(&b, testCatalog(t))
	out := b.String()
	for _, needle := range []string{"disk2", "HGST HTS725050A7E630", "external", "USB", "Apple Fabric", "/dev/rdisk2", "OLDHDD", "disk0", "system/boot", "APFS container on disk0; scan disk0"} {
		if !strings.Contains(out, needle) {
			t.Fatalf("list output missing %q:\n%s", needle, out)
		}
	}
}

func TestUSBContainerAndMediaKeys(t *testing.T) {
	list := []byte(`<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0"><dict>
<key>WholeDisks</key>
<array>
<string>disk4</string><string>disk5</string><string>disk6</string><string>disk7</string><string>disk8</string>
</array>
</dict></plist>`)
	infos := map[string][]byte{
		"disk4": load(t, "info_disk4.plist"),
		"disk5": load(t, "info_disk5.plist"),
		"disk6": load(t, "info_sata_hdd.plist"),
		"disk7": load(t, "info_legacy_protocol.plist"),
		"disk8": load(t, "info_diskimage.plist"),
	}
	cat, err := BuildCatalog(list, infos, nil)
	if err != nil {
		t.Fatal(err)
	}
	d4, ok := cat.Find("disk4")
	if !ok || d4.Protocol != "USB" || d4.Where != "external" || d4.SolidState != "" || d4.Container {
		t.Fatalf("physical USB disk %+v", d4)
	}
	d5, ok := cat.Find("disk5")
	if !ok || !d5.Container || d5.Where != "virtual" || d5.Protocol != "USB" {
		t.Fatalf("container %+v", d5)
	}
	if len(d5.PhysicalStores) != 1 || d5.PhysicalStores[0] != "disk4" {
		t.Fatalf("stores %+v", d5.PhysicalStores)
	}
	if err := RefuseReason(d5, true, true); err == nil || !strings.Contains(err.Error(), "Scan disk4") {
		t.Fatalf("refuse container: %v", err)
	}
	if err := RefuseReason(d4, true, false); err != nil {
		t.Fatal(err)
	}
	d6, _ := cat.Find("disk6")
	if d6.Protocol != "SATA" || d6.SolidState != "HDD" || d6.Where != "external" {
		t.Fatalf("sata %+v", d6)
	}
	d7, _ := cat.Find("disk7")
	if d7.Protocol != "USB" || d7.SolidState != "HDD" {
		t.Fatalf("legacy protocol %+v", d7)
	}
	d8, _ := cat.Find("disk8")
	if !d8.DiskImage || d8.Container || d8.Where != "virtual" {
		t.Fatalf("disk image %+v", d8)
	}
	if err := RefuseReason(d8, true, false); err != nil {
		t.Fatalf("disk image should be scannable: %v", err)
	}
	var b strings.Builder
	WriteList(&b, cat)
	out := b.String()
	for _, needle := range []string{"APFS container on disk4; scan disk4", "disk image", "SATA", "HDD"} {
		if !strings.Contains(out, needle) {
			t.Fatalf("list missing %q:\n%s", needle, out)
		}
	}
}

func TestListOtherOS(t *testing.T) {
	if runtime.GOOS == "darwin" {
		t.Skip("diskutil is available; live listing is covered on a Mac")
	}
	_, err := List()
	if err == nil {
		t.Fatal("expected list to fail off macOS")
	}
}
