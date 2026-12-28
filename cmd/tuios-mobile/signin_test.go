package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/tailnet"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/tailnet/tailtest"
)

func soon(within time.Duration, ok func() bool) bool {
	for end := time.Now().Add(within); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		if ok() {
			return true
		}
	}
	return ok()
}

// TestTailscaleOfTheApp: one touch shows the page once, the list says which
// machine the app has already, and a sign-out ends it.
func TestTailscaleOfTheApp(t *testing.T) {
	c := tailtest.Control(t)
	tailtest.Computer(t, c, "studio")
	tailtest.Computer(t, c, "mini")
	c.RequireAuth = true

	dir := t.TempDir()
	list, _ := json.Marshal([]saved{{Name: "work", Addr: "studio." + tailtest.Domain + ":22", User: "me"}})
	if err := os.WriteFile(filepath.Join(dir, "machines.json"), list, 0o600); err != nil {
		t.Fatal(err)
	}
	node := tailnet.New(tailnet.Config{Dir: filepath.Join(dir, "tailnet"), Key: func() ([]byte, error) { return bytes.Repeat([]byte{7}, 32), nil }, ControlURL: c.HTTPTestServer.URL})
	t.Cleanup(node.Close)
	b, err := newBackendOn(dir, func() {}, node)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		for _, c := range b.conns {
			c.stop()
		}
	})
	app := b.tailscale().(*tailscale)
	pages := make(chan string, 9)
	app.open = func(url string) error { pages <- url; return nil }

	if st := app.State(); st.Phase != phone.TailnetOff {
		t.Fatalf("a new device is %+v", st)
	}
	app.SignIn()
	var url string
	select {
	case url = <-pages:
	case <-time.After(30 * time.Second):
		t.Fatalf("no page: %+v", app.State())
	}
	if st := app.State(); st.Phase != phone.TailnetSignIn || !st.Asked || st.Page == "" {
		t.Errorf("with the page open the app says %+v", st)
	}
	if !c.CompleteAuth(url) {
		t.Fatalf("%q is not the page to sign in at", url)
	}
	if !soon(30*time.Second, func() bool { return app.State().Phase == phone.TailnetOn }) {
		t.Fatalf("after the sign-in: %+v", app.State())
	}
	if len(pages) != 0 {
		t.Errorf("the page opens %d times more", len(pages))
	}
	if st := app.State(); st.Asked || st.Account == "" {
		t.Errorf("signed in: %+v", st)
	}
	known := map[string]string{}
	if !soon(30*time.Second, func() bool {
		found, err := app.Machines(t.Context())
		for _, m := range found {
			known[m.Name] = m.Known
		}
		return err == nil && len(known) == 2
	}) {
		t.Fatalf("the machines: %v", known)
	}
	if known["studio"] != "work" || known["mini"] != "" {
		t.Errorf("the app has these machines: %v", known)
	}
	if err := app.SignOut(t.Context()); err != nil {
		t.Fatal(err)
	}
	if st := app.State(); st.Phase != phone.TailnetOff {
		t.Errorf("signed out: %+v", st)
	}
}
