package transfers

import (
	"slices"
	"sync"
	"testing"
	"time"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
	"github.com/Gaurav-Gosain/tuios/internal/guios/client"
)

type fakeSource struct {
	mu        sync.Mutex
	rows      []client.Transfer
	cancelled []string
	cleared   int
	started   []client.Endpoint
}

func (f *fakeSource) Transfers() ([]client.Transfer, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.rows), nil
}

func (f *fakeSource) StartTransfer(src, dst client.Endpoint) (client.Transfer, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.started = append(f.started, src, dst)
	return client.Transfer{}, nil
}

func (f *fakeSource) CancelTransfer(id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.cancelled = append(f.cancelled, id)
	return nil
}

func (f *fakeSource) ClearTransfers() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.cleared++
	f.rows = slices.DeleteFunc(f.rows, func(r client.Transfer) bool { return Ended(r.State) })
	return nil
}

func (f *fakeSource) set(rows ...client.Transfer) {
	f.mu.Lock()
	f.rows = rows
	f.mu.Unlock()
}

func xfer(id, name, host, state string, created int64, done, size int64) client.Transfer {
	return client.Transfer{ID: id, Name: name, Src: client.Endpoint{Path: "/src/" + name}, Dst: client.Endpoint{Host: host},
		State: state, Created: created, Done: done, Size: size}
}

func setup(t *testing.T, rows ...client.Transfer) (*ui.Tester, *Model, *fakeSource, *[]string) {
	t.Helper()
	src := &fakeSource{rows: rows}
	var notes []string
	m := NewModel()
	m.Notify = func(s string) { notes = append(notes, s) }
	tt := ui.NewTesterWith(func() {
		theme.Apply()
		ui.Current().Root().Style(s.Background(theme.Base), s.TextColor(theme.Text))
		ui.Column().Style(s.Width(theme.SidebarWidth), s.Padding(8)).Children(func() { Section(m) })
		m.Attach(ui.Current(), src)
	}, 600, 400, ui.TesterOptions{Dark: true})
	t.Cleanup(tt.Close)
	waitFor(tt, func() bool { return len(m.Rows.Peek()) == len(rows) && m.known })
	return tt, m, src, &notes
}

func waitFor(tt *ui.Tester, ok func() bool) {
	deadline := time.Now().Add(5 * time.Second)
	for !ok() && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
		tt.Frame()
	}
	tt.Frame()
}

// TestListsTheNewestCopies checks the count, the order and the cap.
func TestListsTheNewestCopies(t *testing.T) {
	tt, _, _, _ := setup(t,
		xfer("a", "old.tar", "", "done", 1, 10, 10),
		xfer("b", "logs.txt", "gpu", "running", 4, 25, 100),
		xfer("c", "db.sql", "pi", "failed", 3, 0, 5),
		xfer("d", "img.png", "", "done", 2, 5, 5),
	)
	for _, x := range []string{locales.TransfersTitle(), "4", "logs.txt", "→ gpu", "25%", "db.sql", "img.png", locales.TransferClear()} {
		if !tt.HasText(x) {
			t.Errorf("no %q in %q", x, tt.Texts())
		}
	}
	if tt.HasText("old.tar") {
		t.Errorf("more than %d rows: %q", Shown, tt.Texts())
	}
	a, _ := tt.Find("logs.txt")
	b, _ := tt.Find("db.sql")
	if a.Y >= b.Y {
		t.Errorf("not newest first: %v %v", a, b)
	}
}

// TestNoCopiesShowsNothing checks that the panel stays away.
func TestNoCopiesShowsNothing(t *testing.T) {
	tt, _, _, _ := setup(t)
	if tt.HasText(locales.TransfersTitle()) {
		t.Errorf("a panel with no copies: %q", tt.Texts())
	}
}

// TestProgressMakesNoNodes checks that progress repaints the row only.
func TestProgressMakesNoNodes(t *testing.T) {
	tt, m, _, _ := setup(t, xfer("b", "logs.txt", "gpu", "running", 4, 25, 100))
	before := tt.Stats()
	m.Rows.Set([]client.Transfer{xfer("b", "logs.txt", "gpu", "running", 4, 60, 100)})
	tt.Frame()
	if d := tt.Stats().Made - before.Made; d != 0 {
		t.Errorf("made %d nodes for progress", d)
	}
	if !tt.HasText("60%") {
		t.Errorf("no new progress in %q", tt.Texts())
	}
}

// TestFinishedCopyTellsTheUser checks the message of a copy that ends
// after the first read, and none for a copy that had ended before.
func TestFinishedCopyTellsTheUser(t *testing.T) {
	tt, m, src, notes := setup(t, xfer("a", "old.tar", "", "done", 1, 10, 10), xfer("b", "logs.txt", "gpu", "running", 4, 25, 100))
	src.set(xfer("a", "old.tar", "", "done", 1, 10, 10), xfer("b", "logs.txt", "gpu", "done", 4, 100, 100))
	m.Refresh()
	waitFor(tt, func() bool { return len(*notes) > 0 })
	if want := []string{locales.TransferDone("logs.txt", "gpu")}; !slices.Equal(*notes, want) {
		t.Errorf("messages %q, want %q", *notes, want)
	}
}

// TestCopyToStartsACopy checks the endpoints of a copy and its message.
func TestCopyToStartsACopy(t *testing.T) {
	tt, m, src, notes := setup(t)
	m.CopyTo("gpu", "/data/run.log", "")
	waitFor(tt, func() bool { return len(*notes) > 0 })
	want := []client.Endpoint{{Host: "gpu", Path: "/data/run.log"}, {}}
	if !slices.Equal(src.started, want) || (*notes)[0] != locales.HostCopyStarted("run.log", locales.HostThisComputer()) {
		t.Errorf("started %v, messages %q", src.started, *notes)
	}
}

// TestCancelAndClear checks the cancel button on a running copy and the
// clear button.
func TestCancelAndClear(t *testing.T) {
	tt, _, src, _ := setup(t, xfer("a", "old.tar", "", "done", 1, 10, 10), xfer("b", "logs.txt", "gpu", "running", 4, 25, 100))
	if err := tt.Hover("logs.txt"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click(locales.TransferCancel()); err != nil {
		t.Fatal(err)
	}
	waitFor(tt, func() bool { src.mu.Lock(); defer src.mu.Unlock(); return len(src.cancelled) > 0 })
	if err := tt.Click(locales.TransferClear()); err != nil {
		t.Fatal(err)
	}
	waitFor(tt, func() bool { return !tt.HasText("old.tar") })
	if tt.HasText("old.tar") || src.cancelled[0] != "b" {
		t.Errorf("cancelled %v, rows %q", src.cancelled, tt.Texts())
	}
}
