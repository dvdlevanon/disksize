package main

import (
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
)

// Device is one row of block-device info: a whole disk or a partition.
type Device struct {
	Name        string
	SizeBytes   uint64
	IsPartition bool
	Parent      string
	MountPoint  string
	HasUsage    bool
	UsedPct     float64
}

// loadDevices enumerates block devices under /sys/class/block, cross
// references /proc/mounts to find mountpoints, and statfs()s each mounted
// one to get live usage. Only devices with a mounted, statfs-readable
// filesystem are returned - there's nothing to show for anything else
// (see formatRow's usage bar). The result is ordered: disks first
// (alphabetical), each immediately followed by its own partitions
// (alphanumeric order).
func loadDevices() []Device {
	entries, err := os.ReadDir("/sys/class/block")
	if err != nil {
		return nil
	}
	mounts := readMounts()

	var devs []Device
	for _, e := range entries {
		name := e.Name()

		if strings.HasPrefix(name, "dm-") {
			// Device-mapper devices (LVM, LUKS/crypt, ...) are just a view
			// onto other block devices, not physical storage of their own -
			// showing them alongside what backs them is redundant noise.
			continue
		}

		sizeData, err := os.ReadFile(filepath.Join("/sys/class/block", name, "size"))
		if err != nil {
			continue
		}
		sectors, err := strconv.ParseUint(strings.TrimSpace(string(sizeData)), 10, 64)
		if err != nil || sectors == 0 {
			// No media / zero-size device (empty card reader, unbacked
			// loop device, etc.) - nothing useful to show.
			continue
		}

		isPart := false
		if _, err := os.Stat(filepath.Join("/sys/class/block", name, "partition")); err == nil {
			isPart = true
		}

		parent := ""
		if isPart {
			if target, err := os.Readlink(filepath.Join("/sys/class/block", name)); err == nil {
				parent = filepath.Base(filepath.Dir(target))
			}
		}

		d := Device{
			Name:        name,
			SizeBytes:   sectors * 512,
			IsPartition: isPart,
			Parent:      parent,
		}
		if mnt, ok := mounts[name]; ok {
			d.MountPoint = mnt
			if pct, ok := statfsUsedPct(mnt); ok {
				d.HasUsage = true
				d.UsedPct = pct
			}
		}
		if !d.HasUsage {
			// Nothing mounted (or statfs failed) - no usage to show, so
			// no point listing it.
			continue
		}
		devs = append(devs, d)
	}

	return buildDeviceTree(devs)
}

// readMounts parses /proc/mounts into a map of block device name (e.g.
// "sda1", "dm-0") -> mountpoint, resolving /dev/mapper/* and other symlinks
// to their real device node first.
func readMounts() map[string]string {
	m := make(map[string]string)
	data, err := os.ReadFile("/proc/mounts")
	if err != nil {
		return m
	}
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		src, mnt := fields[0], unescapeOctal(fields[1])
		if !strings.HasPrefix(src, "/dev/") {
			continue
		}
		real, err := filepath.EvalSymlinks(src)
		if err != nil {
			real = src
		}
		name := filepath.Base(real)
		// First mount wins if a device is somehow listed twice.
		if _, exists := m[name]; !exists {
			m[name] = mnt
		}
	}
	return m
}

// unescapeOctal decodes the \NNN octal escapes /proc/mounts uses for
// spaces, tabs, newlines and backslashes in paths.
func unescapeOctal(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+3 < len(s) {
			if v, err := strconv.ParseUint(s[i+1:i+4], 8, 16); err == nil {
				b.WriteByte(byte(v))
				i += 3
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// statfsUsedPct returns the used-space percentage of the filesystem mounted
// at mountpoint, computed the way `df` does: used / (used + available),
// which accounts for space reserved for root.
func statfsUsedPct(mountpoint string) (pct float64, ok bool) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(mountpoint, &st); err != nil {
		return 0, false
	}
	used := st.Blocks - st.Bfree
	denom := used + st.Bavail
	if denom == 0 {
		return 0, true
	}
	return float64(used) / float64(denom) * 100, true
}

// buildDeviceTree orders disks alphabetically, each followed by its own
// partitions in natural (numeric-aware) order. Since loadDevices only keeps
// mounted devices, a partition's own disk is usually itself unmounted (and
// so absent from devs) - that's the common case, not an edge case: such
// partitions are "orphans" here and get appended at the end, grouped by
// parent name.
func buildDeviceTree(devs []Device) []Device {
	byParent := make(map[string][]Device)
	var disks []Device
	for _, d := range devs {
		if d.IsPartition && d.Parent != "" {
			byParent[d.Parent] = append(byParent[d.Parent], d)
		} else {
			disks = append(disks, d)
		}
	}
	sortDevicesNatural(disks)

	ordered := make([]Device, 0, len(devs))
	seen := make(map[string]bool)
	for _, disk := range disks {
		ordered = append(ordered, disk)
		parts := byParent[disk.Name]
		sortDevicesNatural(parts)
		ordered = append(ordered, parts...)
		seen[disk.Name] = true
	}

	var orphanParents []string
	for p := range byParent {
		if !seen[p] {
			orphanParents = append(orphanParents, p)
		}
	}
	sort.Slice(orphanParents, func(i, j int) bool { return naturalLess(orphanParents[i], orphanParents[j]) })
	for _, p := range orphanParents {
		parts := byParent[p]
		sortDevicesNatural(parts)
		ordered = append(ordered, parts...)
	}

	return ordered
}

func sortDevicesNatural(devs []Device) {
	sort.Slice(devs, func(i, j int) bool { return naturalLess(devs[i].Name, devs[j].Name) })
}

// naturalLess compares device names the way a human would: "sda2" before
// "sda10", not the other way around as plain string comparison would give.
func naturalLess(a, b string) bool {
	ai, bi := 0, 0
	for ai < len(a) && bi < len(b) {
		ac, bc := a[ai], b[bi]
		if isDigit(ac) && isDigit(bc) {
			as := ai
			for ai < len(a) && isDigit(a[ai]) {
				ai++
			}
			bs := bi
			for bi < len(b) && isDigit(b[bi]) {
				bi++
			}
			an := strings.TrimLeft(a[as:ai], "0")
			bn := strings.TrimLeft(b[bs:bi], "0")
			if len(an) != len(bn) {
				return len(an) < len(bn)
			}
			if an != bn {
				return an < bn
			}
			continue
		}
		if ac != bc {
			return ac < bc
		}
		ai++
		bi++
	}
	return len(a)-ai < len(b)-bi
}

func isDigit(b byte) bool { return b >= '0' && b <= '9' }
