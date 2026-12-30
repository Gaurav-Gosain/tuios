package phone

import (
	"bytes"
	"io"
	"testing"
	"testing/synctest"
	"time"

	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

// TestPhotoAcrossCuts interrupts each request and checks the saved message and the retry destination.
func TestPhotoAcrossCuts(t *testing.T) {
	for _, cut := range []string{"offline", "check", "upload", "reply", "second check", "sleep", "replaced", "delivered"} {
		t.Run(cut, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				photo := []byte("picture")
				var id string
				var sent, checks, attempts int
				r := newSendRig(t, func(q dc.QueuedPrompt) (string, error) {
					attempts++
					if q.ID != id || q.Session != "web" || q.Window != "w1" || q.Text != "Review this." || len(q.Images) != 1 || !bytes.Equal(photo, q.Images[0]) {
						t.Errorf("changed message %v", q)
					}
					if cut == "upload" && attempts == 1 {
						return "", dc.BeforeRequest(io.ErrClosedPipe)
					}
					if sent > 0 {
						if q.Instance != "first" {
							t.Errorf("unbound retry on %q", q.Instance)
						}
						if cut == "replaced" {
							return "", dc.ErrOtherDaemon
						}
					}
					if err := q.Sending("first"); err != nil {
						return "", err
					}
					if sent == 0 {
						sent++
						switch cut {
						case "reply", "second check", "sleep", "replaced":
							return "", io.ErrUnexpectedEOF
						}
					}
					return "queued", nil
				})
				r.now = time.Now()
				r.b.call = func(_ string, out any) error {
					checks++
					if cut == "check" && checks == 1 || cut == "second check" && checks == 2 {
						return dc.BeforeRequest(io.ErrClosedPipe)
					}
					out.(*struct{ Images bool }).Images = true
					return nil
				}
				step := func() {
					r.a.step()
					synctest.Wait()
					r.a.step()
					synctest.Wait()
				}
				link := func(up bool) {
					r.b.set(func(m *Machine) {
						m.Status.State = dc.TransportDown
						if up {
							m.Status.State = dc.TransportUp
						}
					})
				}
				if cut == "offline" {
					link(false)
				}
				var err error
				id, err = r.a.send(sendTo, message{Text: "Review this.", Images: [][]byte{photo}})
				if err != nil {
					t.Fatal(err)
				}
				step()
				if cut == "second check" {
					r.now = r.now.Add(sendAgain)
					step()
				}
				link(false)
				r.a.SetAway(true)
				step()
				want := sendWaits
				switch cut {
				case "reply", "second check", "sleep", "replaced":
					want = sendUnsure
				case "delivered":
					want = ""
				}
				if got := r.state(id); got != want {
					t.Fatalf("at cut got %q, want %q", got, want)
				}
				if want != "" {
					var recovered outbox
					recovered.load(r.kept)
					saved := recovered.all()
					if len(saved) != 1 || saved[0].ID != id || len(saved[0].Images) != 1 || !bytes.Equal(saved[0].Images[0], photo) || saved[0].Text != "Review this." {
						t.Fatalf("lost message %v", saved)
					}
				}
				r.now = r.now.Add(sendAgain)
				if cut == "sleep" || cut == "offline" {
					r.now = r.now.Add(time.Hour)
				}
				step()
				r.a.SetAway(false)
				link(true)
				step()
				step()
				want = ""
				if cut == "sleep" || cut == "replaced" {
					want = sendAsks
				}
				if got := r.state(id); got != want || sent != 1 {
					t.Fatalf("after return got %q, want %q, received %d", got, want, sent)
				}
				wantTries := 1
				switch cut {
				case "reply", "second check", "upload", "replaced":
					wantTries = 2
				}
				if attempts != wantTries {
					t.Fatalf("got %d attempts, want %d", attempts, wantTries)
				}
			})
		})
	}
}

// TestPhotoRetryWindow keeps a lost reply from extending the first attempt's safety window.
func TestPhotoRetryWindow(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newSendRig(t, func(q dc.QueuedPrompt) (string, error) {
			if err := q.Sending("first"); err != nil {
				return "", err
			}
			return "", io.ErrUnexpectedEOF
		})
		r.a.Now = time.Now
		r.b.call = func(_ string, out any) error { out.(*struct{ Images bool }).Images = true; return nil }
		id, err := r.a.send(sendTo, message{Images: [][]byte{{1}}})
		if err != nil {
			t.Fatal(err)
		}
		for _, elapsed := range []time.Duration{0, 6 * time.Minute, 5 * time.Minute} {
			<-time.After(elapsed)
			r.a.step()
			synctest.Wait()
			r.a.step()
			synctest.Wait()
		}
		if r.state(id) != sendAsks || r.b.tries() != 2 {
			t.Fatalf("after 11 minutes got %q, %d attempts", r.state(id), r.b.tries())
		}
	})
}

// TestPhotoSleepDuringRetry simulates suspension between the check and the write on a retry.
func TestPhotoSleepDuringRetry(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var writes int
		started, resume := make(chan struct{}), make(chan struct{})
		r := newSendRig(t, func(q dc.QueuedPrompt) (string, error) {
			if q.Instance != "" {
				close(started)
				<-resume
			}
			if err := q.Sending("first"); err != nil {
				return "", err
			}
			writes++
			return "", io.ErrUnexpectedEOF
		})
		r.a.Now = time.Now
		r.b.call = func(_ string, out any) error { out.(*struct{ Images bool }).Images = true; return nil }
		id, err := r.a.send(sendTo, message{Images: [][]byte{{1}}})
		if err != nil {
			t.Fatal(err)
		}
		r.a.step()
		synctest.Wait()
		r.a.step()
		<-time.After(sendAgain)
		r.a.step()
		<-started
		r.a.SetAway(true)
		r.a.step()
		<-time.After(time.Hour)
		r.a.SetAway(false)
		close(resume)
		synctest.Wait()
		r.a.step()
		synctest.Wait()
		if writes != 1 || r.state(id) != sendAsks {
			t.Errorf("after suspension got %d writes and %q", writes, r.state(id))
		}
	})
}
