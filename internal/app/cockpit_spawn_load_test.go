package app

import (
	"slices"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/federation"
)

func TestSpawnRankKeepsTiesAndSelection(t *testing.T) {
	m := &OS{
		LocalLoad: federation.Load{Cores: 4, Load1: 3},
		FederationHosts: []FederationHost{
			{Name: "down", Status: "down", Cores: 8, LoadOK: true},
			{Name: "unknown", Status: "up", Cores: 8},
			{Name: "west", Status: "up", Cores: 4, LoadOK: true},
			{Name: "east", Status: "up", Cores: 4, LoadOK: true},
		},
	}
	s := &spawnSheet{machines: []spawnMachine{{host: "east"}}}
	m.spawnRank(s)
	var hosts []string
	for _, machine := range s.machines {
		if !machine.any {
			hosts = append(hosts, machine.host)
		}
	}
	if want := []string{"west", "east", "", "unknown", "down"}; !slices.Equal(hosts, want) {
		t.Fatalf("machine order = %q, want %q", hosts, want)
	}
	if got := s.machines[s.machine].host; got != "east" {
		t.Errorf("selected machine = %q, want east", got)
	}
}

// The new-agent form ranks machines by the load their daemons report. A
// load a daemon could not read comes with its cores and a load of 0, which
// must rank as unknown, not as an idle machine.
func TestSpawnRankTakesOnlyALoadTheDaemonRead(t *testing.T) {
	yes, no := true, false
	m := &OS{AttachedHost: "far", LocalLoad: federation.Load{Cores: 4, Load1: 3.5, LoadOK: &yes}}
	s := &spawnSheet{}
	m.spawnRank(s)
	if l := s.machines[0]; !l.loadOK || l.load != 3.5 || l.cores != 4 {
		t.Errorf("attached, the local row is cores %d load %.2f known %v, want the daemon's 4, 3.50, true", l.cores, l.load, l.loadOK)
	}
	m.LocalLoad = federation.Load{Cores: 4, LoadOK: &no}
	m.spawnRank(s)
	if l := s.machines[0]; l.loadOK {
		t.Errorf("a load the daemon could not read ranks as known, load %.2f", l.load)
	}
	m.LocalLoad = federation.Load{Cores: 4, Load1: 1}
	m.spawnRank(s)
	if l := s.machines[0]; !l.loadOK || l.load != 1 {
		t.Errorf("a load from an older daemon ranks as unknown")
	}
}
