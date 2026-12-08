package tuie2e

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

var pairedCommand = regexp.MustCompile(` stdio-proxy --as phone --pair [A-Z2-7]{26}$`)

func pairIDIn(t *testing.T, cfgPath, device string) string {
	t.Helper()
	cfg, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatalf("read %s: %v", cfgPath, err)
	}
	m := regexp.MustCompile(`(?m)^\[hosts\.` + regexp.QuoteMeta(device) + `\]\n(?:[a-z_]+ = .*\n)*?pair = "([A-Z2-7]{26})"\n`).FindStringSubmatch(string(cfg))
	if m == nil {
		t.Fatalf("ASSERTION: [hosts.%s] holds no pair id:\n%s", device, cfg)
	}
	return m[1]
}

func removeHostTableByHand(t *testing.T, cfgPath, device string) string {
	t.Helper()
	cfg, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	start := strings.Index(string(cfg), "[hosts."+device+"]")
	if start < 0 {
		t.Fatalf("no [hosts.%s] table:\n%s", device, cfg)
	}
	end := len(cfg)
	if i := strings.Index(string(cfg[start+1:]), "\n["); i >= 0 {
		end = start + 1 + i + 1
	}
	stripped := string(cfg[:start]) + string(cfg[end:])
	if err := os.WriteFile(cfgPath, []byte(stripped), 0o600); err != nil {
		t.Fatal(err)
	}
	return stripped
}

const otherPairingRefusal = "belongs to another pairing than the [hosts.phone] table"

// TestAPairedKeyStaysOutUnderALaterTable pairs a phone, loses its table the
// way a key in a file hosts remove does not clean does, and then adds a
// [hosts.phone] table with tuios hosts add. The old key must not list panes
// through the new table, and after a restart of the far daemon it must not
// type into one. tuios pair writes a pair id in the table and in the key's
// forced command, and the new table does not hold it.
func TestAPairedKeyStaysOutUnderALaterTable(t *testing.T) {
	p := setupPairedLink(t, "phone")
	var tr transcript
	defer tr.save(t, "pair-rebind.txt")
	cfgPath := filepath.Join(xdgDir(p.remote, "XDG_CONFIG_HOME"), "tuios", "config.toml")

	id := pairIDIn(t, cfgPath, "phone")
	keys, _ := os.ReadFile(p.ak)
	tr.add("authorized_keys after pairing:\n%s", keys)
	if !strings.Contains(string(keys), " stdio-proxy --as phone --pair "+id+"\"") {
		t.Fatalf("ASSERTION: the forced command does not carry the pair id %s of [hosts.phone]:\n%s", id, keys)
	}
	if out, err := tuiosCLIEnv(t, p.base, p.env, "list-windows", "-s", "studio:far"); err != nil {
		t.Fatalf("a listing over the paired key was refused before the change: %v\n%s", err, out)
	}

	tr.add("config.toml with [hosts.phone] removed by hand:\n%s", removeHostTableByHand(t, cfgPath, "phone"))
	out, err := tuiosCLIEnv(t, p.remote, []string{"TUIOS_SSH=/bin/false"}, "hosts", "add", "phone", "phone.invalid")
	tr.add("far$ tuios hosts add phone phone.invalid: %v\n%s", err, out)
	if err != nil {
		t.Fatalf("hosts add phone failed: %v\n%s", err, out)
	}
	cfg, _ := os.ReadFile(cfgPath)
	tr.add("config.toml after hosts add:\n%s", cfg)

	live := waitTextOf(t, "the old key still lists panes under the table hosts add wrote", 20*time.Second, func() string {
		out, err := tuiosCLIEnv(t, p.base, p.env, "list-windows", "-s", "studio:far")
		if err == nil {
			return "allowed: " + out
		}
		return out
	}, func(s string) bool { return contains(strings.Join(strings.Fields(s), " "), otherPairingRefusal) })
	tr.add("live, hub$ list-windows -s studio:far:\n%s", live)

	if out, err := tuiosCLI(t, p.remote, "kill-server"); err != nil {
		t.Fatalf("kill the far daemon: %v\n%s", err, out)
	}
	if out, err := tuiosCLI(t, p.remote, "new", "again", "--detach"); err != nil {
		t.Fatalf("start the far daemon again: %v\n%s", err, out)
	}
	marker := filepath.Join(p.remote, "ran-after-restart")
	after := waitTextOf(t, "after a restart the old key is neither let in nor refused", 30*time.Second, func() string {
		out, err := tuiosCLIEnv(t, p.base, p.env, "send-text", "-s", "studio:again", "touch "+marker)
		if err == nil {
			return "allowed: " + out
		}
		return out
	}, func(s string) bool {
		return strings.HasPrefix(s, "allowed: ") || contains(strings.Join(strings.Fields(s), " "), otherPairingRefusal)
	})
	tr.add("after restart, hub$ send-text -s studio:again:\n%s", after)
	if strings.HasPrefix(after, "allowed: ") {
		t.Errorf("ASSERTION: the old key typed into a pane after the restart:\n%s", after)
	}
	stayTrue(t, "the old key ran no command on the far machine", time.Second, func() (bool, string) {
		_, err := os.Stat(marker)
		return err != nil, "marker " + marker
	})
}

// TestHostsAddRefusesANameAnOldKeyPins: a key line from before pair ids pins
// a name with no id, and opens any table of that name. tuios hosts add and
// hosts setup refuse to write such a table, in either file sshd reads by
// default, until hosts remove takes the key out.
func TestHostsAddRefusesANameAnOldKeyPins(t *testing.T) {
	needTools(t, "ssh-keygen")
	base := t.TempDir()
	var tr transcript
	defer tr.save(t, "hosts-add-old-key.txt")
	keys := filepath.Join(base, "keys")
	mustMkdir(keys)
	_, phoneLine := keygen(t, keys, "phone", "-t", "ed25519")
	sshDir := filepath.Join(xdgDir(base, "HOME"), ".ssh")
	mustMkdir(sshDir)
	ak2 := filepath.Join(sshDir, "authorized_keys2")
	if !strings.HasPrefix(ak2, base) {
		t.Fatal("the keys file is outside the scratch folder")
	}
	old := `command="/usr/bin/tuios stdio-proxy --as phone",restrict ` + keyBody(phoneLine) + " tuios-pair:phone\n"
	if err := os.WriteFile(ak2, []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	cfgDir := filepath.Join(xdgDir(base, "XDG_CONFIG_HOME"), "tuios")
	mustMkdir(cfgDir)
	cfgPath := filepath.Join(cfgDir, "config.toml")
	env := []string{"TUIOS_SSH=/bin/false"}

	out, err := tuiosCLIEnv(t, base, env, "hosts", "add", "phone", "phone.invalid")
	tr.add("hosts add phone with an old key in authorized_keys2: %v\n%s", err, out)
	if err == nil {
		t.Errorf("ASSERTION: hosts add wrote a table that an old key of the same name opens:\n%s", out)
	} else if !contains(out, "lets that key in again") {
		t.Errorf("the refusal does not say why:\n%s", out)
	}
	if cfg, _ := os.ReadFile(cfgPath); strings.Contains(string(cfg), "[hosts.phone]") {
		t.Errorf("ASSERTION: the refused hosts add wrote [hosts.phone]:\n%s", cfg)
	}

	out, err = tuiosCLIEnv(t, base, env, "hosts", "remove", "phone")
	tr.add("hosts remove phone: %v\n%s", err, out)
	if data, _ := os.ReadFile(ak2); strings.Contains(string(data), "--as phone") {
		t.Errorf("ASSERTION: hosts remove left the key in authorized_keys2:\n%s", data)
	}
	out, err = tuiosCLIEnv(t, base, env, "hosts", "add", "phone", "phone.invalid")
	tr.add("hosts add phone after the remove: %v\n%s", err, out)
	if err != nil {
		t.Errorf("hosts add after the key went was refused: %v\n%s", err, out)
	}
}

// TestHostsAddKeepsTheFileLimits: tuios hosts add on a host that is there
// changes its address and keeps the rest of its table: the file limits that
// confine what the machine reads and writes here, and the pair id of a
// paired device.
func TestHostsAddKeepsTheFileLimits(t *testing.T) {
	base := t.TempDir()
	var tr transcript
	defer tr.save(t, "hosts-add-keeps-limits.txt")
	cfgDir := filepath.Join(xdgDir(base, "XDG_CONFIG_HOME"), "tuios")
	mustMkdir(cfgDir)
	cfgPath := filepath.Join(cfgDir, "config.toml")
	body := "[hosts.build]\naddr = \"old@buildbox\"\nallow = [\"list\", \"files\"]\nfiles_roots = []\nfiles_read_roots = [\"~/share\"]\nfiles_min_free = \"5GiB\"\nfiles_max_entries = 100\npair = \"ABCDEFGHIJKLMNOPQRSTUVWXYZ\"\n"
	if err := os.WriteFile(cfgPath, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := tuiosCLIEnv(t, base, []string{"TUIOS_SSH=/bin/false"}, "hosts", "add", "build", "new@buildbox")
	after, _ := os.ReadFile(cfgPath)
	tr.add("hosts add build new@buildbox: %v\n%s\nconfig.toml before:\n%s\nconfig.toml after:\n%s", err, out, body, after)
	if err != nil {
		t.Fatalf("hosts add failed: %v\n%s", err, out)
	}
	for _, want := range []string{
		"addr = \"new@buildbox\"\n",
		"allow = [\"list\", \"files\"]\n",
		"files_roots = []\n",
		"files_read_roots = [\"~/share\"]\n",
		"files_min_free = \"5GiB\"\n",
		"files_max_entries = 100\n",
		"pair = \"ABCDEFGHIJKLMNOPQRSTUVWXYZ\"\n",
	} {
		if !strings.Contains(string(after), want) {
			t.Errorf("ASSERTION: hosts add dropped %q from [hosts.build]", strings.TrimSpace(want))
		}
	}
}
