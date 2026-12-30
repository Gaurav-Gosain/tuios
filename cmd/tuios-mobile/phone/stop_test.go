package phone_test

import (
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phonetest"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

type keysSent struct {
	mu   sync.Mutex
	keys []string
	why  string
}

func (k *keysSent) on(b *phonetest.Backend) {
	if b.On == nil {
		b.On = map[string]func(string, map[string]any) (any, error){}
	}
	b.On["send-keys"] = func(_ string, p map[string]any) (any, error) {
		k.mu.Lock()
		defer k.mu.Unlock()
		k.keys = append(k.keys, fmt.Sprint(p["keys"], " ", p["expect"].(dc.Expect).NoQuestion))
		if k.why != "" {
			return nil, &dc.VerbCallError{Code: dc.ErrVerbConditionFailed, Message: "no", Hint: &dc.VerbHint{Param: "expect." + k.why}}
		}
		return map[string]any{}, nil
	}
}

func (k *keysSent) all() string {
	k.mu.Lock()
	defer k.mu.Unlock()
	return strings.Join(k.keys, ", ")
}

var stopPlaces = []struct {
	name, key, not string
	many           bool
	open           func(t *testing.T, prep func(*phonetest.Backend)) (r *rig, press func())
}{
	{name: "the key bar", key: "Escape", not: "Not stopped. ", open: inPane("Stop")},
	{name: "the mode of the key bar", key: "BTab", not: "Mode not changed. ", open: inPane("Mode")},
	{name: "the chat", key: "Escape", not: "Not stopped. ", open: func(t *testing.T, prep func(*phonetest.Backend)) (*rig, func()) {
		r := openBilling(t, thePhone, 1, prep)
		return r, func() { r.tap("Stop") }
	}},
	{name: "a helper", key: "Escape", not: "Not stopped. ", open: inHelpers("Stop parser-tests")},
	{name: "all helpers", key: "Escape", not: "Not stopped. ", many: true, open: inHelpers("Stop all")},
}

func inPane(key string) func(*testing.T, func(*phonetest.Backend)) (*rig, func()) {
	return func(t *testing.T, prep func(*phonetest.Backend)) (*rig, func()) {
		r := openPane(t, aPhone, "w1", func(b *phonetest.Backend) {
			for i := range b.Machines[0].State.Agents {
				b.Machines[0].State.Agents[i].State = dc.AgentWorking
			}
		})
		r.b.Change(func() { prep(r.b) })
		return r.rig, func() { r.press(key) }
	}
}

func inHelpers(button string) func(*testing.T, func(*phonetest.Backend)) (*rig, func()) {
	return func(t *testing.T, prep func(*phonetest.Backend)) (*rig, func()) {
		r := openBilling(t, thePhone, 1, func(b *phonetest.Backend) { b.AddCrew(15); prep(b) })
		r.tap(crewLine(15, true))
		return r, func() { r.tap(button) }
	}
}

// TestNoStopRejectsAQuestion: a question that arrives after the look of the app
// and before the key gets no key. The app says so, and the next press works.
func TestNoStopRejectsAQuestion(t *testing.T) {
	for _, c := range stopPlaces {
		t.Run(c.name, func(t *testing.T) {
			k := &keysSent{why: dc.ExpectNoQuestion}
			r, press := c.open(t, k.on)
			press()
			r.until("the app says why", func() bool { return strings.Contains(strings.Join(r.Texts(), "\n"), c.not) })
			if said := strings.Join(r.Texts(), "\n"); !strings.Contains(said, " asks you something. Answer it first.") {
				t.Errorf("the reason is not there: %q", said)
			}
			first := strings.Count(k.all(), c.key+" true")
			if first == 0 || c.many != (first > 1) || strings.Contains(k.all(), "nil") {
				t.Fatalf("the machine got %q", k.all())
			}
			k.mu.Lock()
			k.why = ""
			k.mu.Unlock()
			r.settle()
			press()
			r.until("the next press goes", func() bool { return strings.Count(k.all(), c.key+" true") > first })
		})
	}
}

// TestNoStopWhileAQuestionShows: with a question on the screen of the agent, no
// place sends the key at all.
func TestNoStopWhileAQuestionShows(t *testing.T) {
	for _, c := range stopPlaces {
		t.Run(c.name, func(t *testing.T) {
			k := &keysSent{}
			r, press := c.open(t, func(b *phonetest.Backend) {
				k.on(b)
				b.Asks = dc.Prompt{Found: true}
			})
			press()
			r.until("the app says why", func() bool { return strings.Contains(strings.Join(r.Texts(), "\n"), c.not) })
			if k.all() != "" {
				t.Errorf("the machine got %q", k.all())
			}
		})
	}
}

// TestStopHoldsForThePane: a second press while the first is on its way sends
// nothing more, also from another place of the app.
func TestStopHoldsForThePane(t *testing.T) {
	k := &keysSent{}
	r := openBilling(t, thePhone, 1, func(b *phonetest.Backend) { b.AddCrew(15); k.on(b) })
	r.tap(crewLine(15, true))
	r.tap("Stop parser-tests")
	r.until("the key", func() bool { return k.all() != "" })
	r.tap("Stop parser-tests")
	r.settle()
	if got := k.all(); got != "Escape true" {
		t.Errorf("the machine got %q", got)
	}
}

// TestStopSaysThatItIsOnItsWay: with a text in the box the button has no word, so
// its sign changes. When the work goes on, the app says so and Stop works again.
func TestStopSaysThatItIsOnItsWay(t *testing.T) {
	k := &keysSent{}
	r := openBilling(t, thePhone, 1, k.on)
	r.tap(talkField)
	r.Type("one more thing")
	r.settle()
	face := func() []byte {
		i, ok := r.AccessNamed("Stop")
		if !ok {
			if i, ok = r.AccessNamed("Stopping"); !ok {
				t.Fatalf("no Stop: %q", r.Texts())
			}
		}
		img := r.Image()
		by := float32(img.Rect.Dx()) / thePhone.w
		var out []byte
		for y := i.Bounds.Y + 10; y < i.Bounds.Y+i.Bounds.H-10; y++ {
			for x := i.Bounds.X + 10; x < i.Bounds.X+i.Bounds.W-10; x++ {
				out = append(out, img.RGBAAt(int(x*by), int(y*by)).R)
			}
		}
		return out
	}
	was := face()
	start := r.Now()
	r.tap("Stop")
	const notice = "billing-split still works. Press Stop again, or open its terminal."
	at := func(d time.Duration) { r.Advance(d - r.Now().Sub(start)) }
	at(9 * time.Second)
	r.hides(notice)
	if !r.named("Stopping") || slices.Equal(face(), was) {
		t.Error("the button looks as before the press")
	}
	at(11 * time.Second)
	r.sees(notice)
	if !r.named("Stop") {
		t.Error("Stop does not come back")
	}
	at(15 * time.Second)
	r.hides(notice)
	r.until("the key", func() bool { return k.all() != "" })
}

// TestNoStopForAnotherAgent: another agent takes the pane before the key. It
// gets no key.
func TestNoStopForAnotherAgent(t *testing.T) {
	for _, why := range []string{dc.ExpectHarness, dc.ExpectConversation} {
		k := &keysSent{why: why}
		r := openBilling(t, thePhone, 1, k.on)
		r.tap("Stop")
		r.until("the app says why", func() bool { return strings.Contains(strings.Join(r.Texts(), "\n"), "is no longer in this terminal.") })
	}
}
