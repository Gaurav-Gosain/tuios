package phone

import (
	"errors"
	"testing"
	"testing/synctest"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/files"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

type lateFolder struct {
	*talkBack
	begin, finish chan struct{}
}

func (b *lateFolder) Windows(string, string) ([]dc.WindowRow, error) {
	b.begin <- struct{}{}
	<-b.finish
	return nil, errors.New("short outage")
}

type noCopies struct{ Files }

func (noCopies) Copies() []files.Copy { return nil }
func (noCopies) KeepOnly([]string)    {}

// TestALateFolderReadsAgain: the first look for the folder of a project fails
// after the machine is back, and the page looks again by itself.
func TestALateFolderReadsAgain(t *testing.T) {
	r := newTalk(t, 2, 393, 852, Hooks{Files: noCopies{}})
	b := &lateFolder{r.b, make(chan struct{}, 50), make(chan struct{})}
	r.a.B = b
	r.a.start(TabHome, Route{Kind: routeFiles, Machine: "devbox", Session: "web", Title: "web"})
	r.until("folder lookup", func() bool { return len(b.begin) > 0 })
	for _, up := range []bool{false, true} {
		r.b.set(func(m *Machine) {
			m.State.Up = up
			m.Status.State = dc.TransportDown
			if up {
				m.Status.State = dc.TransportUp
			}
		})
		r.a.Redraw()
		r.settle()
	}
	close(b.finish)
	r.until("another lookup", func() bool { return len(b.begin) > 1 })
}

// TestALateMessageReadsAgain: the read of a message fails after the machine is
// back, and the app reads it again by itself, one time.
func TestALateMessageReadsAgain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := askApp(t, 393, 852)
		reads, done := make(chan bool, 40), make(chan struct{})
		r.b.call = func(v string, _ map[string]any, _ any) error {
			if v == "read-agent-messages" {
				reads <- true
				<-done
				return errors.New("old read failed")
			}
			return nil
		}
		r.items(letter("m1"))
		r.openItem("m1")
		r.until("first read", func() bool { return len(reads) == 1 })
		r.link(dc.TransportDown, 1)
		r.settle()
		r.link(dc.TransportUp, 1)
		r.settle()
		close(done)
		r.until("another read", func() bool { return len(reads) == 2 })
		for range 8 {
			r.settle()
			synctest.Wait()
		}
		if len(reads) != 2 {
			t.Errorf("%d reads", len(reads))
		}
	})
}
