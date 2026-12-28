package panescope

import (
	"os"
	"testing"
)

const (
	userSlice = "/user.slice/user-1000.slice/user@1000.service/app.slice/"
	daemonAt  = userSlice + "tuios-daemon.service"
)

// TestMayHold: the scope of a pane says whose pane it is, so a process that
// left its pane is known after the pane closed and after the daemon was
// replaced. Another daemon's pane says nothing. What cannot be read, and a
// name of an older tuios, counts only for a daemon that is a service.
func TestMayHold(t *testing.T) {
	Own("/run/user/1000/tuios/tuios.sock")
	mine := ownMark()
	mineScope := scopeName(mine, 4711)
	Own("/run/user/1000/other/tuios.sock")
	other := scopeName(ownMark(), 4711)
	Own("/run/user/1000/tuios/tuios.sock")
	if ownMark() != mine {
		t.Fatalf("the same socket gives the marks %q and %q", mine, ownMark())
	}
	if other == mineScope {
		t.Fatalf("two daemons name the scope of a pane %q", other)
	}
	service := place{mark: mine, service: true, unit: daemonAt}
	loose := place{mark: mine}
	for name, c := range map[string]struct {
		place place
		path  string
		known bool
		want  bool
	}{
		"own pane":                         {service, userSlice + mineScope, true, true},
		"below an own pane":                {service, userSlice + mineScope + "/child", true, true},
		"own pane, daemon now no service":  {loose, userSlice + mineScope, true, true},
		"pane of another daemon":           {service, userSlice + other, true, false},
		"pane of an older tuios":           {service, userSlice + "tuios-pane-4711.scope", true, true},
		"older pane, daemon is no service": {loose, userSlice + "tuios-pane-4711.scope", true, false},
		"the daemon's own unit":            {service, daemonAt, true, true},
		"below the daemon's own unit":      {service, daemonAt + "/x", true, true},
		"a unit with a longer name":        {service, daemonAt + "2.service", true, false},
		"a terminal from the desktop":      {service, userSlice + "app-kitty-1.scope", true, false},
		"a login over SSH":                 {service, "/user.slice/user-1000.slice/session-4.scope", true, false},
		"a cgroup an agent made":           {service, userSlice + "agent-shell", true, true},
		"the same, daemon is no service":   {loose, userSlice + "agent-shell", true, false},
		"a service of the desktop":         {service, userSlice + "app-kitty@1.service", true, false},
		"unknown, daemon is a service":     {service, "", false, true},
		"unknown, daemon is no service":    {loose, "", false, false},
	} {
		if got := c.place.mayHold(c.path, c.known); got != c.want {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
}

// TestOwnUnit: only a daemon that systemd started has a unit of its own. One
// that started in a terminal shares the unit of that terminal with the shell
// of the person.
func TestOwnUnit(t *testing.T) {
	const pid = 321
	for name, c := range map[string]struct {
		cgroup, main, want string
	}{
		"systemd started it":    {"0::" + daemonAt + "\n", "321", daemonAt},
		"a terminal's unit":     {"0::" + userSlice + "app-kitty@1.service\n", "99", ""},
		"no word from systemd":  {"0::" + daemonAt + "\n", "", ""},
		"a system service":      {"0::/system.slice/tuios.service\n", "321", ""},
		"a scope":               {"0::" + userSlice + "app-kitty-1.scope\n", "321", ""},
		"the first cgroup kind": {"1:name=systemd:" + daemonAt + "\n", "321", ""},
	} {
		if got := unitOf(c.cgroup, c.main, pid); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}

// TestMayHoldOutsideAService: a daemon that is no service has no doubt about
// a process that is in no pane of it, and none about one that has ended.
func TestMayHoldOutsideAService(t *testing.T) {
	if _, service := serviceSlice(); service {
		t.Skip("the test runs in a user service")
	}
	for _, pid := range []int{os.Getpid(), 1 << 30} {
		if MayHold(pid) {
			t.Errorf("the process %d counts as one of a pane", pid)
		}
	}
}
