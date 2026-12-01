package wsl

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

var nameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

// ValidateName checks a new distribution name against WSL rules and the
// list of existing distributions.
func ValidateName(name string, existing []Distro) error {
	if !nameRe.MatchString(name) {
		return fmt.Errorf("use letters, digits, '.', '_' or '-' only")
	}
	for _, d := range existing {
		if strings.EqualFold(d.Name, name) {
			return fmt.Errorf("a distribution named %q already exists", d.Name)
		}
	}
	return nil
}

func Terminate(ctx context.Context, name string) error {
	_, err := Run(ctx, "--terminate", name)
	return err
}

// StopAndWait terminates a distro and waits until WSL reports it stopped,
// plus a short grace period: the VM releases the VHDX asynchronously.
func StopAndWait(ctx context.Context, name string) {
	_ = Terminate(ctx, name)
	for i := 0; i < 30 && RunningNames(ctx)[strings.ToLower(name)]; i++ {
		sleep(ctx, 500*time.Millisecond)
	}
	sleep(ctx, time.Second)
}

func sleep(ctx context.Context, d time.Duration) {
	select {
	case <-ctx.Done():
	case <-time.After(d):
	}
}

// ErrDiskBusy means the VHDX is still attached to the WSL VM. Terminating
// the distro is not always enough; only `wsl --shutdown` releases it.
var ErrDiskBusy = errors.New("the virtual disk is still held by the WSL VM; it is released by `wsl --shutdown` (stops all distributions)")

// AllowShutdown controls what retryBusy does when the disk stays busy.
type AllowShutdown bool

func isBusy(err error) bool {
	return err != nil && strings.Contains(err.Error(), "SHARING_VIOLATION")
}

// retryBusy retries fn while WSL reports the disk as in use, optionally
// shutting WSL down as a last resort.
func retryBusy(ctx context.Context, shutdown AllowShutdown, onLine func(string), fn func() error) error {
	var err error
	for i := 0; i < 3; i++ {
		if err = fn(); !isBusy(err) {
			return err
		}
		onLine("disk still in use, retrying…")
		sleep(ctx, 2*time.Second)
	}
	if !shutdown {
		return ErrDiskBusy
	}
	onLine("shutting down WSL to release the disk")
	if err := Shutdown(ctx); err != nil {
		return err
	}
	sleep(ctx, 2*time.Second)
	if err = fn(); isBusy(err) {
		return ErrDiskBusy
	}
	return err
}

func Shutdown(ctx context.Context) error {
	_, err := Run(ctx, "--shutdown")
	return err
}

func SetDefault(ctx context.Context, name string) error {
	_, err := Run(ctx, "--set-default", name)
	return err
}

func SetSparse(ctx context.Context, name string, on bool, shutdown AllowShutdown) error {
	v := "false"
	if on {
		v = "true"
	}
	StopAndWait(ctx, name)
	return retryBusy(ctx, shutdown, func(string) {}, func() error {
		_, err := Run(ctx, "--manage", name, "--set-sparse", v)
		return err
	})
}

func Unregister(ctx context.Context, name string) error {
	_, err := Run(ctx, "--unregister", name)
	return err
}

// Export formats supported by wsl --export.
var ExportFormats = []string{"tar", "tar.gz", "tar.xz", "vhd"}

// ExportExt returns the file extension for an export format.
func ExportExt(format string) string {
	if format == "vhd" {
		return ".vhdx"
	}
	return "." + format
}

func Export(ctx context.Context, name, file, format string, onLine func(string)) error {
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	return RunStream(ctx, nil, onLine, "--export", name, file, "--format", format)
}

// IsVHD reports whether a file looks like a VHD/VHDX image by extension.
func IsVHD(file string) bool {
	e := strings.ToLower(filepath.Ext(file))
	return e == ".vhdx" || e == ".vhd"
}

func Import(ctx context.Context, name, dir, file string, version int, onLine func(string)) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	args := []string{"--import", name, dir, file}
	if IsVHD(file) {
		args = append(args, "--vhd")
	} else if version != 0 {
		args = append(args, "--version", fmt.Sprint(version))
	}
	return RunStream(ctx, nil, onLine, args...)
}

// CheckTargetDir verifies that dir can receive a distribution: it must not
// exist yet or be empty.
func CheckTargetDir(dir string) error {
	if dir == "" {
		return fmt.Errorf("location is required")
	}
	if !filepath.IsAbs(dir) {
		return fmt.Errorf("use an absolute path, e.g. D:\\WSL\\name")
	}
	ents, err := os.ReadDir(dir)
	if err == nil && len(ents) > 0 {
		return fmt.Errorf("folder is not empty")
	}
	if err == nil {
		return nil
	}
	if os.IsNotExist(err) {
		return nil
	}
	return err
}

// Move relocates a distribution's files. WSL2 uses the native
// `wsl --manage --move`; WSL1 falls back to export/unregister/import.
func Move(ctx context.Context, d Distro, dir string, shutdown AllowShutdown, onLine func(string)) error {
	if err := CheckTargetDir(dir); err != nil {
		return err
	}
	StopAndWait(ctx, d.Name)
	if d.Version == 2 {
		if err := os.MkdirAll(filepath.Dir(dir), 0o755); err != nil {
			return err
		}
		return retryBusy(ctx, shutdown, onLine, func() error {
			return RunStream(ctx, nil, onLine, "--manage", d.Name, "--move", dir)
		})
	}
	// WSL1: export → unregister → import → restore settings.
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp := filepath.Join(filepath.Dir(dir), "."+d.Name+"-move.tar")
	onLine("Exporting to " + tmp)
	if err := Export(ctx, d.Name, tmp, "tar", onLine); err != nil {
		return err
	}
	defer os.Remove(tmp)
	onLine("Unregistering old copy")
	if err := Unregister(ctx, d.Name); err != nil {
		return err
	}
	onLine("Importing into " + dir)
	if err := Import(ctx, d.Name, dir, tmp, 1, onLine); err != nil {
		return fmt.Errorf("import failed, the export is kept at %s: %w", tmp, err)
	}
	_ = SetDefaultUID(d.Name, d.DefaultUID)
	if d.Default {
		_ = SetDefault(ctx, d.Name)
	}
	return nil
}

// OnlineDistro is an entry of `wsl --list --online`.
type OnlineDistro struct {
	Name, Friendly string
}

// ListOnline returns the Microsoft distribution catalog.
func ListOnline(ctx context.Context) ([]OnlineDistro, error) {
	out, err := Run(ctx, "--list", "--online")
	if err != nil {
		return nil, err
	}
	var res []OnlineDistro
	header := false
	for _, l := range strings.Split(out, "\n") {
		l = strings.TrimRight(l, " \t")
		if !header {
			if strings.HasPrefix(strings.TrimSpace(l), "NAME") && strings.Contains(l, "FRIENDLY") {
				header = true
			}
			continue
		}
		f := strings.Fields(l)
		if len(f) < 1 {
			continue
		}
		res = append(res, OnlineDistro{Name: f[0], Friendly: strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(l), f[0]))})
	}
	if len(res) == 0 {
		return nil, fmt.Errorf("could not parse catalog:\n%s", out)
	}
	return res, nil
}

// InstallOnlineCmd builds the interactive command for installing a catalog
// distribution with a custom name and location.
func InstallOnlineArgs(name, newName, location string) []string {
	args := []string{"--install", name}
	if newName != "" {
		args = append(args, "--name", newName)
	}
	if location != "" {
		args = append(args, "--location", location)
	}
	return args
}

// RemoveLeftovers deletes a distribution folder after unregistering. It
// refuses obviously dangerous paths.
func RemoveLeftovers(dir string) error {
	dir = filepath.Clean(dir)
	if dir == "" || dir == "." || filepath.Dir(dir) == dir {
		return fmt.Errorf("refusing to delete %q", dir)
	}
	home, _ := os.UserHomeDir()
	for _, p := range []string{home, os.Getenv("SystemRoot"), os.Getenv("ProgramFiles"), os.Getenv("LOCALAPPDATA"), os.Getenv("APPDATA")} {
		if p != "" && strings.EqualFold(filepath.Clean(p), dir) {
			return fmt.Errorf("refusing to delete %q", dir)
		}
	}
	if _, err := os.Stat(dir); os.IsNotExist(err) {
		return nil
	}
	return os.RemoveAll(dir)
}

// DefaultRoot guesses where the user keeps distributions: the most common
// parent folder of existing ones, or %USERPROFILE%\WSL.
func DefaultRoot(ds []Distro) string {
	count := map[string]int{}
	orig := map[string]string{}
	for _, d := range ds {
		if d.BasePath == "" || d.PackageName != "" {
			continue
		}
		p := filepath.Dir(filepath.Clean(d.BasePath))
		k := strings.ToLower(p)
		count[k]++
		if _, ok := orig[k]; !ok {
			orig[k] = p
		}
	}
	best, bestN := "", 0
	for k, n := range count {
		if n > bestN || (n == bestN && k < best) {
			best, bestN = k, n
		}
	}
	if best != "" {
		return orig[best]
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, "WSL")
}
