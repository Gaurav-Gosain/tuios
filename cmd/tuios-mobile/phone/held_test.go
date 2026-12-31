package phone

import (
	"testing"
	"testing/synctest"
	"time"
)

type closingPanes struct {
	*shellsBackend
	closed chan string
}

func (b *closingPanes) CallAs(t Target, verb string, params map[string]any, _ any) error {
	_, err := b.Do(t.Machine, verb, params)
	return err
}

func (b *closingPanes) Do(_ string, v string, p map[string]any) (map[string]any, error) {
	if v == "close-window" {
		b.closed <- p["window"].(string)
	}
	return nil, nil
}

func TestAHeldCloseEndsNoOtherPane(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := &closingPanes{inShells("one", "two", "three"), make(chan string, 2)}
		_, tt := openWith(t, b, onePane("one"), nil, 393, 852, 1)
		for range 40 {
			frames(tt)
			synctest.Wait()
			if _, ok := tt.AccessNamed("Close one"); ok {
				break
			}
		}
		x, ok := tt.AccessNamed("Close one")
		if !ok {
			t.Fatal(tt.Texts())
		}
		pt := centre(x)
		tt.Press(pt, 0)
		tt.Frame()
		b.panes["one"].ended = true
		b.panes["one"].changed()
		frames(tt)
		tt.Release(pt)
		for range 12 {
			frames(tt)
			synctest.Wait()
		}
		select {
		case name := <-b.closed:
			t.Errorf("pressed Close one, got close-window %s", name)
		default:
		}
	})
}

func TestAHeldUndoLeavesTheNextNotice(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := openTalk(t, 2, 393, 852)
		got := make(chan string, 2)
		offer := func(w string) { r.a.say("Started "+w, func() error { got <- w; return nil }) }
		offer("one")
		r.settle()
		x, ok := r.AccessNamed("Undo")
		if !ok {
			t.Fatal(r.Texts())
		}
		pt := centre(x)
		r.Press(pt, 0)
		r.Frame()
		offer("two")
		r.Advance(time.Millisecond * 40)
		r.Release(pt)
		r.settle()
		select {
		case who := <-got:
			if who == "two" {
				t.Error("held Undo for one, ran Undo for two")
			}
		case <-time.After(50 * time.Millisecond):
		}
	})
}
