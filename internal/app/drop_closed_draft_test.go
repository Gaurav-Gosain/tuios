package app

import (
	"github.com/Gaurav-Gosain/tuios/internal/composer"
	"strings"
	"testing"
)

func TestDropWarnsAfterDraftCloses(t *testing.T) {
	m := new(OS)
	pd := &pendingDrop{host: "lab", paths: []string{"/tmp/report"}, comp: composer.New(composer.Options{})}
	m.transfers.drops = []*pendingDrop{pd}
	m.finishDrop(pd)
	if !pd.comp.Empty() {
		t.Fatal("changed a closed draft")
	}
	for _, l := range m.LogMessages {
		if l.Level == "WARN" && strings.Contains(l.Message, "lab") {
			return
		}
	}
	t.Fatal("no warning about the uploaded file")
}
