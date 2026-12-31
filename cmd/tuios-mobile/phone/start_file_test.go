package phone

import (
	"errors"
	"github.com/Gaurav-Gosain/tuios/internal/appui"
	"testing"
)

func TestNewAgentKeepsFileWhenSaveFails(t *testing.T) {
	r := newSendRig(t, nil)
	a := r.a
	a.out.keep = func([]byte) error { return errors.New("There is no space.") }
	a.form.files = []sentFile{{Name: "report.txt", Path: "/project/report.txt", Machine: sendTo.Machine}}
	log := &startLog{place: place{Machine: sendTo.Machine}, from: "previous", files: a.form.files,
		started: appui.StartedAgent{Session: sendTo.Session, Window: sendTo.Window, Harness: sendTo.Harness, Name: "reader"}}
	a.started(log, appui.NewAgent{Harness: sendTo.Harness}, nil)
	if len(a.out.all()) != 0 || len(a.form.files) != 1 || a.form.files[0].Name != "report.txt" {
		t.Error("The file disappeared from New after the message failed.")
	}
}
