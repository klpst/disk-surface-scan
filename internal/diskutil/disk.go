package diskutil

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/klpst/disk-surface-scan/internal/media"
)

// Disk is one whole disk reported by diskutil.
type Disk struct {
	ID             string
	Node           string // /dev/diskN, the block device smartctl usually wants
	RawNode        string // /dev/rdiskN, the character device the scan reads
	Model          string
	Size           int64
	BlockSize      int64
	Internal       bool
	SolidState     string // "SSD", "HDD", or "" when diskutil did not say
	Protocol       string
	Removable      bool
	Virtual        bool
	Where          string // internal, external, virtual
	Mounts         []string
	Content        string
	Boot           bool
	System         bool // internal or on the boot chain
	Container      bool // synthesized APFS container, not the physical media
	DiskImage      bool
	PhysicalStores []string // whole disks backing a container, e.g. disk4
	MediaHow       string   // diskutil, model, or empty
	MediaDetail    string
}

// Catalog is a snapshot of whole disks plus which identifiers belong to the
// running system. BootIDs includes the boot volume, its whole disk, and the
// physical store behind an APFS container.
type Catalog struct {
	Disks                 []Disk
	BootIDs               map[string]bool
	BootDetectionComplete bool
}

var diskArg = regexp.MustCompile(`^(?:/dev/)?(?:r)?(disk[0-9]+)$`)

// ParseDiskArg accepts disk2, /dev/disk2, and /dev/rdisk2.
// Partitions (disk2s1) are rejected by the caller: a surface scan targets the
// whole disk.
func ParseDiskArg(arg string) (id string, ok bool) {
	arg = strings.TrimSpace(arg)
	m := diskArg.FindStringSubmatch(arg)
	if m == nil {
		return "", false
	}
	return m[1], true
}

// RawNode is /dev/rdiskN for a whole-disk identifier.
func RawNode(id string) string {
	return "/dev/r" + id
}

// BlockNode is /dev/diskN.
func BlockNode(id string) string {
	return "/dev/" + id
}

// wholeID strips a slice suffix: disk0s2 -> disk0, disk12 -> disk12.
func wholeID(id string) string {
	if !strings.HasPrefix(id, "disk") {
		return id
	}
	rest := id[len("disk"):]
	i := 0
	for i < len(rest) && rest[i] >= '0' && rest[i] <= '9' {
		i++
	}
	if i == 0 {
		return id
	}
	return "disk" + rest[:i]
}

// BuildCatalog joins `diskutil list -plist`, one `diskutil info -plist` per
// whole disk, and `diskutil info -plist /`. Missing per-disk info is skipped.
// A nil root means the boot disk could not be identified; callers must fail
// closed before touching a raw device.
func BuildCatalog(listXML []byte, infos map[string][]byte, rootXML []byte) (*Catalog, error) {
	list, err := Parse(listXML)
	if err != nil {
		return nil, fmt.Errorf("parse diskutil list: %w", err)
	}
	ids := list.StringList("WholeDisks")
	if len(ids) == 0 {
		ids = list.StringList("AllDisks")
	}
	mounts := mountsByWholeDisk(list)
	cat := &Catalog{BootIDs: map[string]bool{}}
	if len(rootXML) > 0 {
		root, err := Parse(rootXML)
		if err != nil {
			return nil, fmt.Errorf("parse diskutil info /: %w", err)
		}
		cat.BootIDs = bootIDs(root)
		cat.BootDetectionComplete = true
	}
	seen := map[string]bool{}
	for _, id := range ids {
		if seen[id] {
			continue
		}
		seen[id] = true
		raw := infos[id]
		if len(raw) == 0 {
			continue
		}
		info, err := Parse(raw)
		if err != nil {
			return nil, fmt.Errorf("parse diskutil info %s: %w", id, err)
		}
		d := diskFromInfo(id, info)
		d.Mounts = mounts[d.ID]
		d.Boot = cat.BootIDs[d.ID]
		d.System = d.Internal || d.Boot
		cat.Disks = append(cat.Disks, d)
	}
	return cat, nil
}

func diskFromInfo(id string, info *Value) Disk {
	d := Disk{ID: id}
	if got := info.DictString("DeviceIdentifier"); got != "" {
		d.ID = got
	}
	d.Node = info.DictString("DeviceNode")
	if d.Node == "" {
		d.Node = BlockNode(d.ID)
	}
	d.RawNode = RawNode(wholeID(d.ID))
	d.Model = firstNonEmpty(info.DictString("MediaName"), info.DictString("IORegistryEntryName"), info.DictString("VolumeName"))
	d.Size = info.DictInt("Size")
	if d.Size == 0 {
		d.Size = info.DictInt("TotalSize")
	}
	if d.Size == 0 {
		if n, err := strconv.ParseInt(strings.TrimSpace(info.DictString("Size")), 10, 64); err == nil {
			d.Size = n
		}
	}
	d.BlockSize = info.DictInt("DeviceBlockSize")
	// Current macOS (the plist behind `diskutil info` on Apple Silicon) uses
	// BusProtocol. Older releases used Protocol. The human-readable line is
	// still "Protocol:", which is why the plist key is easy to miss.
	d.Protocol = firstNonEmpty(info.DictString("BusProtocol"), info.DictString("Protocol"))
	if info.HasKey("Internal") {
		d.Internal = info.DictBool("Internal")
	} else if strings.EqualFold(info.DictString("DeviceLocation"), "Internal") {
		d.Internal = true
	}
	d.SolidState = mediaKind(info)
	d.Removable = info.DictBool("Removable") || info.DictBool("Ejectable") || info.DictBool("RemovableMedia")
	virt := info.DictString("VirtualOrPhysical")
	d.Virtual = strings.EqualFold(virt, "Virtual") || info.DictBool("DiskImage") || strings.EqualFold(info.DictString("DiskImage"), "true")
	d.Content = info.DictString("Content")
	d.PhysicalStores = wholeStores(physicalStoreIDs(info), d.ID)
	// A synthesized APFS container is a virtual disk whose info names the
	// physical partition it is built on. The physical disk itself uses
	// GUID_partition_scheme and is not virtual, so this does not catch it.
	d.Container = len(d.PhysicalStores) > 0 && (d.Virtual || looksLikeAPFSContainer(d.Content))
	d.DiskImage = strings.EqualFold(d.Protocol, "Disk Image") || info.DictBool("DiskImage") || strings.EqualFold(info.DictString("DiskImage"), "true")
	det := media.Detect(d.SolidState, d.Model)
	d.MediaHow = det.How
	d.MediaDetail = det.Detail
	if det.How == "model" && det.Kind == media.SSD {
		d.SolidState = "SSD"
	}
	if det.How == "model" && det.Kind == media.HDD {
		d.SolidState = "HDD"
	}
	switch {
	case d.Virtual:
		d.Where = "virtual"
	case d.Internal:
		d.Where = "internal"
	case strings.EqualFold(info.DictString("DeviceLocation"), "External"):
		d.Where = "external"
	default:
		d.Where = "external"
	}
	return d
}

// mediaKind reads SolidState when diskutil set it, and otherwise MediaType or
// MediumType when that string is actually a disk kind. "Generic" (and its
// localized forms) is what diskutil prints when it does not know, so it stays
// blank. USB bridges often omit Solid State entirely; the column stays "-"
// rather than guessing HDD or SSD.
func mediaKind(info *Value) string {
	if info.HasKey("SolidState") {
		if info.DictBool("SolidState") {
			return "SSD"
		}
		return "HDD"
	}
	return mediaFromType(firstNonEmpty(info.DictString("MediaType"), info.DictString("MediumType")))
}

func mediaFromType(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "ssd", "solid state", "solidstate":
		return "SSD"
	case "hdd", "rotational", "rotational media", "hard disk", "hard disk drive":
		return "HDD"
	default:
		return ""
	}
}

func looksLikeAPFSContainer(content string) bool {
	c := strings.ToLower(content)
	return strings.Contains(c, "apfs") || strings.EqualFold(content, "EF57347C-0000-11AA-AA11-00306543ECAC")
}

func physicalStoreIDs(info *Value) []string {
	var out []string
	add := func(id string) {
		id = strings.TrimSpace(id)
		if id == "" {
			return
		}
		for _, existing := range out {
			if existing == id {
				return
			}
		}
		out = append(out, id)
	}
	if stores := info.DictGet("APFSPhysicalStores"); stores != nil && stores.Kind == "array" {
		for _, item := range stores.Array {
			if item == nil {
				continue
			}
			if item.Kind == "string" {
				add(item.String)
				continue
			}
			add(item.DictString("DeviceIdentifier"))
			add(item.DictString("APFSPhysicalStore"))
		}
	}
	add(info.DictString("APFSPhysicalStore"))
	return out
}

func wholeStores(slices []string, self string) []string {
	var out []string
	for _, id := range slices {
		w := wholeID(id)
		if w == "" || w == self {
			continue
		}
		dup := false
		for _, existing := range out {
			if existing == w {
				dup = true
				break
			}
		}
		if !dup {
			out = append(out, w)
		}
	}
	return out
}

func bootIDs(root *Value) map[string]bool {
	ids := map[string]bool{}
	add := func(id string) {
		id = strings.TrimSpace(id)
		if id == "" {
			return
		}
		ids[id] = true
		if w := wholeID(id); w != "" {
			ids[w] = true
		}
	}
	add(root.DictString("DeviceIdentifier"))
	add(root.DictString("ParentWholeDisk"))
	add(root.DictString("PartOfWhole"))
	if stores := root.DictGet("APFSPhysicalStores"); stores != nil && stores.Kind == "array" {
		for _, item := range stores.Array {
			if item == nil {
				continue
			}
			if item.Kind == "string" {
				add(item.String)
				continue
			}
			add(item.DictString("DeviceIdentifier"))
			add(item.DictString("APFSPhysicalStore"))
		}
	}
	// A single string value shows up on some diskutil versions.
	add(root.DictString("APFSPhysicalStore"))
	return ids
}

func mountsByWholeDisk(list *Value) map[string][]string {
	out := map[string][]string{}
	var walk func(v *Value)
	walk = func(v *Value) {
		if v == nil {
			return
		}
		if v.Kind == "array" {
			for _, item := range v.Array {
				walk(item)
			}
			return
		}
		if v.Kind != "dict" {
			return
		}
		id := v.DictString("DeviceIdentifier")
		if mp := strings.TrimSpace(v.DictString("MountPoint")); mp != "" && id != "" {
			w := wholeID(id)
			out[w] = append(out[w], mp)
		}
		if parts := v.DictGet("Partitions"); parts != nil {
			walk(parts)
		}
	}
	walk(list.DictGet("AllDisksAndPartitions"))
	return out
}

// MountsFromList returns mount points that belong to whole disk id.
func MountsFromList(listXML []byte, id string) ([]string, error) {
	list, err := Parse(listXML)
	if err != nil {
		return nil, err
	}
	return mountsByWholeDisk(list)[wholeID(id)], nil
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

// Find returns the whole disk with the given identifier.
func (c *Catalog) Find(id string) (Disk, bool) {
	if c == nil {
		return Disk{}, false
	}
	id = wholeID(id)
	for _, d := range c.Disks {
		if d.ID == id {
			return d, true
		}
	}
	return Disk{}, false
}

// RefuseReason explains why a scan must not touch this disk.
// allowSystem is the --allow-system-disk override.
func RefuseReason(d Disk, bootKnown bool, allowSystem bool) error {
	if d.Container {
		return fmt.Errorf("%s is a synthesized APFS container on %s, not the physical media. A surface test reads the disk underneath. Scan %s", d.ID, storeList(d), scanTarget(d))
	}
	if !bootKnown && !allowSystem {
		return fmt.Errorf("could not identify the boot disk with diskutil info /, so %s was not opened. Pass --allow-system-disk only after you have confirmed it is not the system disk", d.ID)
	}
	if (d.System || d.Boot || d.Internal) && !allowSystem {
		why := "an internal disk"
		if d.Boot && !d.Internal {
			why = "the boot disk"
		} else if d.Boot && d.Internal {
			why = "an internal boot/system disk"
		}
		return fmt.Errorf("%s (%s) is %s. Refusing to touch it. Pass --allow-system-disk only if you really mean to test this disk", d.ID, emptyDash(d.Model), why)
	}
	return nil
}

// EraseBlocked reports mounted filesystems that must be unmounted before an erase.
func EraseBlocked(id string, mounts []string) error {
	if len(mounts) == 0 {
		return nil
	}
	return fmt.Errorf("%s is still mounted (%s). Erase will not run until every volume is unmounted. Unmount with: diskutil unmountDisk %s", id, strings.Join(mounts, ", "), id)
}

func emptyDash(s string) string {
	if s == "" {
		return "unknown model"
	}
	return s
}

func storeList(d Disk) string {
	if len(d.PhysicalStores) == 0 {
		return "its physical store"
	}
	return strings.Join(d.PhysicalStores, ", ")
}

func scanTarget(d Disk) string {
	if len(d.PhysicalStores) == 1 {
		return d.PhysicalStores[0]
	}
	if len(d.PhysicalStores) == 0 {
		return "the physical disk"
	}
	return "one of " + strings.Join(d.PhysicalStores, ", ")
}

// DiskFromVolume resolves a mount-point plist to the whole disk a read scan
// would use. lookup loads `diskutil info -plist` for a whole-disk id. A
// synthesized APFS container is followed to its physical store. When that
// store has no media of its own, the container's SolidState value is kept.
func DiskFromVolume(volumeXML []byte, lookup func(id string) ([]byte, error)) (Disk, error) {
	if lookup == nil {
		return Disk{}, fmt.Errorf("no disk lookup")
	}
	vol, err := Parse(volumeXML)
	if err != nil {
		return Disk{}, fmt.Errorf("parse volume info: %w", err)
	}
	id := wholeID(firstNonEmpty(vol.DictString("ParentWholeDisk"), vol.DictString("PartOfWhole"), vol.DictString("DeviceIdentifier")))
	if !strings.HasPrefix(id, "disk") {
		return Disk{}, fmt.Errorf("volume info has no whole disk")
	}
	d, err := loadDisk(id, lookup)
	if err != nil {
		return Disk{}, err
	}
	if !d.Container || len(d.PhysicalStores) == 0 {
		return d, nil
	}
	phys, err := loadDisk(d.PhysicalStores[0], lookup)
	if err != nil {
		return d, nil
	}
	if phys.MediaHow == "" && d.SolidState != "" {
		det := media.Detect(d.SolidState, phys.Model)
		phys.MediaHow = det.How
		phys.MediaDetail = det.Detail
		switch det.Kind {
		case media.SSD:
			phys.SolidState = "SSD"
		case media.HDD:
			phys.SolidState = "HDD"
		}
	}
	return phys, nil
}

func loadDisk(id string, lookup func(id string) ([]byte, error)) (Disk, error) {
	raw, err := lookup(id)
	if err != nil {
		return Disk{}, err
	}
	info, err := Parse(raw)
	if err != nil {
		return Disk{}, fmt.Errorf("parse diskutil info %s: %w", id, err)
	}
	return diskFromInfo(id, info), nil
}
