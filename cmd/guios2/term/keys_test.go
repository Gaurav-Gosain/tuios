package term

import (
	"slices"
	"testing"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/keys"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/guios/client"
	"github.com/Gaurav-Gosain/tuios/internal/guios/settings"
)

type keyRig struct {
	t        *testing.T
	tt       *ui.Tester
	p        *Pane
	l        *fakeLink
	r        *keys.Router
	ran      []string
	renaming *ui.Signal[bool]
	name     *ui.Signal[string]
}

func newKeyRig(t *testing.T) *keyRig {
	t.Helper()
	loadLib(t)
	k := &keyRig{t: t, l: newFakeLink(), renaming: ui.NewSignal(false), name: ui.NewSignal("")}
	k.p = New("p1", client.Local{NoStart: true}, settings.Default())
	k.p.open = func() (link, error) { return k.l, nil }
	k.r = keys.New(nil, keys.Options{
		Run: func(a keys.Action) {
			k.ran = append(k.ran, a.Name)
			if a.Name == "prefix_rename_window" {
				k.name.Set("")
				k.renaming.Set(true)
			}
		},
		Send: func(_ string, b []byte) { k.p.Terminal().Send(b) },
	})
	k.p.Keys = k.r
	k.tt = ui.NewTester(func() {
		k.p.View()
		ui.Dialog(k.renaming, func(ui.Element) {
			ui.TextInput(k.name).OnSubmit(func() { k.renaming.Set(false) }).Label("Name").AutoFocus()
		})
	}, 500, 300)
	k.tt.Frame()
	if !settle(k.tt, func() bool { return k.p.State.Peek() == Live }) {
		t.Fatal("the pane did not attach")
	}
	k.tt.Frame()
	t.Cleanup(k.p.Close)
	return k
}

func (k *keyRig) keyFor(action string) string {
	k.t.Helper()
	for _, c := range []string{",", "c", "x", "%", "\"", "n", "p", "r"} {
		if k.r.Registry().Action(config.TablePrefixMode, c) == action {
			return c
		}
	}
	k.t.Fatalf("no prefix key runs %s", action)
	return ""
}

var letterKeys = map[string]ui.Key{",": ui.KeyComma, "c": ui.KeyC, "x": ui.KeyX, "n": ui.KeyN, "p": ui.KeyP, "r": ui.KeyR}

func (k *keyRig) typeKey(c string, withKey bool) {
	key, ok := letterKeys[c]
	if !ok || !withKey {
		k.tt.Type(c)
		return
	}
	k.tt.KeyPress(0, key)
	k.tt.Type(c)
	k.tt.KeyRelease(0, key)
}

func (k *keyRig) sentSettles(want string) string {
	settle(k.tt, func() bool { return k.l.sent() == want })
	return k.l.sent()
}

// A prefix key runs its action once, and its letter reaches neither the
// pane nor a second action, whether the key comes as a press and its text
// or as its text alone. The leader typed twice sends the leader once.
//
// Ways it can go wrong: the action runs for the press and again for the
// text, the letter types into the pane, the key after the action is lost.
func TestKeyseqDoubleLetter(t *testing.T) {
	k := newKeyRig(t)
	c := k.keyFor("new_window")
	for _, withKey := range []bool{true, false} {
		k.tt.Burst(func() {
			k.tt.Key(ui.Ctrl, ui.KeyB)
			k.typeKey(c, withKey)
		})
	}
	if want := []string{"new_window", "new_window"}; !slices.Equal(k.ran, want) {
		t.Errorf("actions %q, want %q", k.ran, want)
	}
	k.tt.Burst(func() {
		k.tt.Key(ui.Ctrl, ui.KeyB)
		k.tt.Key(ui.Ctrl, ui.KeyB)
		k.typeKey("x", true)
	})
	if got := k.sentSettles("\x02x"); got != "\x02x" {
		t.Errorf("the pane got %q, want the leader once and then x", got)
	}
	if k.r.Armed.Peek() {
		t.Error("the router still waits for a key")
	}
}

// Text typed right after a prefix key that opens a dialog reaches the
// dialog's field, not the pane behind it, though it comes before the frame
// that shows the dialog.
func TestKeyseqTextBehindADialog(t *testing.T) {
	k := newKeyRig(t)
	c := k.keyFor("prefix_rename_window")
	k.tt.Burst(func() {
		k.tt.Key(ui.Ctrl, ui.KeyB)
		k.typeKey(c, true)
		k.tt.Type("build")
	})
	if got := k.name.Peek(); got != "build" {
		t.Errorf("the dialog's field has %q, want %q", got, "build")
	}
	if got := k.l.sent(); got != "" {
		t.Errorf("the pane behind the dialog got %q", got)
	}
}

// Text typed right after Enter submits a dialog reaches the pane the
// dialog goes back to, before the frame that hides the dialog.
func TestKeyseqTextBehindASubmit(t *testing.T) {
	k := newKeyRig(t)
	c := k.keyFor("prefix_rename_window")
	k.tt.Burst(func() {
		k.tt.Key(ui.Ctrl, ui.KeyB)
		k.typeKey(c, true)
	})
	if !k.renaming.Peek() {
		t.Fatal("the dialog did not open")
	}
	k.tt.Burst(func() {
		k.tt.Type("api")
		k.tt.Key(0, ui.KeyEnter)
		k.tt.Type("ls")
	})
	if got := k.name.Peek(); got != "api" {
		t.Errorf("the dialog's field has %q, want %q", got, "api")
	}
	if k.renaming.Peek() {
		t.Error("the dialog is still open")
	}
	if got := k.sentSettles("ls"); got != "ls" {
		t.Errorf("the pane got %q, want %q", got, "ls")
	}
}
