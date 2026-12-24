package app

import (
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/openedcopy"
	"github.com/adrg/xdg"
)

func TestFarOpenRefreshOnlyConfirmedCopy(t *testing.T) {
	old := xdg.CacheHome
	xdg.CacheHome = t.TempDir()
	t.Cleanup(func() { xdg.CacheHome = old })
	root, err := openedcopy.Root()
	if err != nil {
		t.Fatal(err)
	}
	place := func(name string) openedcopy.Place {
		p, err := openedcopy.PlaceFor(root, "build", "/"+name, name)
		if err != nil {
			t.Fatal(err)
		}
		if err = os.MkdirAll(p.Dir, 0700); err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(p.Path, []byte("edited"), 0600); err != nil {
			t.Fatal(err)
		}
		if err = openedcopy.WriteRecord(p.Record, openedcopy.Record{Far: "old", Local: "old"}); err != nil {
			t.Fatal(err)
		}
		return p
	}
	a, b := place("a"), place("b")
	stat := func(string, string, map[string]any) (json.RawMessage, error) {
		return json.RawMessage(`{"exists":true,"info":{"kind":"file","size":12}}`), nil
	}
	copies := 0
	start := func(string, map[string]any, time.Duration) (json.RawMessage, error) {
		copies++
		return json.RawMessage(`{"id":"job"}`), nil
	}
	open := func(ask farOpenAsk) farOpenPreparedMsg {
		return prepareFarOpen(ask, config.FilesConfig{}, "", stat, start)
	}
	msg := open(farOpenAsk{host: "build", name: "a", path: "/a"})
	if msg.Ask == nil || copies != 0 {
		t.Fatal(msg)
	}
	if err = os.WriteFile(a.Path, []byte("edited again"), 0600); err != nil {
		t.Fatal(err)
	}
	msg = open(*msg.Ask)
	if msg.Ask == nil || copies != 0 {
		t.Fatal("stale confirmation", msg)
	}
	if msg = open(*msg.Ask); msg.Row == nil || copies != 1 {
		t.Fatal(msg, copies)
	}
	if data, err := os.ReadFile(b.Path); err != nil || string(data) != "edited" {
		t.Fatal("lost unrelated copy", err)
	}
}
