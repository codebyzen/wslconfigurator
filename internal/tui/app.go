// Package tui is the terminal UI of wslconfigurator.
package tui

import (
	"context"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/progress"
	"github.com/charmbracelet/bubbles/spinner"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/huh"
	"github.com/charmbracelet/lipgloss"

	"wslconfigurator/internal/catalog"
	"wslconfigurator/internal/wsl"
)

type screen int

const (
	scrMain screen = iota
	scrForm
	scrTask
	scrText
)

type usage struct {
	used, total int64
	err         error
	at          time.Time
}

// Model is the root bubbletea model.
type Model struct {
	w, h int

	distros []wsl.Distro
	cursor  int
	loading bool
	loadErr error
	flash   string
	inside  map[string]usage
	pending map[string]bool
	wsl1    map[string]int64

	scr screen

	form     *huh.Form
	formName string
	onSubmit func(m *Model) tea.Cmd

	task *taskState

	textTitle string
	textBody  string
	textOff   int

	spin spinner.Model
	bar  progress.Model
}

type (
	loadedMsg struct {
		ds  []wsl.Distro
		err error
	}
	insideMsg struct {
		name string
		u    usage
	}
	wsl1SizeMsg struct {
		name string
		size int64
	}
	flashMsg  string
	reloadMsg struct{}
)

// Run starts the UI.
func Run() error {
	m := &Model{
		inside:  map[string]usage{},
		pending: map[string]bool{},
		wsl1:    map[string]int64{},
		spin:    spinner.New(spinner.WithSpinner(spinner.Dot), spinner.WithStyle(lipgloss.NewStyle().Foreground(colAccent))),
		bar:     progress.New(progress.WithDefaultGradient(), progress.WithWidth(50)),
		loading: true,
	}
	p := tea.NewProgram(m, tea.WithAltScreen())
	prog = p
	_, err := p.Run()
	return err
}

func loadCmd() tea.Msg {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	ds, err := wsl.List(ctx)
	return loadedMsg{ds, err}
}

func (m *Model) Init() tea.Cmd { return tea.Batch(loadCmd, m.spin.Tick) }

func (m *Model) selected() *wsl.Distro {
	if m.cursor >= 0 && m.cursor < len(m.distros) {
		return &m.distros[m.cursor]
	}
	return nil
}

func (m *Model) reload() tea.Cmd {
	m.loading = true
	return loadCmd
}

func (m *Model) insideCmd() tea.Cmd {
	d := m.selected()
	if d == nil || !d.Running || m.pending[d.Name] {
		return nil
	}
	if u, ok := m.inside[d.Name]; ok && time.Since(u.at) < 30*time.Second {
		return nil
	}
	name := d.Name
	m.pending[name] = true
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		used, total, err := wsl.InsideUsage(ctx, name)
		return insideMsg{name, usage{used, total, err, time.Now()}}
	}
}

func flashAfter(s string) tea.Cmd { return func() tea.Msg { return flashMsg(s) } }

// ------------------------------------------------------------------ Update

func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
		m.bar.Width = min(60, max(20, m.w-20))
		if m.form != nil {
			m.form = m.form.WithWidth(m.formWidth())
		}
	case spinner.TickMsg:
		var cmd tea.Cmd
		m.spin, cmd = m.spin.Update(msg)
		if m.loading || m.scr == scrTask && m.task != nil && !m.task.finished {
			return m, cmd
		}
		return m, nil
	case loadedMsg:
		m.loading = false
		m.loadErr = msg.err
		var sel string
		if d := m.selected(); d != nil {
			sel = d.Name
		}
		m.distros = msg.ds
		m.cursor = 0
		for i, d := range m.distros {
			if d.Name == sel {
				m.cursor = i
			}
		}
		cmds := []tea.Cmd{m.insideCmd()}
		for _, d := range m.distros {
			if d.Version == 1 {
				d := d
				cmds = append(cmds, func() tea.Msg {
					s, _ := wsl.DirSize(d.BasePath)
					return wsl1SizeMsg{d.Name, s}
				})
			}
		}
		return m, tea.Batch(cmds...)
	case insideMsg:
		delete(m.pending, msg.name)
		m.inside[msg.name] = msg.u
		return m, nil
	case wsl1SizeMsg:
		m.wsl1[msg.name] = msg.size
		return m, nil
	case flashMsg:
		m.flash = string(msg)
		return m, nil
	case reloadMsg:
		return m, m.reload()
	}

	switch m.scr {
	case scrForm:
		return m.updateForm(msg)
	case scrTask:
		return m.updateTask(msg)
	case scrText:
		return m.updateText(msg)
	}
	return m.updateMain(msg)
}

var keys = struct {
	Up, Down, Refresh, New, Import, Export, Delete, Move, Default, Stop, Shutdown,
	Shell, Folder, Sparse, Usage, Configure, Hints, Help, Quit key.Binding
}{
	Configure: key.NewBinding(key.WithKeys("c"), key.WithHelp("c", "setup")),
	Up:        key.NewBinding(key.WithKeys("up", "k"), key.WithHelp("↑/↓", "select")),
	Down:      key.NewBinding(key.WithKeys("down", "j")),
	Refresh:   key.NewBinding(key.WithKeys("r", "f5"), key.WithHelp("r", "refresh")),
	New:       key.NewBinding(key.WithKeys("n"), key.WithHelp("n", "new")),
	Import:    key.NewBinding(key.WithKeys("i"), key.WithHelp("i", "import")),
	Export:    key.NewBinding(key.WithKeys("e"), key.WithHelp("e", "export")),
	Delete:    key.NewBinding(key.WithKeys("d", "delete"), key.WithHelp("d", "delete")),
	Move:      key.NewBinding(key.WithKeys("m"), key.WithHelp("m", "move")),
	Default:   key.NewBinding(key.WithKeys("s"), key.WithHelp("s", "set default")),
	Stop:      key.NewBinding(key.WithKeys("t"), key.WithHelp("t", "terminate")),
	Shutdown:  key.NewBinding(key.WithKeys("S"), key.WithHelp("S", "shutdown all")),
	Shell:     key.NewBinding(key.WithKeys("enter", "x"), key.WithHelp("enter", "shell")),
	Folder:    key.NewBinding(key.WithKeys("o"), key.WithHelp("o", "open folder")),
	Sparse:    key.NewBinding(key.WithKeys("p"), key.WithHelp("p", "sparse")),
	Usage:     key.NewBinding(key.WithKeys("u"), key.WithHelp("u", "usage")),
	Hints:     key.NewBinding(key.WithKeys("h"), key.WithHelp("h", "image hints")),
	Help:      key.NewBinding(key.WithKeys("?"), key.WithHelp("?", "help")),
	Quit:      key.NewBinding(key.WithKeys("q", "ctrl+c", "esc"), key.WithHelp("q", "quit")),
}

func (m *Model) updateMain(msg tea.Msg) (tea.Model, tea.Cmd) {
	k, ok := msg.(tea.KeyMsg)
	if !ok {
		return m, nil
	}
	m.flash = ""
	d := m.selected()
	needDistro := func() bool {
		if d == nil {
			m.flash = "No distribution selected"
			return false
		}
		return true
	}
	switch {
	case key.Matches(k, keys.Quit):
		return m, tea.Quit
	case key.Matches(k, keys.Up):
		if m.cursor > 0 {
			m.cursor--
		}
		return m, m.insideCmd()
	case key.Matches(k, keys.Down):
		if m.cursor < len(m.distros)-1 {
			m.cursor++
		}
		return m, m.insideCmd()
	case key.Matches(k, keys.Refresh):
		m.inside = map[string]usage{}
		return m, tea.Batch(m.reload(), m.spin.Tick)
	case key.Matches(k, keys.Usage):
		if needDistro() {
			if !d.Running {
				m.flash = "Usage inside is measured with df and needs a running distro (enter = start shell)"
				return m, nil
			}
			delete(m.inside, d.Name)
			return m, m.insideCmd()
		}
	case key.Matches(k, keys.New):
		return m, m.flowInstall()
	case key.Matches(k, keys.Import):
		return m, m.flowImport()
	case key.Matches(k, keys.Export):
		if needDistro() {
			return m, m.flowExport(*d)
		}
	case key.Matches(k, keys.Delete):
		if needDistro() {
			return m, m.flowDelete(*d)
		}
	case key.Matches(k, keys.Move):
		if needDistro() {
			return m, m.flowMove(*d)
		}
	case key.Matches(k, keys.Configure):
		if needDistro() {
			return m, m.flowConfigure(*d)
		}
	case key.Matches(k, keys.Sparse):
		if needDistro() {
			return m, m.flowSparse(*d)
		}
	case key.Matches(k, keys.Default):
		if needDistro() {
			name := d.Name
			return m, func() tea.Msg {
				if err := wsl.SetDefault(context.Background(), name); err != nil {
					return flashMsg("Error: " + err.Error())
				}
				prog.Send(reloadMsg{})
				return flashMsg(name + " is now the default distribution")
			}
		}
	case key.Matches(k, keys.Stop):
		if needDistro() {
			name := d.Name
			return m, func() tea.Msg {
				if err := wsl.Terminate(context.Background(), name); err != nil {
					return flashMsg("Error: " + err.Error())
				}
				prog.Send(reloadMsg{})
				return flashMsg(name + " terminated")
			}
		}
	case key.Matches(k, keys.Shutdown):
		return m, m.confirm("Shut down WSL?", "Stops every running distribution and the WSL 2 VM.", func(m *Model) tea.Cmd {
			return m.startTask("Shutting down WSL", func(ctx context.Context, r *reporter) error {
				return wsl.Shutdown(ctx)
			}, nil)
		})
	case key.Matches(k, keys.Shell):
		if needDistro() {
			c := wsl.Interactive("-d", d.Name, "--cd", "~")
			return m, tea.ExecProcess(c, func(err error) tea.Msg { return reloadMsg{} })
		}
	case key.Matches(k, keys.Folder):
		if needDistro() {
			_ = exec.Command("explorer.exe", d.BasePath).Start()
			m.flash = "Opened " + d.BasePath
		}
	case key.Matches(k, keys.Hints):
		m.showText("Where to get images", hintsText)
	case key.Matches(k, keys.Help):
		m.showText("Help", helpText)
	}
	return m, nil
}

// ------------------------------------------------------------------- forms

func (m *Model) formWidth() int { return min(100, max(40, m.w-6)) }

// showForm switches to a form. onSubmit runs when it is completed; Esc
// returns to the main screen.
func (m *Model) showForm(name string, f *huh.Form, onSubmit func(m *Model) tea.Cmd) tea.Cmd {
	km := huh.NewDefaultKeyMap()
	km.Quit = key.NewBinding(key.WithKeys("esc", "ctrl+c"), key.WithHelp("esc", "cancel"))
	f = f.WithKeyMap(km).WithTheme(theme).WithShowHelp(true).WithWidth(m.formWidth())
	m.form, m.formName, m.onSubmit, m.scr = f, name, onSubmit, scrForm
	return f.Init()
}

func (m *Model) updateForm(msg tea.Msg) (tea.Model, tea.Cmd) {
	fm, cmd := m.form.Update(msg)
	if f, ok := fm.(*huh.Form); ok {
		m.form = f
	}
	switch m.form.State {
	case huh.StateAborted:
		m.form, m.scr = nil, scrMain
		return m, nil
	case huh.StateCompleted:
		on := m.onSubmit
		m.form, m.scr = nil, scrMain
		if on != nil {
			return m, on(m)
		}
		return m, nil
	}
	return m, cmd
}

func (m *Model) confirm(title, desc string, yes func(m *Model) tea.Cmd) tea.Cmd {
	ok := false
	f := huh.NewForm(huh.NewGroup(
		huh.NewConfirm().Title(title).Description(desc).Affirmative("Yes").Negative("No").Value(&ok),
	))
	return m.showForm(title, f, func(m *Model) tea.Cmd {
		if ok {
			return yes(m)
		}
		return nil
	})
}

// -------------------------------------------------------------------- task

func (m *Model) updateTask(msg tea.Msg) (tea.Model, tea.Cmd) {
	t := m.task
	switch msg := msg.(type) {
	case taskLineMsg:
		t.addLine(string(msg))
	case taskStatusMsg:
		t.status = string(msg)
		t.done, t.total = 0, -1
	case taskBytesMsg:
		t.done, t.total = msg.done, msg.total
	case taskDoneMsg:
		if msg.id != t.id {
			return m, nil
		}
		t.finished, t.err = true, msg.err
		if t.err == nil && t.then != nil {
			then := t.then
			m.scr = scrMain
			return m, tea.Batch(m.reload(), then(m))
		}
		return m, m.reload()
	case tea.KeyMsg:
		if t.finished {
			if msg.String() == "up" || msg.String() == "k" {
				m.textOff++
				return m, nil
			}
			m.scr = scrMain
			m.textOff = 0
			return m, nil
		}
		if msg.String() == "ctrl+c" {
			t.cancel()
			t.addLine("cancelling...")
		}
	}
	return m, nil
}

// -------------------------------------------------------------------- text

func (m *Model) showText(title, body string) {
	m.textTitle, m.textBody, m.textOff, m.scr = title, body, 0, scrText
}

func (m *Model) updateText(msg tea.Msg) (tea.Model, tea.Cmd) {
	k, ok := msg.(tea.KeyMsg)
	if !ok {
		return m, nil
	}
	lines := strings.Count(m.textBody, "\n") + 1
	page := max(1, m.h-6)
	switch k.String() {
	case "down", "j":
		m.textOff++
	case "up", "k":
		m.textOff--
	case "pgdown", " ":
		m.textOff += page
	case "pgup":
		m.textOff -= page
	case "home", "g":
		m.textOff = 0
	case "end", "G":
		m.textOff = lines
	default:
		m.scr = scrMain
		return m, nil
	}
	m.textOff = max(0, min(m.textOff, lines-page))
	return m, nil
}

// -------------------------------------------------------------------- View

func (m *Model) View() string {
	if m.w == 0 {
		return ""
	}
	switch m.scr {
	case scrForm:
		return m.frame(m.formName, m.form.View(), "")
	case scrTask:
		return m.viewTask()
	case scrText:
		return m.viewText()
	}
	return m.viewMain()
}

func (m *Model) frame(title, body, footer string) string {
	head := titleStyle.Render(" WSL Configurator ") + " " + subtleStyle.Render(title)
	out := head + "\n\n" + body
	if footer != "" {
		gap := m.h - lipgloss.Height(out) - lipgloss.Height(footer)
		if gap > 0 {
			out += strings.Repeat("\n", gap)
		} else {
			out += "\n"
		}
		out += footer
	}
	return out
}

func (m *Model) viewMain() string {
	var b strings.Builder
	if m.loadErr != nil {
		b.WriteString(errStyle.Render("Error: "+m.loadErr.Error()) + "\n\n")
	}
	if len(m.distros) == 0 && !m.loading {
		b.WriteString(subtleStyle.Render("No WSL distributions registered. Press n to install one.") + "\n")
	}

	// table
	const (
		wName  = 22
		wState = 9
		wVer   = 3
		wSize  = 10
	)
	wLoc := max(10, m.w-(2+wName+wState+wVer+wSize*2+7))
	row := func(def, name, state, ver, size, disk, loc string) string {
		return fmt.Sprintf("%-2s%-*s %-*s %-*s %*s %*s  %s", def, wName, trunc(name, wName), wState, state, wVer, ver, wSize, size, wSize, disk, trunc(loc, wLoc))
	}
	b.WriteString(headerStyle.Render(row("", "NAME", "STATE", "VER", "VHD SIZE", "ON DISK", "LOCATION")) + "\n")
	for i, d := range m.distros {
		def := " "
		if d.Default {
			def = "*"
		}
		size, disk := "-", "-"
		if d.SizeLoaded {
			size, disk = catalog.Human(d.FileSize), catalog.Human(d.OnDisk)
		} else if s, ok := m.wsl1[d.Name]; ok {
			size, disk = catalog.Human(s), catalog.Human(s)
		} else if d.Version == 1 {
			size, disk = "…", "…"
		}
		line := row(def, d.Name, d.StateString(), fmt.Sprint(d.Version), size, disk, d.BasePath)
		st := lipgloss.NewStyle()
		if d.Running {
			st = runningStyle
		}
		if i == m.cursor {
			line = selStyle.Render(padRight(line, m.w-1))
		} else {
			line = st.Render(line)
		}
		b.WriteString(line + "\n")
	}
	if m.loading {
		b.WriteString(m.spin.View() + " loading…\n")
	}

	// details
	if d := m.selected(); d != nil {
		b.WriteString("\n" + m.details(*d))
	}

	// totals
	var total int64
	for _, d := range m.distros {
		total += d.OnDisk + m.wsl1[d.Name]
	}
	b.WriteString("\n" + subtleStyle.Render(fmt.Sprintf("%d distributions, %s on disk in total. Image cache: %s", len(m.distros), catalog.Human(total), catalog.CacheDir())))

	help := []key.Binding{keys.Shell, keys.New, keys.Import, keys.Export, keys.Delete, keys.Move, keys.Default, keys.Stop, keys.Shutdown, keys.Configure, keys.Sparse, keys.Folder, keys.Usage, keys.Refresh, keys.Hints, keys.Help, keys.Quit}
	var parts []string
	for _, h := range help {
		parts = append(parts, keyStyle.Render(h.Help().Key)+" "+subtleStyle.Render(h.Help().Desc))
	}
	footer := wrapJoin(parts, "  ", m.w)
	if m.flash != "" {
		footer = flashStyle.Render(m.flash) + "\n" + footer
	}
	return m.frame("distributions", b.String(), footer)
}

func (m *Model) details(d wsl.Distro) string {
	kv := func(k, v string) string { return labelStyle.Render(fmt.Sprintf("%-14s", k)) + v + "\n" }
	var b strings.Builder
	b.WriteString(kv("Name", d.Name+map[bool]string{true: "  (default)", false: ""}[d.Default]))
	b.WriteString(kv("GUID", d.GUID))
	b.WriteString(kv("Folder", d.BasePath))
	if d.VhdPath != "" {
		sp := "no"
		if d.Sparse {
			sp = "yes (space is returned to Windows automatically)"
		}
		b.WriteString(kv("Disk image", d.VhdPath))
		b.WriteString(kv("Size", fmt.Sprintf("%s file, %s allocated on disk, sparse: %s", catalog.Human(d.FileSize), catalog.Human(d.OnDisk), sp)))
	}
	if free, tot, err := wsl.FreeSpace(d.BasePath); err == nil {
		b.WriteString(kv("Drive", fmt.Sprintf("%s free of %s on %s", catalog.Human(int64(free)), catalog.Human(int64(tot)), filepath.VolumeName(d.BasePath))))
	}
	switch u, ok := m.inside[d.Name]; {
	case !d.Running:
		b.WriteString(kv("Used inside", subtleStyle.Render("start the distro to measure (df)")))
	case m.pending[d.Name]:
		b.WriteString(kv("Used inside", m.spin.View()+" measuring…"))
	case ok && u.err != nil:
		b.WriteString(kv("Used inside", errStyle.Render(u.err.Error())))
	case ok:
		b.WriteString(kv("Used inside", fmt.Sprintf("%s of %s (filesystem max size)", catalog.Human(u.used), catalog.Human(u.total))))
	}
	user := "root (registry; [user] default= in /etc/wsl.conf overrides it)"
	if d.DefaultUID != 0 {
		user = fmt.Sprintf("uid %d", d.DefaultUID)
	}
	b.WriteString(kv("Default user", user))
	b.WriteString(kv("Interop", d.FlagNames()))
	if d.PackageName != "" {
		b.WriteString(kv("Store package", d.PackageName))
	}
	return boxStyle.Width(min(m.w-2, 110)).Render(strings.TrimRight(b.String(), "\n"))
}

func (m *Model) viewTask() string {
	t := m.task
	var b strings.Builder
	el := fmtDuration(time.Since(t.started))
	switch {
	case !t.finished:
		b.WriteString(m.spin.View() + " " + boldStyle.Render(t.title) + subtleStyle.Render("  "+el) + "\n")
	case t.err != nil:
		b.WriteString(errStyle.Render("✗ "+t.title+" failed") + "\n")
	default:
		b.WriteString(okStyle.Render("✓ "+t.title+" - done") + "\n")
	}
	if !t.finished && t.status != "" {
		b.WriteString(subtleStyle.Render(trunc(t.status, m.w-2)) + "\n")
	}
	if !t.finished && t.done > 0 {
		if t.total > 0 {
			b.WriteString(m.bar.ViewAs(float64(t.done)/float64(t.total)) + fmt.Sprintf("  %s / %s", catalog.Human(t.done), catalog.Human(t.total)) + "\n")
		} else {
			b.WriteString(fmt.Sprintf("%s written", catalog.Human(t.done)) + "\n")
		}
	}
	b.WriteString("\n")
	avail := max(3, m.h-lipgloss.Height(b.String())-6)
	lines := t.lines
	if len(lines) > avail {
		off := min(m.textOff, len(lines)-avail)
		lines = lines[len(lines)-avail-off : len(lines)-off]
	}
	for _, l := range lines {
		b.WriteString(logStyle.Render(trunc(l, m.w-2)) + "\n")
	}
	if t.finished {
		if t.err != nil {
			b.WriteString("\n" + errStyle.Render(t.err.Error()) + "\n")
		} else if t.summary != "" {
			b.WriteString("\n" + okStyle.Render(t.summary) + "\n")
		}
	}
	footer := subtleStyle.Render("ctrl+c cancel")
	if t.finished {
		footer = subtleStyle.Render("press any key to return (↑ scrolls log)")
	}
	return m.frame(t.title, b.String(), footer)
}

func (m *Model) viewText() string {
	lines := strings.Split(m.textBody, "\n")
	page := max(1, m.h-6)
	end := min(len(lines), m.textOff+page)
	body := strings.Join(lines[m.textOff:end], "\n")
	return m.frame(m.textTitle, body, subtleStyle.Render("↑/↓ pgup/pgdn scroll · any other key returns"))
}

// ----------------------------------------------------------------- helpers

func trunc(s string, n int) string {
	if n <= 1 {
		return ""
	}
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}

func padRight(s string, n int) string {
	if w := lipgloss.Width(s); w < n {
		return s + strings.Repeat(" ", n-w)
	}
	return s
}

func wrapJoin(parts []string, sep string, width int) string {
	var lines []string
	cur := ""
	for _, p := range parts {
		if cur != "" && lipgloss.Width(cur+sep+p) > width-1 {
			lines = append(lines, cur)
			cur = p
			continue
		}
		if cur == "" {
			cur = p
		} else {
			cur += sep + p
		}
	}
	if cur != "" {
		lines = append(lines, cur)
	}
	return strings.Join(lines, "\n")
}
