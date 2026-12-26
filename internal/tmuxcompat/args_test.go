package tmuxcompat

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestParseGlobal(t *testing.T) {
	cases := []struct {
		args     []string
		socket   string
		name     string
		version  bool
		rest     []string
		failWith string
	}{
		{args: []string{"-S", "/s", "list-panes"}, socket: "/s", rest: []string{"list-panes"}},
		{args: []string{"-S/s", "list-panes"}, socket: "/s", rest: []string{"list-panes"}},
		{args: []string{"-Lswarm", "has", "-t", "x"}, name: "swarm", rest: []string{"has", "-t", "x"}},
		{args: []string{"-2uS", "/s", "ls"}, socket: "/s", rest: []string{"ls"}},
		{args: []string{"-V"}, version: true, rest: []string{}},
		{args: []string{"-f", "/dev/null", "--", "-weird"}, rest: []string{"-weird"}},
		{args: []string{"-Q"}, failWith: "unknown option"},
		{args: []string{"-S"}, failWith: "requires an argument"},
	}
	for _, c := range cases {
		g, rest, err := ParseGlobal(c.args)
		if c.failWith != "" {
			if err == nil || !strings.Contains(err.Error(), c.failWith) {
				t.Errorf("ParseGlobal(%v) err = %v, want %q", c.args, err, c.failWith)
			}
			continue
		}
		if err != nil {
			t.Errorf("ParseGlobal(%v): %v", c.args, err)
			continue
		}
		if g.Socket != c.socket || g.Name != c.name || g.Version != c.version || !reflect.DeepEqual(rest, c.rest) {
			t.Errorf("ParseGlobal(%v) = %+v %v", c.args, g, rest)
		}
	}
}

func TestParseGlobalControlMode(t *testing.T) {
	for _, c := range []struct {
		args    []string
		control int
		rest    []string
	}{
		{[]string{"-C", "attach-session", "-t", "$0"}, 1, []string{"attach-session", "-t", "$0"}},
		{[]string{"-CC"}, 2, []string{}},
		{[]string{"-S", "/s", "-C", "attach"}, 1, []string{"attach"}},
		{[]string{"-uCS/s", "ls"}, 1, []string{"ls"}},
	} {
		g, rest, err := ParseGlobal(c.args)
		if err != nil {
			t.Errorf("ParseGlobal(%v): %v", c.args, err)
			continue
		}
		if g.Control != c.control || !reflect.DeepEqual(rest, c.rest) {
			t.Errorf("ParseGlobal(%v) = control %d rest %v, want %d %v", c.args, g.Control, rest, c.control, c.rest)
		}
	}
}

func TestSplitCommands(t *testing.T) {
	cases := []struct {
		in   []string
		want [][]string
	}{
		{[]string{"a", "x", ";", "b"}, [][]string{{"a", "x"}, {"b"}}},
		{[]string{"a", "x;", "b"}, [][]string{{"a", "x"}, {"b"}}},
		{[]string{"send", "echo a\\;"}, [][]string{{"send", "echo a;"}}},
		{[]string{";", "a", ";"}, [][]string{{"a"}}},
	}
	for _, c := range cases {
		if got := SplitCommands(c.in); !reflect.DeepEqual(got, c.want) {
			t.Errorf("SplitCommands(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestParseFlags(t *testing.T) {
	sp := spec{bools: "dhP", values: "tFl"}
	p, err := parseFlags("split-window", sp, []string{"-dP", "-t%1", "-F", "#{pane_id}", "-l", "70%", "--", "-x", "y"})
	if err != nil {
		t.Fatal(err)
	}
	if !p.Has('d') || !p.Has('P') || p.Has('h') {
		t.Errorf("bools = %v", p.flags)
	}
	if v, _ := p.Value('t'); v != "%1" {
		t.Errorf("-t = %q", v)
	}
	if v, _ := p.Value('F'); v != "#{pane_id}" {
		t.Errorf("-F = %q", v)
	}
	if !reflect.DeepEqual(p.Args, []string{"-x", "y"}) {
		t.Errorf("args = %q", p.Args)
	}
	p, err = parseFlags("x", sp, []string{"-d", "cmd", "-h"})
	if err != nil || !reflect.DeepEqual(p.Args, []string{"cmd", "-h"}) || p.Has('h') {
		t.Errorf("flags after the first argument were read: %v %v", p.Args, err)
	}
	if _, err := parseFlags("x", sp, []string{"-Z"}); err == nil {
		t.Error("an unknown flag was accepted")
	}
	if _, err := parseFlags("x", sp, []string{"-t"}); err == nil {
		t.Error("a value flag with no value was accepted")
	}
}

func TestExpand(t *testing.T) {
	vars := map[string]string{"pane_id": "%3", "pane_active": "1", "window_index": "2", "session_name": "work", "empty": "", "zero": "0"}
	cases := []struct {
		in, want string
		missing  []string
	}{
		{"#{pane_id}", "%3", nil},
		{"#D #I #S", "%3 2 work", nil},
		{"## #{pane_id}", "# %3", nil},
		{"#{?pane_active,yes,no}", "yes", nil},
		{"#{?zero,yes,no}", "no", nil},
		{"#{?empty,yes,}", "", nil},
		{"#{?pane_active,#{pane_id},x}", "%3", nil},
		{"#{?pane_active,a#,b,c}", "a,b", nil},
		{"#{==:#{window_index},2}", "1", nil},
		{"#{!=:#{window_index},2}", "0", nil},
		{"#[fg=red]#{pane_id}#[default]", "#[fg=red]%3#[default]", nil},
		{"#{nope}-#{pane_id}", "-%3", []string{"nope"}},
		{"#{t:window_activity}", "", []string{"window_activity"}},
		{"#{S:#{session_name}}", "", []string{"modifier S"}},
		{"#{unclosed", "#{unclosed", nil},
	}
	for _, c := range cases {
		got, missing := Expand(c.in, vars)
		if got != c.want || !reflect.DeepEqual(missing, c.missing) {
			t.Errorf("Expand(%q) = %q %v, want %q %v", c.in, got, missing, c.want, c.missing)
		}
	}
}

// TestShimSocketPathsCompareResolved: -S given relative to the working
// directory, or through a link to the shim's directory (macOS /var and
// /private/var), still names the shim's socket.
func TestShimSocketPathsCompareResolved(t *testing.T) {
	real := t.TempDir()
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(link, "tmux")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	viaReal := filepath.Join(real, "tmux", "socket")
	if !IsShimSocket(viaReal, dir) || !ForShim(Global{Socket: viaReal}, "", dir) {
		t.Errorf("%s is not taken as the socket of %s", viaReal, dir)
	}
	if !InShimDir(filepath.Join(real, "tmux", "p", "1.sock"), dir) {
		t.Error("a path inside the linked directory is not taken as the shim's")
	}
	t.Chdir(filepath.Join(real, "tmux"))
	if !IsShimSocket("socket", dir) || !IsShimSocket("./p/../socket", dir) {
		t.Error("a relative -S is not taken as the shim's socket")
	}
	if IsShimSocket("other", dir) || IsShimSocket(filepath.Join(real, "socket"), dir) {
		t.Error("another path is taken as the shim's socket")
	}
}

func TestDispatchFlagErrors(t *testing.T) {
	s := &Shim{}
	for _, tc := range []struct{ cmd, arg, want string }{
		{"splitw", "-?", "split-window: unknown flag -?"},
		{"show-window-options", "-t", "show-window-options: -t needs a value"},
		{"next-window", "-t", "next-window: -t needs a value"},
		{"previous-window", "-?", "previous-window: unknown flag -?"},
		{"swap-pane", "-?", "swap-pane: unknown flag -?"},
		{"wait-for", "-?", "wait-for: unknown flag -?"},
		{"pipe-pane", "-t", "pipe-pane: -t needs a value"},
		{"run-shell", "-t", "run-shell: -t needs a value"},
		{"if-shell", "-?", "if-shell: unknown flag -?"},
	} {
		outcome, detail, err := s.runOne(tc.cmd, []string{tc.arg})
		if outcome != OutcomeUnsupported || detail != nil || err == nil || err.Error() != tc.want {
			t.Errorf("%s %s: got %q, %v, %v, want unsupported with %q", tc.cmd, tc.arg, outcome, detail, err, tc.want)
		}
	}
}
