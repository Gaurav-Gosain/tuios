package plugins

import (
	"encoding/json"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

type answer struct {
	id           string
	allow, admin bool
}

type rig struct {
	a      *Approvals
	tt     *ui.Tester
	sent   []answer
	toasts []string
	posts  chan func()
}

func setup(t *testing.T) *rig {
	t.Helper()
	r := &rig{posts: make(chan func(), 8)}
	r.a = New(Deps{
		Notify: func(m string) { r.toasts = append(r.toasts, m) },
		Post:   func(fn func()) { r.posts <- fn },
		Approve: func(id, _ string, allow, admin bool) error {
			r.sent = append(r.sent, answer{id, allow, admin})
			return nil
		},
	})
	r.tt = ui.NewTester(func() {
		theme.Apply()
		ui.Current().Root().Style(s.Background(theme.Base), s.TextColor(theme.Text))
		r.a.View()
	}, 1000, 760)
	t.Cleanup(r.tt.Close)
	return r
}

func (r *rig) drain() {
	fn := <-r.posts
	fn()
	r.tt.Frame()
}

func ask(id string, grants ...string) session.PluginApprovalAsk {
	return session.PluginApprovalAsk{ID: id, Name: "Build status", Version: "1.2.0", Source: "folder /tmp/plugins/build-status",
		Trust: "t-" + id, Grants: grants, Runs: []string{"startup  sh watch.sh"}}
}

func (r *rig) send(asks ...session.PluginApprovalAsk) {
	b, _ := json.Marshal(session.PluginUIEvent{Asks: asks})
	r.a.Event(b)
	r.tt.Frame()
}

func TestAPluginIsAllowedAfterTheWord(t *testing.T) {
	r := setup(t)
	r.send(ask("dev.build-status", "ui"))
	if !r.tt.HasText(locales.PluginAllowTitle("Build status")) {
		t.Fatal("the dialog does not show")
	}
	if err := r.tt.Click(locales.PluginAllow()); err != nil {
		t.Fatal(err)
	}
	r.tt.Frame()
	if len(r.sent) != 0 {
		t.Fatal("Allow sent without the word")
	}
	if err := r.tt.Focus("allow"); err != nil {
		t.Fatal(err)
	}
	r.tt.Type("allow")
	r.tt.Key(0, ui.KeyEnter)
	r.drain()
	if len(r.sent) != 1 || r.sent[0] != (answer{"dev.build-status", true, false}) {
		t.Fatalf("sent %v", r.sent)
	}
	if r.tt.HasText(locales.PluginAllowTitle("Build status")) {
		t.Fatal("the dialog stays open")
	}
	if len(r.toasts) != 1 || r.toasts[0] != locales.PluginAllowed("dev.build-status") {
		t.Fatalf("toasts %v", r.toasts)
	}
}

func TestDenyAsksTwiceAndNotNowWaits(t *testing.T) {
	r := setup(t)
	r.send(ask("one"), ask("two", "admin"))
	if err := r.tt.Click(locales.PluginNotNow()); err != nil {
		t.Fatal(err)
	}
	r.tt.Frame()
	if len(r.sent) != 0 || r.a.cur.Peek() == nil || r.a.cur.Peek().ID != "two" {
		t.Fatal("Not now did not move to the next plugin")
	}
	if err := r.tt.Click(locales.PluginDeny()); err != nil {
		t.Fatal(err)
	}
	r.tt.Frame()
	if len(r.sent) != 0 || !r.tt.HasText(locales.PluginDenyAgain()) {
		t.Fatal("the first Deny did not ask again")
	}
	if err := r.tt.Click(locales.PluginDeny()); err != nil {
		t.Fatal(err)
	}
	r.drain()
	if len(r.sent) != 1 || r.sent[0] != (answer{"two", false, false}) {
		t.Fatalf("sent %v", r.sent)
	}
}

func TestPluginDialogFrame(t *testing.T) {
	if os.Getenv("GUIOS2_FRAMES") == "" {
		t.Skip("GUIOS2_FRAMES is not set")
	}
	for _, dark := range []bool{true, false} {
		r := setup(t)
		r.tt.SetScale(2)
		r.tt.SetDark(dark)
		r.send(ask("dev.build-status", "ui"))
		r.a.typed.Set("allow")
		r.tt.Frame()
		r.tt.Advance(300 * time.Millisecond)
		r.tt.Frame()
		name := "plugin-light.png"
		if dark {
			name = "plugin-dark.png"
		}
		writeFrame(t, r.tt, name)
	}
}

func writeFrame(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	dir := os.Getenv("GUIOS2_FRAMES")
	if dir == "" {
		return
	}
	f, err := os.Create(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, tt.Image()); err != nil {
		t.Fatal(err)
	}
}
