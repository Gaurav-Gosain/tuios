package federation

import (
	"strings"
	"testing"
)

// TestTableRefusesReservedAndMalformedNames guards the addressing rule in
// section 3: a name becomes a qualifier in host:target, so a name carrying a
// colon would make an address readable two ways, and `local` already means this
// machine.
func TestTableRefusesReservedAndMalformedNames(t *testing.T) {
	table, problems := NewTable([]Host{
		{Name: "build", Addr: "gaurav@buildbox"},
		{Name: "local", Addr: "somewhere"},
		{Name: "has:colon", Addr: "somewhere"},
		{Name: "noaddr"},
		{Name: "build", Addr: "second"},
	})

	if got := table.Names(); len(got) != 1 || got[0] != "build" {
		t.Fatalf("table holds %v, want just [build]", got)
	}
	if len(problems) != 4 {
		t.Fatalf("got %d problems, want 4: %v", len(problems), problems)
	}
	joined := strings.Join(errStrings(problems), " | ")
	for _, want := range []string{"local", "has:colon", "noaddr", "already used"} {
		if !strings.Contains(joined, want) {
			t.Errorf("problems do not mention %q: %s", want, joined)
		}
	}
	h, err := table.Lookup("build")
	if err != nil {
		t.Fatalf("lookup build: %v", err)
	}
	if h.Addr != "gaurav@buildbox" {
		t.Errorf("build addr is %q, want gaurav@buildbox", h.Addr)
	}
}

func errStrings(errs []error) []string {
	out := make([]string, 0, len(errs))
	for _, e := range errs {
		out = append(out, e.Error())
	}
	return out
}

// TestAHostInTheTableIsStillTheHostInTheConfig: the table fills in the
// transport, so an entry with none is the same host when the config is read
// again.
//
// Negative control: with SameHost comparing the transports as written, the
// host with no transport reads as changed.
func TestAHostInTheTableIsStillTheHostInTheConfig(t *testing.T) {
	plain := Host{Name: "build", Addr: " me@build "}
	table, problems := NewTable([]Host{plain})
	if len(problems) > 0 {
		t.Fatal(problems)
	}
	kept, err := table.Lookup("build")
	if err != nil {
		t.Fatal(err)
	}
	if !SameHost(kept, plain) {
		t.Errorf("%+v reads as changed from %+v", plain, kept)
	}
	moved := plain
	moved.Transport = TransportTRP
	if SameHost(kept, moved) {
		t.Error("a host that moved to trp reads as the same")
	}
}
