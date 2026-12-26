//go:build linux

package session

import (
	"os"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
)

func TestCrewScopeUsage(t *testing.T) {
	dir := t.TempDir()
	if scopeUsage(dir) != nil {
		t.Fatal("absent scope has usage")
	}
	for file, data := range map[string]string{"memory.current": "314159\n", "cpu.stat": "user_usec 99\nusage_usec 1234567\nsystem_usec 1\n"} {
		if err := os.WriteFile(dir+"/"+file, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if st := scopeUsage(dir); st == nil || st.cpu != 1234567*time.Microsecond || st.rss != 314159 {
		t.Fatal(st)
	}
}

func BenchmarkCrewMap50(b *testing.B) {
	d, _ := startTestDaemonWith(b, &DaemonConfig{DisableAutoRestore: true})
	s, err := d.manager.CreateSession("bench", &SessionConfig{}, 80, 24)
	if err != nil {
		b.Fatal(err)
	}
	for range 50 {
		w, err := s.AddDaemonWindow("worker", nil)
		if err != nil {
			b.Fatal(err)
		}
		if _, _, err := s.ApplyAgentReport(w.ID, AgentReport{State: AgentStateWorking, Source: AgentSourceReport, Harness: "codex"}); err != nil {
			b.Fatal(err)
		}
	}
	for range crewLimit {
		s.crew.add("read", "lead", "worker", "")
	}
	for _, win := range s.GetState().Windows {
		d.sendMail(s, AgentMessage{Kind: agentMsgDirect, From: "lead", To: win.ID, Text: "Check the latest commit."})
	}
	cpu := func() int64 {
		var u unix.Rusage
		if err := unix.Getrusage(unix.RUSAGE_SELF, &u); err != nil {
			b.Fatal(err)
		}
		return u.Utime.Nano() + u.Stime.Nano()
	}
	w := crewWatch{last: d.crewSnapshot(nil, s)}
	if len(w.last.Samples) != 50 || len(w.last.Agents) != 50 {
		b.Fatalf("got %d samples and %d agents", len(w.last.Samples), len(w.last.Agents))
	}
	before := cpu()
	for b.Loop() {
		d.crewMeter.at = d.crewMeter.at.Add(-crewInterval)
		delta := w.changes(d.crewSnapshot(nil, s))
		if _, err := jsonx.Marshal(delta); err != nil {
			b.Fatal(err)
		}
	}
	b.ReportMetric(float64(cpu()-before)*100/float64(crewInterval)/float64(b.N), "percent-core")
}

func TestCrewMovedJobs(t *testing.T) {
	for group, want := range map[string]bool{
		"0::/panes/1\n":                         true,
		"1:cpu:/somewhere\n0::/panes/1/group\n": true,
		"0::/panes/10\n":                        false,
		"0::/jobs/active\n":                     false,
	} {
		if inCrewScope(group, "/panes/1") != want {
			t.Errorf("wrong accounting for %q", group)
		}
	}
}

func BenchmarkCrewScope50(b *testing.B) {
	const dir = "/sys/fs/cgroup/user.slice"
	if scopeUsage(dir) == nil {
		b.Skip("no cgroup counters")
	}
	var start, stop unix.Rusage
	if err := unix.Getrusage(unix.RUSAGE_SELF, &start); err != nil {
		b.Fatal(err)
	}
	for b.Loop() {
		for range 50 {
			if scopeUsage(dir) == nil {
				b.Fatal("lost cgroup counters")
			}
		}
	}
	if err := unix.Getrusage(unix.RUSAGE_SELF, &stop); err != nil {
		b.Fatal(err)
	}
	ns := stop.Utime.Nano() + stop.Stime.Nano() - start.Utime.Nano() - start.Stime.Nano()
	b.ReportMetric(float64(ns)*100/float64(crewInterval)/float64(b.N), "percent-core")
}
