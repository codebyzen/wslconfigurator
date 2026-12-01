package tui

import (
	"context"
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// prog is the running program, used by background goroutines to push
// progress messages.
var prog *tea.Program

type (
	taskLineMsg   string
	taskStatusMsg string
	taskBytesMsg  struct{ done, total int64 }
	taskDoneMsg   struct {
		id  int
		err error
	}
)

// reporter is handed to background work; it implements catalog.Progress.
type reporter struct{ id int }

func (r *reporter) Status(s string) { send(taskStatusMsg(s)); send(taskLineMsg(s)) }
func (r *reporter) Bytes(done, total int64) {
	send(taskBytesMsg{done, total})
}
func (r *reporter) Line(s string) { send(taskLineMsg(s)) }

func send(m tea.Msg) {
	// Called from background goroutines only, so a blocking Send keeps the
	// order of log lines intact.
	if prog != nil {
		prog.Send(m)
	}
}

type taskState struct {
	id       int
	title    string
	status   string
	lines    []string
	done     int64
	total    int64
	started  time.Time
	finished bool
	err      error
	cancel   context.CancelFunc
	// then runs after success; it may start another screen. When nil the
	// result screen is shown until a key is pressed.
	then func(m *Model) tea.Cmd
	// summary is shown on success.
	summary string
}

var taskSeq int

// startTask runs fn in the background and switches to the task screen.
func (m *Model) startTask(title string, fn func(ctx context.Context, r *reporter) error, then func(m *Model) tea.Cmd) tea.Cmd {
	taskSeq++
	ctx, cancel := context.WithCancel(context.Background())
	t := &taskState{id: taskSeq, title: title, started: time.Now(), cancel: cancel, total: -1, then: then}
	m.task = t
	m.scr = scrTask
	r := &reporter{id: t.id}
	id := t.id
	return tea.Batch(m.spin.Tick, func() tea.Msg {
		err := fn(ctx, r)
		return taskDoneMsg{id: id, err: err}
	})
}

func (t *taskState) addLine(s string) {
	s = strings.TrimRight(s, " ")
	// Collapse progress-style updates (e.g. "12.3%") into one line.
	if n := len(t.lines); n > 0 && isProgressLine(s) && isProgressLine(t.lines[n-1]) {
		t.lines[n-1] = s
		return
	}
	t.lines = append(t.lines, s)
	if len(t.lines) > 500 {
		t.lines = t.lines[len(t.lines)-500:]
	}
}

func isProgressLine(s string) bool {
	s = strings.TrimSpace(s)
	return strings.HasSuffix(s, "%") || strings.HasPrefix(s, "[") && strings.Contains(s, "%")
}

func fmtDuration(d time.Duration) string {
	d = d.Round(time.Second)
	if d < time.Minute {
		return fmt.Sprintf("%ds", int(d.Seconds()))
	}
	return fmt.Sprintf("%dm%02ds", int(d.Minutes()), int(d.Seconds())%60)
}
