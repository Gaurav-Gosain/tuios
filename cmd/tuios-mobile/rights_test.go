//go:build mygo0

package main

import (
	"maps"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
)

func (r *touchRig) rightsAre(via string, allow []string) {
	r.t.Helper()
	b := r.app()
	defer stopAll(b)
	r.up(b, via, 20*time.Second)
	want := map[string]bool{}
	for _, name := range linkRights {
		want[name] = false
	}
	implied := map[string]string{"open": "preview", "respond": "transcripts"}
	for _, name := range allow {
		want[name] = true
		if also := implied[name]; also != "" {
			want[also] = true
		}
	}
	var got phone.Rights
	if !waitFor(10*time.Second, func() bool {
		got = b.Snapshot().Machines[0].Rights
		return maps.Equal(got.May, want)
	}) {
		r.t.Fatalf("over %s with allow = %q the app knows %+v", via, allow, got)
	}
	if got.Table != "[hosts.phone]" {
		r.t.Fatalf("over %s the table is %q", via, got.Table)
	}
}

// TestRightsAtConnect: the app knows what its device may do as soon as it is
// connected, and SSH and tuios:// give the same answer.
func TestRightsAtConnect(t *testing.T) {
	r := newTouchRig(t, "list", "mail")
	cases := [][]string{{"list"}}
	for _, name := range linkRights[1:] {
		cases = append(cases, []string{"list", name})
	}
	all := func(via string) {
		for _, allow := range cases {
			t.Run(via+" "+strings.Join(allow, ","), func(t *testing.T) {
				old := r.t
				r.t = t
				defer func() { r.t = old }()
				r.allow(allow...)
				r.run("config", "apply")
				r.rightsAre(via, allow)
			})
		}
	}
	all("SSH")
	r.serveTRP()
	r.learn()
	all("tuios://")
}

// TestNoListRight: a device that may not even read the panes is told which
// right is missing, and not that the computer is offline.
func TestNoListRight(t *testing.T) {
	r := newTouchRig(t, "write")
	b := r.app()
	var m phone.Machine
	if !waitFor(20*time.Second, func() bool {
		m = b.Snapshot().Machines[0]
		return strings.Contains(m.Advice+m.Status.Detail, "\"list\"")
	}) {
		t.Fatalf("the app does not name the right: %+v, advice %q", m.Status, m.Advice)
	}
	t.Logf("status %+v, advice %q", m.Status, m.Advice)
}

// TestViewOnlyPaneKeepsItsSize: without the write right the pane shows at
// once, the device sends no size for it, and it takes the size of the device
// when the right is given.
func TestViewOnlyPaneKeepsItsSize(t *testing.T) {
	r := newTouchRig(t, "list", "mail")
	id := r.pane("ready", "ready", "sh", "-c", "echo ready; cat")
	r.serveTRP()
	r.learn()
	b := r.app()
	r.up(b, "tuios://", 20*time.Second)
	p := b.OpenPane("devbox", "qa", id, func() {})
	t.Cleanup(p.Close)
	p.Fit(50, 20)
	start := time.Now()
	if !waitFor(10*time.Second, func() bool { return shows(p, "ready") }) {
		t.Fatalf("the pane does not show: %q", p.Err())
	}
	t.Logf("the pane shows after %v", time.Since(start))
	if live := p.(*livePane); live.sent != [2]int{} {
		t.Fatalf("the app sent the size %v", live.sent)
	}
	if cols, _ := p.Term().Size(); cols == 50 {
		t.Fatal("the pane took the size of a device that may only look")
	}
	r.allow("list", "mail", "write")
	r.run("config", "apply")
	time.Sleep(rightsAge)
	b.AskRights("devbox")
	if !waitFor(10*time.Second, func() bool { cols, _ := p.Term().Size(); return cols == 50 }) {
		t.Fatal("the pane does not take the size of the device after the right was given")
	}
}
