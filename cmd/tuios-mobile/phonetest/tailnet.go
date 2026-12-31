package phonetest

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
)

// Tailnet is a phone.Tailnet with fixed data. Changed runs after each change of
// its state.
type Tailnet struct {
	Changed func()
	Now     func() time.Time
	Fail    error
	// Slow holds the list of machines back until the app gives up.
	Slow bool

	mu    sync.Mutex
	state phone.TailnetState
	list  []phone.TailnetMachine
}

// NewTailnet is a tailnet in the state st, with a machine of each kind.
func NewTailnet(st phone.TailnetState) *Tailnet {
	return &Tailnet{state: st, Now: func() time.Time { return Now }, list: []phone.TailnetMachine{
		{Name: "studio", Host: "studio.tail1.ts.net", Online: true, Tuios: true, Known: "studio"},
		{Name: "render-box-with-a-very-long-name-in-the-garage", Host: "render.tail1.ts.net", Online: true, Tuios: true},
		{Name: "mini", Host: "mini.tail1.ts.net", Online: true, Tuios: true},
		{Name: "nas", Host: "nas.tail1.ts.net", Online: true},
		{Name: "old-laptop", Host: "old-laptop.tail1.ts.net", Seen: Now.Add(-26 * time.Hour)},
	}}
}

// SignInPage is the page of a sign-in that waits.
const SignInPage = "https://login.tailscale.com/a/0123456789ab"

// SignedIn is the state of a node in its tailnet.
func SignedIn() phone.TailnetState {
	return phone.TailnetState{Phase: phone.TailnetOn, Account: "ada\x40example.com", Name: "tuios-tablet", Expires: Now.Add(120 * 24 * time.Hour)}
}

// Set changes the state.
func (t *Tailnet) Set(st phone.TailnetState) {
	t.mu.Lock()
	t.state = st
	t.mu.Unlock()
	if t.Changed != nil {
		t.Changed()
	}
}

// Clear takes every machine out of the tailnet.
func (t *Tailnet) Clear() { t.list = nil }

func (t *Tailnet) State() phone.TailnetState {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.state
}

func (t *Tailnet) SignIn() {
	st := t.State()
	t.Set(phone.TailnetState{Phase: phone.TailnetSignIn, Asked: true, Since: t.Now().Add(-12 * time.Second), Page: SignInPage, Expired: st.Expired})
}

func (t *Tailnet) ShowPage() {}

func (t *Tailnet) Cancel() {
	if t.State().Expired {
		t.Set(phone.TailnetState{Phase: phone.TailnetSignIn, Expired: true})
		return
	}
	t.Set(phone.TailnetState{})
}

func (t *Tailnet) SignOut(context.Context) error {
	t.Set(phone.TailnetState{})
	return t.Fail
}

func (t *Tailnet) Machines(ctx context.Context) ([]phone.TailnetMachine, error) {
	if t.Slow {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	if t.Fail != nil {
		return nil, errors.Join(errors.New("no answer"), t.Fail)
	}
	return t.list, nil
}
