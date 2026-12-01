package tui

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/huh"

	"wslconfigurator/internal/catalog"
	"wslconfigurator/internal/setup"
	"wslconfigurator/internal/wsl"
)

// ----------------------------------------------------------------- install

func (m *Model) flowInstall() tea.Cmd {
	srcs := catalog.Sources()
	descs := map[string]string{
		"ms":     "Microsoft's catalog via `wsl --install`. These are full WSL images (Ubuntu, Debian, Kali, openSUSE, Fedora, Arch...) with their own first-run setup. Bigger, but the most \"official\" route.",
		"custom": "Import a rootfs you already have (.tar / .tar.gz / .tar.xz / .wsl), download one from a URL, or pull any Docker Hub image (repo:tag). Press h on the main screen for where to get them.",
	}
	var opts []huh.Option[string]
	for _, s := range srcs {
		opts = append(opts, huh.NewOption(s.Title, s.ID))
		descs[s.ID] = s.Desc
	}
	opts = append(opts,
		huh.NewOption("Microsoft catalog (wsl --install)", "ms"),
		huh.NewOption("Local file, URL or any Docker Hub image", "custom"),
	)
	choice := srcs[0].ID
	f := huh.NewForm(huh.NewGroup(
		huh.NewSelect[string]().Title("Where should the new distribution come from?").
			Options(opts...).Value(&choice),
		huh.NewNote().TitleFunc(func() string { return "About this source" }, &choice).
			DescriptionFunc(func() string { return descs[choice] }, &choice),
	))
	return m.showForm("new distribution", f, func(m *Model) tea.Cmd {
		switch choice {
		case "ms":
			return m.flowMSCatalog()
		case "custom":
			return m.flowCustom()
		}
		var src catalog.Source
		for _, s := range srcs {
			if s.ID == choice {
				src = s
			}
		}
		var imgs []catalog.Image
		return m.startTask("Loading "+src.Title, func(ctx context.Context, r *reporter) error {
			r.Status("Fetching image list")
			var err error
			imgs, err = src.List(ctx)
			return err
		}, func(m *Model) tea.Cmd { return m.pickImage(imgs) })
	})
}

func (m *Model) pickImage(imgs []catalog.Image) tea.Cmd {
	if len(imgs) == 0 {
		return flashAfter("No images found")
	}
	var opts []huh.Option[int]
	for i, im := range imgs {
		label := fmt.Sprintf("%-36s %10s", trunc(im.Title, 36), im.Size)
		if im.Systemd {
			label += "  systemd"
		}
		opts = append(opts, huh.NewOption(label, i))
	}
	idx := 0
	f := huh.NewForm(huh.NewGroup(
		huh.NewSelect[int]().Title("Choose an image").Description("type / to filter").
			Options(opts...).Value(&idx).Height(min(len(opts)+2, max(6, m.h-14))),
		huh.NewNote().TitleFunc(func() string { return "Source" }, &idx).
			DescriptionFunc(func() string { return imgs[idx].Note }, &idx),
	))
	return m.showForm("choose image", f, func(m *Model) tea.Cmd { return m.installForm(imgs[idx]) })
}

var slugRe = regexp.MustCompile(`[A-Za-z0-9.]+`)

func (m *Model) suggestName(title string) string {
	words := slugRe.FindAllString(title, -1)
	if len(words) > 3 {
		words = words[:3]
	}
	base := strings.Trim(strings.Join(words, "-"), ".-")
	if base == "" {
		base = "distro"
	}
	name := base
	for i := 2; wsl.ValidateName(name, m.distros) != nil; i++ {
		name = fmt.Sprintf("%s-%d", base, i)
	}
	return name
}

func defaultUser() string {
	u := strings.ToLower(os.Getenv("USERNAME"))
	u = regexp.MustCompile(`[^a-z0-9_-]`).ReplaceAllString(u, "")
	if setup.ValidateUser(u) != nil {
		return "user"
	}
	return u
}

func (m *Model) installForm(img catalog.Image) tea.Cmd {
	root := wsl.DefaultRoot(m.distros)
	name := m.suggestName(img.Title)
	loc := ""
	o := &setup.Options{User: defaultUser(), Sudo: true, Tools: true, Systemd: img.Systemd}
	setDef := len(m.distros) == 0
	location := func() string {
		if strings.TrimSpace(loc) != "" {
			return strings.TrimSpace(loc)
		}
		return filepath.Join(root, name)
	}
	f := huh.NewForm(append([]*huh.Group{
		huh.NewGroup(
			huh.NewNote().Title(img.Title).Description(img.Note),
			huh.NewInput().Title("Distribution name").Value(&name).
				Validate(func(s string) error { return wsl.ValidateName(s, m.distros) }),
			huh.NewInput().Title("Install location").Value(&loc).
				DescriptionFunc(func() string { return "Leave empty for " + filepath.Join(root, name) }, &name).
				Validate(func(string) error { return wsl.CheckTargetDir(location()) }),
			huh.NewConfirm().Title("Make it the default distribution?").Value(&setDef),
		),
	}, setupGroups(o)...)...)
	return m.showForm("install "+img.Title, f, func(m *Model) tea.Cmd {
		dir := location()
		cmd := m.startTask("Installing "+name, func(ctx context.Context, r *reporter) error {
			file, temp, err := img.Prepare(ctx, catalog.CacheDir(), r)
			if err != nil {
				return err
			}
			if temp {
				defer os.Remove(file)
			}
			r.Status("Importing into " + dir)
			if err := wsl.Import(ctx, name, dir, file, 2, r.Line); err != nil {
				return fmt.Errorf("import: %w", err)
			}
			r.Status("First-boot setup")
			if err := setup.Run(ctx, name, *o, r.Line); err != nil {
				return fmt.Errorf("%s was imported, but setup failed (you can fix it from a shell or delete it): %w", name, err)
			}
			if setDef {
				_ = wsl.SetDefault(ctx, name)
			}
			return nil
		}, nil)
		m.task.summary = fmt.Sprintf("Installed %s in %s. Start it with: wsl -d %s  (or select it and press enter)", name, dir, name)
		return cmd
	})
}

// setupGroups are the form pages for first-boot setup options.
func setupGroups(o *setup.Options) []*huh.Group {
	pass2 := ""
	return []*huh.Group{
		huh.NewGroup(
			huh.NewInput().Title("Linux user name").Description("Leave empty to keep using root").
				Value(&o.User).Validate(setup.ValidateUser),
			huh.NewInput().Title("Password").Description("Leave empty for passwordless sudo (account password locked)").
				EchoMode(huh.EchoModePassword).Value(&o.Password),
			huh.NewInput().Title("Repeat password").EchoMode(huh.EchoModePassword).Value(&pass2).
				Validate(func(s string) error {
					if s != o.Password {
						return fmt.Errorf("passwords do not match")
					}
					return nil
				}),
		),
		huh.NewGroup(
			huh.NewConfirm().Title("Install sudo and allow the user to use it?").Value(&o.Sudo),
			huh.NewConfirm().Title("Install basic tools?").Description("ca-certificates curl nano less bash-completion").Value(&o.Tools),
			huh.NewConfirm().Title("Enable systemd?").Description("Installs systemd if the image lacks it (heavier, needed for services/snap)").Value(&o.Systemd),
			huh.NewInput().Title("Extra packages (optional)").Description("space separated, e.g. git build-essential").Value(&o.ExtraPackage),
		),
	}
}

// flowConfigure re-runs the first-boot setup on an existing distribution,
// e.g. after the network was fixed or to add a user.
func (m *Model) flowConfigure(d wsl.Distro) tea.Cmd {
	o := &setup.Options{User: defaultUser(), Sudo: true, Tools: true}
	intro := huh.NewGroup(huh.NewNote().Title("Setup " + d.Name).Description(
		"Runs the first-boot setup again as root: package index, sudo, tools, user,\n/etc/wsl.conf (the old one is kept as wsl.conf.bak). Existing users are left alone.\nThe distribution will be restarted."))
	f := huh.NewForm(append([]*huh.Group{intro}, setupGroups(o)...)...)
	return m.showForm("setup "+d.Name, f, func(m *Model) tea.Cmd {
		delete(m.inside, d.Name)
		cmd := m.startTask("Setting up "+d.Name, func(ctx context.Context, r *reporter) error {
			return setup.Run(ctx, d.Name, *o, r.Line)
		}, nil)
		m.task.summary = "Setup finished - check the log above for WARNING lines"
		return cmd
	})
}

func (m *Model) flowCustom() tea.Cmd {
	kind := "file"
	val, sha := "", ""
	f := huh.NewForm(
		huh.NewGroup(
			huh.NewSelect[string]().Title("What do you have?").Options(
				huh.NewOption("A rootfs file on disk (.tar, .tar.gz, .tar.xz, .wsl)", "file"),
				huh.NewOption("A download URL of a rootfs tarball", "url"),
				huh.NewOption("A Docker Hub image (repo:tag)", "docker"),
			).Value(&kind),
		),
		huh.NewGroup(
			huh.NewInput().TitleFunc(func() string {
				switch kind {
				case "url":
					return "URL"
				case "docker":
					return "Image, e.g. debian:trixie-slim or rockylinux/rockylinux:10-minimal"
				}
				return "Path to the rootfs file"
			}, &kind).Value(&val).Validate(func(s string) error {
				s = strings.Trim(strings.TrimSpace(s), `"`)
				switch kind {
				case "url":
					if !strings.HasPrefix(s, "http://") && !strings.HasPrefix(s, "https://") {
						return fmt.Errorf("must start with https://")
					}
				case "docker":
					_, _, err := catalog.ParseDockerRef(s)
					return err
				default:
					return checkRootfsFile(s)
				}
				return isoCheck(s)
			}),
			huh.NewInput().Title("SHA256 (optional)").Value(&sha),
		),
	)
	return m.showForm("custom image", f, func(m *Model) tea.Cmd {
		v := strings.Trim(strings.TrimSpace(val), `"`)
		var img catalog.Image
		switch kind {
		case "url":
			img = catalog.CustomURL(v, strings.TrimSpace(sha))
		case "docker":
			repo, tag, _ := catalog.ParseDockerRef(v)
			img = catalog.DockerImage(repo, tag, "", "")
		default:
			img = catalog.Image{Title: filepath.Base(v), Note: v, Prepare: func(context.Context, string, catalog.Progress) (string, bool, error) {
				return v, false, nil
			}}
		}
		return m.installForm(img)
	})
}

func isoCheck(s string) error {
	if strings.HasSuffix(strings.ToLower(s), ".iso") {
		return fmt.Errorf("installer ISOs cannot be imported into WSL - you need a rootfs tarball (press h on the main screen for hints)")
	}
	return nil
}

func checkRootfsFile(s string) error {
	if err := isoCheck(s); err != nil {
		return err
	}
	fi, err := os.Stat(s)
	if err != nil {
		return fmt.Errorf("file not found")
	}
	if fi.IsDir() {
		return fmt.Errorf("that is a folder, expected a file")
	}
	return nil
}

func (m *Model) flowMSCatalog() tea.Cmd {
	var list []wsl.OnlineDistro
	return m.startTask("Loading Microsoft catalog", func(ctx context.Context, r *reporter) error {
		r.Status("wsl --list --online")
		var err error
		list, err = wsl.ListOnline(ctx)
		return err
	}, func(m *Model) tea.Cmd {
		var opts []huh.Option[int]
		for i, d := range list {
			opts = append(opts, huh.NewOption(fmt.Sprintf("%-30s %s", d.Name, d.Friendly), i))
		}
		idx := 0
		name, loc := "", ""
		root := wsl.DefaultRoot(m.distros)
		f := huh.NewForm(
			huh.NewGroup(huh.NewSelect[int]().Title("Microsoft catalog").Options(opts...).Value(&idx).
				Height(min(len(opts)+2, max(6, m.h-10)))),
			huh.NewGroup(
				huh.NewInput().Title("Distribution name").
					DescriptionFunc(func() string { return "Leave empty for " + list[idx].Name }, &idx).
					Value(&name).Validate(func(s string) error {
					if s == "" {
						s = list[idx].Name
					}
					return wsl.ValidateName(s, m.distros)
				}),
				huh.NewInput().Title("Install location").
					Description("Leave empty for "+root+`\<name>`+"; type 'wsl' for the WSL default").Value(&loc),
			),
		)
		return m.showForm("Microsoft catalog", f, func(m *Model) tea.Cmd {
			n := strings.TrimSpace(name)
			if n == "" {
				n = list[idx].Name
			}
			l := strings.TrimSpace(loc)
			switch {
			case strings.EqualFold(l, "wsl"):
				l = ""
			case l == "":
				l = filepath.Join(root, n)
			}
			if l != "" {
				if err := wsl.CheckTargetDir(l); err != nil {
					return flashAfter("Location: " + err.Error())
				}
			}
			c := wsl.Interactive(wsl.InstallOnlineArgs(list[idx].Name, n, l)...)
			return tea.ExecProcess(c, func(err error) tea.Msg {
				if err != nil {
					prog.Send(reloadMsg{})
					return flashMsg("wsl --install: " + err.Error())
				}
				return reloadMsg{}
			})
		})
	})
}

// ------------------------------------------------------------------ import

func (m *Model) flowImport() tea.Cmd {
	file, name, loc := "", "", ""
	setDef := false
	root := wsl.DefaultRoot(m.distros)
	nameFromFile := func() string {
		b := filepath.Base(strings.Trim(strings.TrimSpace(file), `"`))
		for _, ext := range []string{".tar.gz", ".tar.xz", ".tar", ".vhdx", ".vhd", ".wsl", ".tgz"} {
			if strings.HasSuffix(strings.ToLower(b), ext) {
				b = b[:len(b)-len(ext)]
				break
			}
		}
		b = regexp.MustCompile(`-\d{8}(-\d{4,6})?$`).ReplaceAllString(b, "") // strip export date
		return m.suggestName(b)
	}
	f := huh.NewForm(
		huh.NewGroup(
			huh.NewNote().Title("Import a distribution").Description("From a backup made with export (tar, tar.gz, tar.xz, vhdx) or any rootfs tarball.\nUsers and settings inside the archive are kept."),
			huh.NewInput().Title("File").Value(&file).Validate(func(s string) error {
				return checkRootfsFile(strings.Trim(strings.TrimSpace(s), `"`))
			}),
		),
		huh.NewGroup(
			huh.NewInput().Title("Distribution name").
				DescriptionFunc(func() string { return "Leave empty for " + nameFromFile() }, &file).
				Value(&name).Validate(func(s string) error {
				if s == "" {
					return nil
				}
				return wsl.ValidateName(s, m.distros)
			}),
			huh.NewInput().Title("Install location").
				DescriptionFunc(func() string {
					n := name
					if n == "" {
						n = nameFromFile()
					}
					return "Leave empty for " + filepath.Join(root, n)
				}, &name).Value(&loc),
			huh.NewConfirm().Title("Make it the default distribution?").Value(&setDef),
		),
	)
	return m.showForm("import", f, func(m *Model) tea.Cmd {
		src := strings.Trim(strings.TrimSpace(file), `"`)
		n := strings.TrimSpace(name)
		if n == "" {
			n = nameFromFile()
		}
		dir := strings.TrimSpace(loc)
		if dir == "" {
			dir = filepath.Join(root, n)
		}
		if err := wsl.CheckTargetDir(dir); err != nil {
			return flashAfter("Location " + dir + ": " + err.Error())
		}
		cmd := m.startTask("Importing "+n, func(ctx context.Context, r *reporter) error {
			r.Status("wsl --import " + n + " " + dir + " " + src)
			if err := wsl.Import(ctx, n, dir, src, 2, r.Line); err != nil {
				return err
			}
			if setDef {
				return wsl.SetDefault(ctx, n)
			}
			return nil
		}, nil)
		m.task.summary = fmt.Sprintf("Imported %s into %s", n, dir)
		return cmd
	})
}

// ------------------------------------------------------------------ export

func (m *Model) flowExport(d wsl.Distro) tea.Cmd {
	format := "tar.gz"
	path := ""
	stop := true
	home, _ := os.UserHomeDir()
	def := func() string {
		return filepath.Join(home, "WSL-backups", d.Name+"-"+time.Now().Format("20060102")+wsl.ExportExt(format))
	}
	fdesc := map[string]string{
		"tar":    "Plain tar. Fastest, largest file.",
		"tar.gz": "gzip-compressed tar. Good balance (recommended).",
		"tar.xz": "xz-compressed tar. Smallest file, slowest.",
		"vhd":    "Copy of the ext4 virtual disk (.vhdx). Exact clone, imports fastest, size = VHDX size.",
	}
	var opts []huh.Option[string]
	for _, f := range wsl.ExportFormats {
		opts = append(opts, huh.NewOption(f, f))
	}
	fields := []huh.Field{
		huh.NewSelect[string]().Title("Export format").Options(opts...).Value(&format).
			DescriptionFunc(func() string { return fdesc[format] }, &format),
		huh.NewInput().Title("Save to").Value(&path).
			DescriptionFunc(func() string { return "Leave empty for " + def() }, &format).
			Validate(func(s string) error {
				s = strings.Trim(strings.TrimSpace(s), `"`)
				if s == "" {
					return nil
				}
				if !filepath.IsAbs(s) {
					return fmt.Errorf("use an absolute path")
				}
				if _, err := os.Stat(s); err == nil {
					return fmt.Errorf("file already exists")
				}
				return nil
			}),
	}
	if d.Running {
		fields = append(fields, huh.NewConfirm().Title(d.Name+" is running. Terminate it first for a consistent snapshot?").Value(&stop))
	}
	f := huh.NewForm(huh.NewGroup(fields...))
	return m.showForm("export "+d.Name, f, func(m *Model) tea.Cmd {
		out := strings.Trim(strings.TrimSpace(path), `"`)
		if out == "" {
			out = def()
		}
		cmd := m.startTask("Exporting "+d.Name, func(ctx context.Context, r *reporter) error {
			if d.Running && stop {
				r.Status("Terminating " + d.Name)
				wsl.StopAndWait(ctx, d.Name)
			}
			r.Status("Writing " + out)
			done := make(chan struct{})
			go func() {
				t := time.NewTicker(500 * time.Millisecond)
				defer t.Stop()
				for {
					select {
					case <-done:
						return
					case <-t.C:
						if fi, err := os.Stat(out); err == nil {
							r.Bytes(fi.Size(), -1)
						}
					}
				}
			}()
			err := wsl.Export(ctx, d.Name, out, format, r.Line)
			close(done)
			if err != nil {
				return err
			}
			if fi, err := os.Stat(out); err == nil {
				r.Line(fmt.Sprintf("Saved %s (%s)", out, catalog.Human(fi.Size())))
			}
			return nil
		}, nil)
		m.task.summary = "Backup saved to " + out + "\nRestore it with i (import) on the main screen."
		return cmd
	})
}

// ------------------------------------------------------------------ delete

func (m *Model) flowDelete(d wsl.Distro) tea.Cmd {
	typed := ""
	removeDir := true
	var info strings.Builder
	fmt.Fprintf(&info, "Unregistering deletes the distribution and its virtual disk permanently.\n\n")
	if d.VhdPath != "" {
		fmt.Fprintf(&info, "Disk image: %s (%s)\n", d.VhdPath, catalog.Human(d.OnDisk))
	}
	total, files := wsl.DirSize(d.BasePath)
	fmt.Fprintf(&info, "Folder:     %s (%d files, %s)\n", d.BasePath, files, catalog.Human(total))
	var others []string
	if ents, err := os.ReadDir(d.BasePath); err == nil {
		for _, e := range ents {
			if d.VhdPath == "" || !strings.EqualFold(e.Name(), filepath.Base(d.VhdPath)) {
				others = append(others, e.Name())
			}
		}
	}
	if len(others) > 0 {
		shown := others
		if len(shown) > 6 {
			shown = append(shown[:6:6], "…")
		}
		fmt.Fprintf(&info, "Other files in the folder: %s\n", strings.Join(shown, ", "))
	}
	// Never remove a folder that contains another distribution.
	shared := ""
	for _, o := range m.distros {
		if o.Name != d.Name && isWithin(o.BasePath, d.BasePath) {
			shared = o.Name
		}
	}
	if d.PackageName != "" {
		fmt.Fprintf(&info, "\nInstalled from the Store (%s): the app entry stays in Settings → Apps and can be removed there.\n", d.PackageName)
	}
	fields := []huh.Field{
		huh.NewNote().Title("Delete " + d.Name + "?").Description(info.String()),
		huh.NewInput().Title("Type the distribution name to confirm").Value(&typed).Validate(func(s string) error {
			if s != d.Name {
				return fmt.Errorf("type %s exactly", d.Name)
			}
			return nil
		}),
	}
	if shared != "" {
		removeDir = false
		fields = append(fields, huh.NewNote().Description("The folder also contains distribution "+shared+", so it will be kept."))
	} else if _, err := os.Stat(d.BasePath); err == nil {
		fields = append(fields, huh.NewConfirm().Title("Also delete the folder "+d.BasePath+" with everything left in it?").Value(&removeDir))
	} else {
		removeDir = false
	}
	f := huh.NewForm(huh.NewGroup(fields...))
	return m.showForm("delete "+d.Name, f, func(m *Model) tea.Cmd {
		delete(m.inside, d.Name)
		cmd := m.startTask("Deleting "+d.Name, func(ctx context.Context, r *reporter) error {
			r.Status("Terminating")
			wsl.StopAndWait(ctx, d.Name)
			r.Status("wsl --unregister " + d.Name)
			if err := wsl.Unregister(ctx, d.Name); err != nil {
				return err
			}
			r.Line("Unregistered " + d.Name)
			if removeDir {
				r.Status("Removing " + d.BasePath)
				if err := wsl.RemoveLeftovers(d.BasePath); err != nil {
					return fmt.Errorf("unregistered, but could not remove folder: %w", err)
				}
				r.Line("Removed " + d.BasePath)
			} else if left, n := wsl.DirSize(d.BasePath); n > 0 {
				r.Line(fmt.Sprintf("Kept %s (%d files, %s)", d.BasePath, n, catalog.Human(left)))
			}
			return nil
		}, nil)
		m.task.summary = d.Name + " deleted"
		return cmd
	})
}

func isWithin(p, dir string) bool {
	p, dir = strings.ToLower(filepath.Clean(p)), strings.ToLower(filepath.Clean(dir))
	return p == dir || strings.HasPrefix(p, dir+string(filepath.Separator))
}

// -------------------------------------------------------------------- move

func (m *Model) flowMove(d wsl.Distro) tea.Cmd {
	dest := ""
	allow := false
	need := d.OnDisk
	if d.Version == 1 {
		need = m.wsl1[d.Name] * 2
	}
	desc := fmt.Sprintf("Current: %s\nNeeds about %s free on the target drive.", d.BasePath, catalog.Human(need))
	if d.Running {
		desc += "\nThe distribution will be terminated."
	}
	if d.Version == 1 {
		desc += "\nWSL1: moved via export → unregister → import (default user is restored)."
	}
	fields := []huh.Field{
		huh.NewNote().Title("Move " + d.Name).Description(desc),
		huh.NewInput().Title("New folder").Description("Must not exist or be empty, e.g. D:\\WSL\\" + d.Name).Value(&dest).
			Validate(func(s string) error {
				s = strings.Trim(strings.TrimSpace(s), `"`)
				if err := wsl.CheckTargetDir(s); err != nil {
					return err
				}
				if isWithin(s, d.BasePath) || isWithin(d.BasePath, s) {
					return fmt.Errorf("must be outside the current folder")
				}
				if free, _, err := wsl.FreeSpace(s); err == nil && int64(free) < need {
					return fmt.Errorf("only %s free on that drive", catalog.Human(int64(free)))
				}
				return nil
			}),
	}
	if d.Version == 2 {
		fields = append(fields, m.shutdownField(d, &allow))
	}
	f := huh.NewForm(huh.NewGroup(fields...))
	return m.showForm("move "+d.Name, f, func(m *Model) tea.Cmd {
		to := filepath.Clean(strings.Trim(strings.TrimSpace(dest), `"`))
		cmd := m.startTask("Moving "+d.Name, func(ctx context.Context, r *reporter) error {
			r.Status("Moving to " + to + " (this copies the whole disk image)")
			stopPoll := pollDir(to, d.FileSize, r)
			err := wsl.Move(ctx, d, to, wsl.AllowShutdown(allow), r.Line)
			stopPoll()
			if err != nil {
				return err
			}
			if os.Remove(d.BasePath) == nil { // only succeeds if empty
				r.Line("Removed empty old folder " + d.BasePath)
			}
			return nil
		}, nil)
		m.task.summary = d.Name + " now lives in " + to
		return cmd
	})
}

// shutdownField asks whether a full `wsl --shutdown` is acceptable when the
// VM keeps the disk attached after the distro is terminated.
func (m *Model) shutdownField(d wsl.Distro, allow *bool) huh.Field {
	var others []string
	for _, o := range m.distros {
		if o.Running && o.Name != d.Name {
			others = append(others, o.Name)
		}
	}
	desc := "WSL sometimes keeps the disk attached to its VM after a terminate. Only a full\nshutdown releases it."
	if len(others) > 0 {
		desc += " Running now and would be stopped: " + strings.Join(others, ", ")
	} else {
		desc += " No other distributions are running."
	}
	*allow = len(others) == 0
	return huh.NewConfirm().Title("Allow `wsl --shutdown` if the disk is busy?").Description(desc).Value(allow)
}

// pollDir reports the growing size of dir while a long copy runs.
func pollDir(dir string, total int64, r *reporter) func() {
	if total <= 0 {
		total = -1
	}
	done := make(chan struct{})
	go func() {
		t := time.NewTicker(time.Second)
		defer t.Stop()
		for {
			select {
			case <-done:
				return
			case <-t.C:
				if s, n := wsl.DirSize(dir); n > 0 {
					r.Bytes(s, total)
				}
			}
		}
	}()
	return func() { close(done) }
}

// ------------------------------------------------------------------ sparse

func (m *Model) flowSparse(d wsl.Distro) tea.Cmd {
	if d.Version != 2 {
		return flashAfter("Sparse disks are a WSL 2 feature")
	}
	on := !d.Sparse
	allow := false
	title := "Make the disk of " + d.Name + " sparse?"
	desc := "WSL will automatically return space freed inside Linux to Windows.\nThe distribution will be terminated."
	if !on {
		title = "Turn off sparse mode for " + d.Name + "?"
		desc = "Freed space will no longer be returned automatically.\nThe distribution will be terminated."
	}
	ok := true
	f := huh.NewForm(huh.NewGroup(
		huh.NewNote().Title(title).Description(desc),
		m.shutdownField(d, &allow),
		huh.NewConfirm().Title("Proceed?").Affirmative("Yes").Negative("No").Value(&ok),
	))
	return m.showForm("sparse "+d.Name, f, func(m *Model) tea.Cmd {
		if !ok {
			return nil
		}
		return m.startTask("Sparse mode for "+d.Name, func(ctx context.Context, r *reporter) error {
			return wsl.SetSparse(ctx, d.Name, on, wsl.AllowShutdown(allow))
		}, nil)
	})
}
