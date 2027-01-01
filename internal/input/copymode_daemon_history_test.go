package input

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"

	"github.com/Gaurav-Gosain/tuios/internal/app"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/terminal"
	"tuios.dev/vt"
	"tuios.dev/vt/snapshot"
)

func daemonLines(from, to int) string {
	var b strings.Builder
	for i := from; i < to; i++ {
		fmt.Fprintf(&b, "line %d\r\n", i)
	}
	return b.String()
}

func copiedLines(from, to int) string {
	return strings.TrimSuffix(strings.ReplaceAll(daemonLines(from, to), "\r", ""), "\n")
}

func newDaemonPane(t *testing.T, limit, lines int) vt.Terminal {
	t.Helper()
	d := vt.NewWithScrollback(40, 20, limit)
	t.Cleanup(func() { _ = d.Close() })
	_, _ = d.Write([]byte(daemonLines(0, lines)))
	return d
}

func pagesOf(d vt.Terminal) terminal.HistoryFetch {
	return func(before int64, max int) (*snapshot.HistoryPage, error) {
		page, finish := snapshot.CaptureHistoryPage(d, before, max)
		finish()
		return page, nil
	}
}

func paneOnDaemon(t *testing.T, daemon vt.Terminal, held int, fetch terminal.HistoryFetch) (*app.OS, *terminal.Window) {
	t.Helper()
	if _, ok := daemon.ScrollbackBase(); !ok {
		t.Skip("this backend does not number its history")
	}
	client := vt.NewWithScrollback(daemon.Width(), daemon.Height(), 10000)
	t.Cleanup(func() { _ = client.Close() })
	st := snapshot.Capture(daemon, daemon.Width(), daemon.Height(), held, 0)
	if err := snapshot.Apply(client, st); err != nil {
		t.Fatal(err)
	}
	w := &terminal.Window{ID: "pane", Terminal: client, Width: daemon.Width() + 2, Height: daemon.Height() + 2, Workspace: 1}
	w.NoteDaemonHistory(st.ScrollbackBase, st.ScrollbackEpoch, st.ScrollbackNumbered)
	w.SetHistorySource(fetch)
	o := &app.OS{Settings: config.Global, Mode: app.WindowManagementMode, RemoteClient: true, CurrentWorkspace: 1, Width: 80, Height: 30}
	o.Windows = []*terminal.Window{w}
	return o, w
}

func selectLines(w *terminal.Window, from, to int) {
	if !w.InCopyMode() {
		w.EnterCopyMode()
	}
	w.CopyMode.State = terminal.CopyModeVisualLine
	w.CopyMode.VisualStart = terminal.Position{Y: from}
	w.CopyMode.VisualEnd = terminal.Position{X: w.ContentWidth() - 1, Y: to}
}

func eachMsg(cmd tea.Cmd, fn func(tea.Msg)) {
	if cmd == nil {
		return
	}
	msg := cmd()
	if batch, ok := msg.(tea.BatchMsg); ok {
		for _, c := range batch {
			eachMsg(c, fn)
		}
		return
	}
	fn(msg)
}

func readMsg(t *testing.T, cmd tea.Cmd) app.CopyReadMsg {
	t.Helper()
	var got *app.CopyReadMsg
	eachMsg(cmd, func(msg tea.Msg) {
		if m, ok := msg.(app.CopyReadMsg); ok {
			got = &m
		}
	})
	if got == nil {
		t.Fatal("the copy did not read the lines in a command")
	}
	return *got
}

func clipboardAfter(o *app.OS, msg tea.Msg) (string, bool) {
	text, set := "", false
	_, cmd := o.Update(msg)
	eachMsg(cmd, func(msg tea.Msg) {
		if v := reflect.ValueOf(msg); v.IsValid() && v.Type() == reflect.TypeOf(tea.SetClipboard("")()) {
			text, set = v.String(), true
		}
	})
	return text, set
}

func lastNote(o *app.OS) string {
	if len(o.Notifications) == 0 {
		return ""
	}
	return o.Notifications[len(o.Notifications)-1].Message
}

// TestCopyReadsTheHistoryThatOnlyTheDaemonHolds copies selections over lines
// that the client has not read. The copy is the text that was selected when
// the key was pressed, whatever the pane printed since.
//
// Negative controls: with takeSelection reading the grid alone, no case asks
// the daemon. With HistoryRead.Rows reading 64 pages at most, "more
// than the display keeps" is short. With the tail read after the lines came,
// "the screen changes meanwhile" copies the later text.
func TestCopyReadsTheHistoryThatOnlyTheDaemonHolds(t *testing.T) {
	for _, tc := range []struct {
		name         string
		limit, lines int
		print        string
		from, count  int
	}{
		{name: "all of it", limit: 5000, lines: 3000, count: 3000},
		{name: "more than the display keeps", limit: 30000, lines: 25000, from: 100, count: 20000},
		{name: "one line", limit: 5000, lines: 3000, from: 1234, count: 1},
		{name: "the pane prints meanwhile", limit: 5000, lines: 3000, print: daemonLines(3000, 3500), count: 3000},
		{name: "the screen changes meanwhile", limit: 5000, lines: 3000, print: "\x1b[Hother\x1b[K", count: 3000},
		{name: "the daemon dropped lines before the selection", limit: 2000, lines: 3000, print: daemonLines(3000, 3050), from: 500, count: 1001},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := newDaemonPane(t, tc.limit, tc.lines)
			o, w := paneOnDaemon(t, d, 100, pagesOf(d))
			oldest := max(tc.lines-(d.Height()-1)-tc.limit, 0)
			selectLines(w, tc.from, tc.from+tc.count-1)
			_, cmd := HandleCopyModeKey(key("y"), o, w)
			_, _ = d.Write([]byte(tc.print))
			_, _ = w.Terminal.Write([]byte(tc.print))
			got, _ := clipboardAfter(o, readMsg(t, cmd))
			if want := copiedLines(oldest+tc.from, oldest+tc.from+tc.count); got != want {
				lines := strings.Split(got, "\n")
				t.Fatalf("copied %d lines, %q to %q, want %d lines from line %d", len(lines), lines[0], lines[len(lines)-1], tc.count, oldest+tc.from)
			}
			if want := fmt.Sprintf("Yanked %d chars", len(got)); lastNote(o) != want {
				t.Fatalf("the copy says %q, want %q", lastNote(o), want)
			}
		})
	}
}

// TestCopyOfLostHistoryLeavesTheClipboard: when the selected text is gone or
// not complete, the copy writes nothing and says so. It never copies a line
// that was not selected.
//
// Negative control: with HistoryRead.Rows skipping the lines below the page's
// base, "the daemon dropped the selection" copies lines nobody selected.
func TestCopyOfLostHistoryLeavesTheClipboard(t *testing.T) {
	refuse := func(int64, int) (*snapshot.HistoryPage, error) { return nil, errors.New("no answer") }
	for _, tc := range []struct {
		name  string
		fetch terminal.HistoryFetch
		print string
		width int
		note  string
	}{
		{name: "the daemon dropped the selection", print: daemonLines(3000, 6000), note: "The daemon no longer holds all of the selected lines."},
		{name: "the daemon dropped its first line", print: daemonLines(3000, 3001), note: "The daemon no longer holds all of the selected lines."},
		{name: "the history was cleared", print: "\x1b[3J" + daemonLines(0, 3000), note: "The daemon no longer holds all of the selected lines."},
		{name: "the history got other numbers", width: 5, note: "The daemon no longer holds all of the selected lines."},
		{name: "the daemon refuses", fetch: refuse, note: "tuios could not read the selected lines: no answer."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := newDaemonPane(t, 2000, 3000)
			if tc.fetch == nil {
				tc.fetch = pagesOf(d)
			}
			o, w := paneOnDaemon(t, d, 100, tc.fetch)
			selectLines(w, 0, 99)
			_, cmd := HandleCopyModeKey(key("y"), o, w)
			_, _ = d.Write([]byte(tc.print))
			if tc.width > 0 {
				d.Resize(tc.width, d.Height())
			}
			if got, set := clipboardAfter(o, readMsg(t, cmd)); set {
				t.Fatalf("the clipboard got %q", got)
			}
			if want := tc.note + " The clipboard is unchanged."; lastNote(o) != want {
				t.Fatalf("the copy says %q, want %q", lastNote(o), want)
			}
		})
	}
}

// TestCopyDoesNotWaitForTheDaemon copies while the daemon does not answer. The
// key returns at once, the next keys work, and Esc, a press in the pane and a
// newer copy each stop the read. The read ends with its context and not with
// the answer.
//
// Negative control: with the read made in the key handler, the first press
// waits for the limit of the read.
func TestCopyDoesNotWaitForTheDaemon(t *testing.T) {
	stops := map[string]func(o *app.OS, w *terminal.Window) string{
		"esc": func(o *app.OS, w *terminal.Window) string {
			HandleCopyModeKey(multiKey("esc"), o, w)
			if !w.InCopyMode() {
				t.Error("the Esc that stops the read also left copy mode")
			}
			return "Stopped the copy. The clipboard is unchanged."
		},
		"press": func(o *app.OS, w *terminal.Window) string {
			pressAt(o, 3, 3)
			return "Stopped the copy. The clipboard is unchanged."
		},
		"newer copy": func(o *app.OS, w *terminal.Window) string {
			selectLines(w, w.ScrollbackLen(), w.ScrollbackLen())
			HandleCopyModeKey(key("y"), o, w)
			return "Yanked 9 chars"
		},
	}
	for name, stop := range stops {
		t.Run(name, func(t *testing.T) {
			d := newDaemonPane(t, 5000, 3000)
			hold := make(chan struct{})
			t.Cleanup(func() { close(hold) })
			o, w := paneOnDaemon(t, d, 100, func(int64, int) (*snapshot.HistoryPage, error) {
				<-hold
				return nil, errors.New("too late")
			})
			selectLines(w, 0, 99)
			_, cmd := HandleCopyModeKey(key("y"), o, w)
			if !o.CopyReading() || lastNote(o) != "Reading 100 lines from the daemon. Press Esc to stop." {
				t.Fatalf("reading %v, and the copy says %q", o.CopyReading(), lastNote(o))
			}
			at := w.CopyMode.CursorY
			if HandleCopyModeKey(key("k"), o, w); w.CopyMode.CursorY != at-1 {
				t.Fatal("copy mode takes no key while the copy reads")
			}
			done := make(chan tea.Msg, 1)
			go func() { done <- cmd() }()
			want := stop(o, w)
			if o.CopyReading() || lastNote(o) != want {
				t.Fatalf("reading %v after the stop, and the copy says %q, want %q", o.CopyReading(), lastNote(o), want)
			}
			select {
			case msg := <-done:
				if got, set := clipboardAfter(o, msg); set || lastNote(o) != want {
					t.Fatalf("the stopped copy wrote %q and says %q", got, lastNote(o))
				}
			case <-time.After(5 * time.Second):
				t.Fatal("the read waits for the daemon after it was stopped")
			}
		})
	}
}

func TestAppendStopsAnOlderCopy(t *testing.T) {
	d := newDaemonPane(t, 5000, 3000)
	o, w := paneOnDaemon(t, d, 100, pagesOf(d))
	o.UserConfig = config.DefaultConfig()
	o.KeybindRegistry = config.NewKeybindRegistry(o.UserConfig)
	o.SaveToPasteBuffers("first")
	selectLines(w, 0, 1)
	_, cmd := HandleCopyModeKey(key("y"), o, w)
	old := readMsg(t, cmd)

	selectLines(w, 2950, 2950)
	_, cmd = HandleCopyModeKey(key("a"), o, w)
	if got := clipboardOf(t, cmd); got != "first\nline 2950" {
		t.Fatalf("the append put %q on the clipboard", got)
	}
	if got, set := clipboardAfter(o, old); set {
		t.Fatalf("the older copy replaced the append with %q", got)
	}
}

func TestFirstEscStopsAMouseCopy(t *testing.T) {
	d := newDaemonPane(t, 5000, 3000)
	o, w := paneOnDaemon(t, d, 100, pagesOf(d))
	o.Settings.CopyOnSelect, o.SelectionDragged = true, true
	selectLines(w, 0, 1)
	old := readMsg(t, finishMouseSelection(o, w))

	HandleCopyModeKey(multiKey("esc"), o, w)
	if got, set := clipboardAfter(o, old); set {
		t.Fatalf("the mouse copy wrote %q after Esc", got)
	}
}

// TestACopyReadEndsWithItsLimit: a reply that never comes ends the whole copy
// at its limit.
func TestACopyReadEndsWithItsLimit(t *testing.T) {
	d := newDaemonPane(t, 5000, 3000)
	hold := make(chan struct{})
	t.Cleanup(func() { close(hold) })
	var calls atomic.Int32
	_, w := paneOnDaemon(t, d, 100, func(before int64, max int) (*snapshot.HistoryPage, error) {
		if calls.Add(1) > 1 {
			<-hold
		}
		return pagesOf(d)(before, max)
	})
	selectLines(w, 0, 2500)
	_, read := windowSelection(w)
	if read == nil {
		t.Fatal("the selection needs no read")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if text, err := read.Text(ctx); !errors.Is(err, context.DeadlineExceeded) || text != "" {
		t.Fatalf("the read returned %d bytes and %v, want nothing and the limit", len(text), err)
	}
}

// TestEveryCopyPathReadsTheDaemonHistory runs each way to keep a selection
// over lines that only the daemon holds.
//
// Negative control: a path that takes its text from extractVisualText does not
// ask the daemon, and fails.
func TestEveryCopyPathReadsTheDaemonHistory(t *testing.T) {
	want := copiedLines(0, 100)
	start := func(t *testing.T) (*app.OS, *terminal.Window) {
		d := newDaemonPane(t, 5000, 3000)
		o, w := paneOnDaemon(t, d, 100, pagesOf(d))
		o.UserConfig = config.DefaultConfig()
		o.KeybindRegistry = config.NewKeybindRegistry(o.UserConfig)
		selectLines(w, 0, 99)
		return o, w
	}
	check := func(t *testing.T, o *app.OS, cmd tea.Cmd) {
		t.Helper()
		if got, _ := clipboardAfter(o, readMsg(t, cmd)); got != want {
			t.Fatalf("copied %q", got)
		}
	}

	t.Run("exit", func(t *testing.T) {
		o, w := start(t)
		fx := &copyModeEffects{}
		dispatchCopyModeKey(key("y"), config.ActionCopyModeExit, w, fx, &o.Settings)
		_, cmd := fx.apply(o, w)
		if w.InCopyMode() {
			t.Fatal("the key did not leave copy mode")
		}
		if note := lastNote(o); note != "Reading 100 lines from the daemon." {
			t.Fatalf("the copy says %q", note)
		}
		check(t, o, cmd)
	})
	t.Run("append", func(t *testing.T) {
		o, w := start(t)
		fx := &copyModeEffects{}
		dispatchCopyModeKey(key("A"), config.ActionCopyModeAppend, w, fx, &o.Settings)
		_, cmd := fx.apply(o, w)
		check(t, o, cmd)
	})
	t.Run("copy_selection", func(t *testing.T) {
		o, _ := start(t)
		_, cmd := GetDispatcher().Dispatch("copy_selection", tea.KeyPressMsg{}, o)
		check(t, o, cmd)
	})
	t.Run("mouse release", func(t *testing.T) {
		o, w := start(t)
		o.Settings.CopyOnSelect, o.SelectionDragged = true, true
		check(t, o, finishMouseSelection(o, w))
	})
	t.Run("copy-pipe", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("the copy command runs with sh -c")
		}
		o, w := start(t)
		o.UserConfig.Keybindings.CopyPipe = []config.CopyPipeBinding{{Key: "p", Command: "cat"}}
		_, cmd := HandleCopyModeKey(key("p"), o, w)
		_, cmd = o.Update(readMsg(t, cmd))
		var piped string
		eachMsg(cmd, func(msg tea.Msg) {
			if done, ok := msg.(app.CopyPipeDoneMsg); ok {
				piped = done.Selection
			}
		})
		if piped != want {
			t.Fatalf("the command got %q", piped)
		}
	})
	t.Run("multi copy", func(t *testing.T) {
		o, w := start(t)
		o.MultiCopy = &app.MultiCopy{IDs: []string{w.ID}, Format: config.MultiCopyFormats[0]}
		_, cmd := HandleCopyModeKey(key("y"), o, w)
		o.ExitMultiCopyMode()
		if got, _ := clipboardAfter(o, readMsg(t, cmd)); !strings.Contains(got, "line 0\n") || !strings.Contains(got, "line 99") {
			t.Fatalf("copied %q", got)
		}
	})
	t.Run("multi copy to a file", func(t *testing.T) {
		o, w := start(t)
		o.MultiCopy = &app.MultiCopy{IDs: []string{w.ID}, Format: config.MultiCopyFormats[0]}
		_, cmd := HandleCopyModeKey(key("Y"), o, w)
		path := filepath.Join(t.TempDir(), "copy.txt")
		o.MultiCopy.Save.Path.Set(path)
		if o.CommitMultiCopySave() {
			t.Fatal("the file was written before the lines were there")
		}
		clipboardAfter(o, readMsg(t, cmd))
		if !o.CommitMultiCopySave() {
			t.Fatalf("the file was not written: %s", o.MultiCopy.Save.Err)
		}
		if got, err := os.ReadFile(path); err != nil || !strings.Contains(string(got), "line 99") {
			t.Fatalf("the file holds %q, %v", got, err)
		}
	})
}

// TestUnreadHistoryCountsALineOnce reads the newest history page, which
// overlaps the page before it. A line that is in both counts once.
//
// Negative control: with held counting each page whole, the count is too low.
func TestUnreadHistoryCountsALineOnce(t *testing.T) {
	d := newDaemonPane(t, 5000, 3000)
	_, w := paneOnDaemon(t, d, -1, pagesOf(d))
	total := w.ScrollbackLen()
	for _, at := range []int{total - 1, total - 300} {
		for range 200 {
			if w.ScrollbackLine(at) != nil {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	w.RLockIO()
	defer w.RUnlockIO()
	missing := 0
	w.ScrollbackRows(0, total, func(_ int, line uv.Line) bool {
		if line == nil {
			missing++
		}
		return true
	})
	if got := w.UnreadHistory(); got != missing || missing == 0 {
		t.Fatalf("%d lines are unread, the count says %d", missing, got)
	}
}

// TestLineSelectionEndsOnAnUnloadedPage checks a copy requested before
// and after each page arrives. A clipped pane shows only half the stream.
func TestLineSelectionEndsOnAnUnloadedPage(t *testing.T) {
	first := "    indented first row"
	last := strings.Repeat("a", 20) + "界文Z"
	d := newDaemonPane(t, 2000, 0)
	_, _ = d.Write([]byte(first + "\r\n" + daemonLines(1, 400) + last + "\r\n" + daemonLines(401, 1000)))
	_, w := paneOnDaemon(t, d, 100, pagesOf(d))
	w.SetStreamOwnsSize(true)
	w.ResizeVisual(22, 22)
	w.PTYDataChan = make(chan struct{}, 1)
	w.EnterCopyMode()
	cm := w.CopyMode
	moveToTop(cm, w)

	check := func(selectRow func(), want string) {
		t.Helper()
		w.RLockIO()
		selectRow()
		_, pending := takeSelection(cm, w)
		w.RUnlockIO()
		if pending == nil {
			t.Fatal("the selection did not need a history page")
		}
		select {
		case <-w.PTYDataChan:
		case <-time.After(5 * time.Second):
			t.Fatal("the history page did not arrive")
		}
		deferred, err := pending.Text(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		cached, read := windowSelection(w)
		if read != nil {
			t.Fatal("the selection still needs a history page")
		}
		compare := func(name, got string) {
			t.Helper()
			if got != want {
				t.Errorf("%s copy got %d bytes ending in %q, want %d bytes", name, len(got), got[max(0, len(got)-30):], len(want))
			}
		}
		compare("deferred", deferred)
		compare("cached", cached)
	}

	check(func() { enterVisualLine(cm, w) }, first)
	check(func() {
		for range 20 {
			movePageDown(cm, w)
		}
		updateVisualEnd(cm, w)
	}, first+"\n"+copiedLines(1, 400)+"\n"+last)

	for _, state := range []terminal.CopyModeState{terminal.CopyModeVisualChar, terminal.CopyModeVisualBlock} {
		cm.State = state
		cm.VisualStart = terminal.Position{X: 4}
		cm.VisualEnd = terminal.Position{X: 11}
		if got, _ := windowSelection(w); got != "indented" {
			t.Errorf("selection %v copied %q, want indented", state, got)
		}
	}
}

func TestSearchColumnOnDaemonPage(t *testing.T) {
	d := newDaemonPane(t, 5000, 10)
	_, _ = d.Write([]byte("界文 ab zebra\r\n" + daemonLines(11, 2000)))
	o, w := paneOnDaemon(t, d, 1000, pagesOf(d))
	w.PTYDataChan = make(chan struct{}, 1)
	w.ScrollbackLine(10)
	select {
	case <-w.PTYDataChan:
	case <-time.After(5 * time.Second):
		t.Fatal("the client did not load the history page")
	}

	w.EnterCopyMode()
	typeCopyKeys(o, w, "/zebra", "enter")
	want := terminal.SearchMatch{Line: 10, StartX: 8, EndX: 13}
	if got := w.CopyMode.SearchMatches; len(got) != 1 || got[0] != want {
		t.Fatalf("search found %+v, want %+v", got, want)
	}
	typeCopyKeys(o, w, "v4l")
	_, cmd := HandleCopyModeKey(key("y"), o, w)
	if got := clipboardOf(t, cmd); got != "zebra" {
		t.Fatalf("copied %q, want zebra", got)
	}
}

func TestSearchAgainAfterLoadingHistory(t *testing.T) {
	d := newDaemonPane(t, 5000, 10)
	_, _ = d.Write([]byte("x\r\n" + daemonLines(11, 2000)))
	o, w := paneOnDaemon(t, d, 1000, pagesOf(d))
	w.EnterCopyMode()
	typeCopyKeys(o, w, "/x")
	if len(w.CopyMode.SearchMatches) != 0 {
		t.Fatal("search found a match on an unread page")
	}
	typeCopyKeys(o, w, "esc")
	w.PTYDataChan = make(chan struct{}, 1)
	w.ScrollbackLine(10)
	select {
	case <-w.PTYDataChan:
	case <-time.After(5 * time.Second):
		t.Fatal("the client did not load the history page")
	}
	typeCopyKeys(o, w, "/x")
	if got := w.CopyMode.SearchMatches; len(got) != 1 || got[0].Line != 10 {
		t.Fatalf("search found %+v, want one match on line 10", got)
	}
}

func TestSearchReadsOlderPagesOnEnter(t *testing.T) {
	d := newDaemonPane(t, 10000, 0)
	_, _ = d.Write([]byte("ARC01247\r\n" + daemonLines(1, 9000)))
	o, w := paneOnDaemon(t, d, 1000, pagesOf(d))
	w.EnterCopyMode()
	typeCopyKeys(o, w, "?ARC")
	_, cmd := HandleCopyModeKey(multiKey("enter"), o, w)
	if cmd == nil {
		t.Fatal("search skipped the daemon")
	}
	o.Update(cmd())
	if got := w.CopyMode.SearchMatches; len(got) != 1 || got[0].Line != 0 || w.UnreadHistory() != 0 {
		t.Fatalf("search got %v, unread %d", got, w.UnreadHistory())
	}
}

func TestSearchAfterHistoryRolls(t *testing.T) {
	d := newDaemonPane(t, 10000, 100)
	o, w := paneOnDaemon(t, d, 1000, pagesOf(d))
	data := []byte(daemonLines(100, 11259))
	_, _ = d.Write(data)
	_, _ = w.Terminal.Write(data)
	w.EnterCopyMode()
	typeCopyKeys(o, w, "?line 8900")
	_, cmd := HandleCopyModeKey(multiKey("enter"), o, w)
	if cmd != nil {
		o.Update(cmd())
	}
	if w.ScrollbackLen() != d.ScrollbackLen() || w.UnreadHistory() != 0 || len(w.CopyMode.SearchMatches) != 1 {
		t.Fatalf("depth %d, daemon %d, unread %d, matches %v", w.ScrollbackLen(), d.ScrollbackLen(), w.UnreadHistory(), w.CopyMode.SearchMatches)
	}
}

func TestLateSearchKeepsNextMotion(t *testing.T) {
	d := newDaemonPane(t, 5000, 3000)
	o, w := paneOnDaemon(t, d, 1000, pagesOf(d))
	w.EnterCopyMode()
	typeCopyKeys(o, w, "?line 1200")
	_, cmd := HandleCopyModeKey(multiKey("enter"), o, w)
	if cmd == nil {
		t.Fatal("search skipped the daemon")
	}
	typeCopyKeys(o, w, "gg")
	o.Update(cmd())
	if w.ScrollOffset() != w.ScrollbackLen() {
		t.Fatal("the delayed result moved the cursor after gg")
	}
}
