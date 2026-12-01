package wsl

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const lxssKey = `Software\Microsoft\Windows\CurrentVersion\Lxss`

// Distro describes one registered WSL distribution.
type Distro struct {
	GUID        string
	Name        string
	BasePath    string
	VhdPath     string // empty for WSL1
	Version     int
	DefaultUID  uint32
	Flags       uint32
	RegState    uint32 // 1 = installed, others = installing/uninstalling
	PackageName string // Store package family, if installed from the Store
	Default     bool
	Running     bool

	// Size of the VHDX file (logical) and the space it really occupies on
	// disk (smaller if the file is sparse or NTFS-compressed). For WSL1 both
	// are the size of the rootfs folder, computed lazily.
	FileSize   int64
	OnDisk     int64
	Sparse     bool
	SizeLoaded bool
}

// StateString is a human readable state.
func (d Distro) StateString() string {
	switch {
	case d.RegState != 1:
		return "Installing"
	case d.Running:
		return "Running"
	default:
		return "Stopped"
	}
}

// FlagNames decodes the Lxss Flags bitmask.
func (d Distro) FlagNames() string {
	var f []string
	if d.Flags&1 != 0 {
		f = append(f, "interop")
	}
	if d.Flags&2 != 0 {
		f = append(f, "windows-PATH")
	}
	if d.Flags&4 != 0 {
		f = append(f, "drive-mount")
	}
	if len(f) == 0 {
		return "none"
	}
	return strings.Join(f, ", ")
}

// List reads all distributions from the registry and marks running ones.
func List(ctx context.Context) ([]Distro, error) {
	root, err := registry.OpenKey(registry.CURRENT_USER, lxssKey, registry.READ)
	if err != nil {
		if err == registry.ErrNotExist {
			return nil, nil
		}
		return nil, fmt.Errorf("open Lxss registry: %w", err)
	}
	defer root.Close()

	def, _, _ := root.GetStringValue("DefaultDistribution")
	subs, err := root.ReadSubKeyNames(-1)
	if err != nil {
		return nil, err
	}
	running := RunningNames(ctx)

	var out []Distro
	for _, guid := range subs {
		k, err := registry.OpenKey(root, guid, registry.READ)
		if err != nil {
			continue
		}
		d := Distro{GUID: guid}
		d.Name, _, _ = k.GetStringValue("DistributionName")
		d.BasePath, _, _ = k.GetStringValue("BasePath")
		d.BasePath = strings.TrimPrefix(d.BasePath, `\\?\`)
		d.PackageName, _, _ = k.GetStringValue("PackageFamilyName")
		v, _, _ := k.GetIntegerValue("Version")
		d.Version = int(v)
		uid, _, _ := k.GetIntegerValue("DefaultUid")
		d.DefaultUID = uint32(uid)
		fl, _, _ := k.GetIntegerValue("Flags")
		d.Flags = uint32(fl)
		st, _, _ := k.GetIntegerValue("State")
		d.RegState = uint32(st)
		if d.Version == 0 {
			// WSL2 is indicated by flag 8 on older builds.
			if d.Flags&8 != 0 {
				d.Version = 2
			} else {
				d.Version = 1
			}
		}
		if d.Version == 2 {
			vhd, _, err := k.GetStringValue("VhdFileName")
			if err != nil || vhd == "" {
				vhd = "ext4.vhdx"
			}
			d.VhdPath = filepath.Join(d.BasePath, vhd)
		}
		k.Close()
		if d.Name == "" {
			continue
		}
		d.Default = strings.EqualFold(guid, def)
		d.Running = running[strings.ToLower(d.Name)]
		if d.Version == 2 {
			d.FileSize, d.OnDisk, d.Sparse = fileSizes(d.VhdPath)
			d.SizeLoaded = true
		}
		out = append(out, d)
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	return out, nil
}

// RunningNames returns lower-cased names of running distributions.
func RunningNames(ctx context.Context) map[string]bool {
	res := map[string]bool{}
	out, err := Run(ctx, "--list", "--running", "--quiet")
	if err != nil {
		return res // non-zero exit when nothing is running
	}
	for _, l := range strings.Split(out, "\n") {
		l = strings.TrimSpace(l)
		if l != "" {
			res[strings.ToLower(l)] = true
		}
	}
	return res
}

var procGetCompressedFileSize = windows.NewLazySystemDLL("kernel32.dll").NewProc("GetCompressedFileSizeW")

// fileSizes returns the logical size, allocated size and sparse flag of a file.
func fileSizes(path string) (size, onDisk int64, sparse bool) {
	fi, err := os.Stat(path)
	if err != nil {
		return 0, 0, false
	}
	size = fi.Size()
	onDisk = size
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return
	}
	var high uint32
	low, _, e := procGetCompressedFileSize.Call(uintptr(unsafe.Pointer(p)), uintptr(unsafe.Pointer(&high)))
	if !(uint32(low) == 0xFFFFFFFF && e != windows.ERROR_SUCCESS) {
		onDisk = int64(high)<<32 | int64(uint32(low))
	}
	if attrs, err := windows.GetFileAttributes(p); err == nil {
		sparse = attrs&windows.FILE_ATTRIBUTE_SPARSE_FILE != 0
	}
	return
}

// DirSize walks a directory and sums file sizes (used for WSL1 and for
// reporting leftovers before deletion). Errors are ignored.
func DirSize(dir string) (total int64, files int) {
	_ = filepath.WalkDir(dir, func(_ string, de fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if !de.IsDir() {
			if fi, err := de.Info(); err == nil {
				total += fi.Size()
				files++
			}
		}
		return nil
	})
	return
}

// FreeSpace returns free bytes available to the user on the volume holding path.
func FreeSpace(path string) (free, total uint64, err error) {
	for p := path; p != ""; p = filepath.Dir(p) {
		if _, e := os.Stat(p); e == nil {
			path = p
			break
		}
		if filepath.Dir(p) == p {
			break
		}
	}
	ptr, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return 0, 0, err
	}
	var avail, tot, totFree uint64
	err = windows.GetDiskFreeSpaceEx(ptr, &avail, &tot, &totFree)
	return avail, tot, err
}

// InsideUsage returns used and total bytes of the root filesystem as seen
// from inside a running distro.
func InsideUsage(ctx context.Context, name string) (used, total int64, err error) {
	out, err := ScriptOutput(ctx, name, "root", "df -kP / | tail -n 1\n")
	if err != nil {
		return 0, 0, err
	}
	f := strings.Fields(out)
	if len(f) < 4 {
		return 0, 0, fmt.Errorf("unexpected df output: %q", out)
	}
	t, _ := strconv.ParseInt(f[1], 10, 64)
	u, _ := strconv.ParseInt(f[2], 10, 64)
	return u * 1024, t * 1024, nil
}

// SetDefaultUID writes DefaultUid for a distro directly (used to restore it
// after re-importing a distribution).
func SetDefaultUID(guidOrName string, uid uint32) error {
	root, err := registry.OpenKey(registry.CURRENT_USER, lxssKey, registry.READ)
	if err != nil {
		return err
	}
	defer root.Close()
	subs, _ := root.ReadSubKeyNames(-1)
	for _, g := range subs {
		k, err := registry.OpenKey(root, g, registry.READ|registry.SET_VALUE)
		if err != nil {
			continue
		}
		n, _, _ := k.GetStringValue("DistributionName")
		if strings.EqualFold(g, guidOrName) || strings.EqualFold(n, guidOrName) {
			err = k.SetDWordValue("DefaultUid", uid)
			k.Close()
			return err
		}
		k.Close()
	}
	return fmt.Errorf("distribution %s not found in registry", guidOrName)
}
