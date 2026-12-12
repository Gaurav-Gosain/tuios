package hosts

import (
	"errors"
	"slices"
	"strings"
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
	mu      sync.Mutex
	reps    []client.HostReport
	asks    int
	retried []string
}

func (f *fakeSource) Hosts() ([]client.HostReport, client.HostReport, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.asks++
	return slices.Clone(f.reps), client.HostReport{Cores: 8, Load1: 1}, nil
}

func (f *fakeSource) RetryHost(name string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.retried = append(f.retried, name)
	return nil
}

type runs struct {
	mu   sync.Mutex
	args [][]string
	fail string
}

func (r *runs) run(args ...string) ([]byte, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.args = append(r.args, args)
	if r.fail != "" {
		return []byte("noise\n" + r.fail), errors.New("exit status 1")
	}
	return nil, nil
}

func (r *runs) last() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.args) == 0 {
		return ""
	}
	return strings.Join(r.args[len(r.args)-1], " ")
}

func up(name string) client.HostReport {
	return client.HostReport{Host: name, Addr: "me@" + name + ".lan", Status: client.HostUp, DaemonVersion: "0.12.0", Cores: 8, Load1: 2.5, RTTMillis: 4, Sessions: 3}
}

func setup(t *testing.T, reps ...client.HostReport) (*ui.Tester, *Model, *fakeSource, *runs) {
	t.Helper()
	src := &fakeSource{reps: reps}
	r := &runs{}
	m := NewModel()
	m.Run = r.run
	tt := ui.NewTesterWith(func() {
		theme.Apply()
		ui.Current().Root().Style(s.Background(theme.Base), s.TextColor(theme.Text))
		ui.Column().Style(s.Width(theme.SidebarWidth), s.Padding(8)).Children(func() {
			Section(m, Options{})
		})
		m.Attach(ui.Current(), src)
	}, 700, 600, ui.TesterOptions{Dark: true})
	t.Cleanup(tt.Close)
	waitFor(tt, func() bool { return len(m.Reports.Peek()) == len(reps) && src.asked() > 0 })
	return tt, m, src, r
}

func (f *fakeSource) asked() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.asks
}

func waitFor(tt *ui.Tester, ok func() bool) {
	deadline := time.Now().Add(5 * time.Second)
	for !ok() && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
		tt.Frame()
	}
	tt.Frame()
}

// TestRowsShowEachMachine checks the header count, the load and the
// summary of a machine that is up.
func TestRowsShowEachMachine(t *testing.T) {
	tt, _, _, _ := setup(t, up("devbox"), up("build"))
	for _, x := range []string{"Machines", "2", "devbox", "build", "tuios 0.12.0 · 4 ms · 3 sessions"} {
		if !tt.HasText(x) {
			t.Errorf("no %q in %q", x, tt.Texts())
		}
	}
}

// TestNoMachinesShowsNothing checks that the section and its timer stay
// away while no machine is linked.
func TestNoMachinesShowsNothing(t *testing.T) {
	tt, _, _, _ := setup(t)
	if tt.HasText("Machines") {
		t.Errorf("a header with no machines: %q", tt.Texts())
	}
	if n := tt.Timers(); n != 0 {
		t.Errorf("%d timers with no machines", n)
	}
}

// TestLoadChangeMakesNoNodes checks that a new load repaints the row only.
func TestLoadChangeMakesNoNodes(t *testing.T) {
	tt, m, _, _ := setup(t, up("devbox"))
	before := tt.Stats()
	r := up("devbox")
	r.Load1 = 7.6
	m.Reports.Set([]client.HostReport{r})
	tt.Frame()
	if d := tt.Stats().Made - before.Made; d != 0 {
		t.Errorf("made %d nodes for a load change", d)
	}
}

// TestBrokenLinkOffersItsFix checks that a machine with no daemon offers
// to start it and that the start runs the command line.
func TestBrokenLinkOffersItsFix(t *testing.T) {
	r := client.HostReport{Host: "devbox", Status: client.HostNoDaemon, Reason: "the daemon is not running"}
	tt, _, src, runs := setup(t, r)
	if !tt.HasText(locales.HostStartDaemon()) || !tt.HasText("Try again") {
		t.Fatalf("no fixes in %q", tt.Texts())
	}
	if err := tt.Click("Try again"); err != nil {
		t.Fatal(err)
	}
	waitFor(tt, func() bool { src.mu.Lock(); defer src.mu.Unlock(); return len(src.retried) > 0 })
	if err := tt.Click(locales.HostStartDaemon()); err != nil {
		t.Fatal(err)
	}
	waitFor(tt, func() bool { return runs.last() != "" })
	if got := runs.last(); got != "hosts test devbox --start" {
		t.Errorf("ran %q", got)
	}
}

// TestRemoveAsksFirst checks that remove runs only after the dialog.
func TestRemoveAsksFirst(t *testing.T) {
	tt, _, _, runs := setup(t, up("devbox"))
	if err := tt.RightClick("devbox"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem(locales.HostRemove()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if runs.last() != "" {
		t.Fatalf("ran %q before the dialog", runs.last())
	}
	if !tt.HasText("Remove devbox?") {
		t.Fatalf("no dialog in %q", tt.Texts())
	}
	if err := tt.Click("Remove"); err != nil {
		t.Fatal(err)
	}
	waitFor(tt, func() bool { return runs.last() != "" })
	if got := runs.last(); got != "hosts remove devbox" {
		t.Errorf("ran %q", got)
	}
}

// TestAddMachine checks the checks of the add dialog and the command it
// runs.
func TestAddMachine(t *testing.T) {
	tt, m, _, runs := setup(t, up("devbox"))
	if err := tt.Click(locales.MachineAdd()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("Add"); err != nil {
		t.Fatal(err)
	}
	waitFor(tt, func() bool { return tt.HasText(locales.SetHostNeedsAddress()) })
	if err := tt.Click(locales.SetHostAddressPlaceholder()); err != nil {
		t.Fatal(err)
	}
	tt.Type("me@devbox.example.com")
	tt.Key(0, ui.KeyEnter)
	waitFor(tt, func() bool { return tt.HasText(locales.SetHostNameTaken("devbox")) })
	if !tt.HasText(locales.SetHostNameTaken("devbox")) || runs.last() != "" {
		t.Fatalf("ran %q for a taken name", runs.last())
	}
	m.Add("box2", "me@box2", func(error) {})
	waitFor(tt, func() bool { return runs.last() != "" })
	if got := runs.last(); got != "hosts add box2 me@box2" {
		t.Errorf("ran %q", got)
	}
}

func TestDefaultName(t *testing.T) {
	for in, want := range map[string]string{
		"me@Build-01.lan:22": "build-01",
		"ssh://dev.example":  "dev",
		"":                   "devbox",
		"tuios://10.0.0.5":   "10",
	} {
		if got := DefaultName(in); got != want {
			t.Errorf("DefaultName(%q) = %q, want %q", in, got, want)
		}
	}
}
