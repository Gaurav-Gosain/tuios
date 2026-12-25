package pairing

import (
	"crypto/ed25519"
	"crypto/rand"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"

	"golang.org/x/crypto/ssh"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/hostsetup"
)

const (
	pairLines   = "allow = [\"list\", \"files\"]\npair = \"OLD\"\n"
	limitLines  = "hold_mail = true\nfiles_roots = [\"/srv/shared\"]\nfiles_read_roots = [\"/srv/shared\"]\nfiles_max_entries = 7\n"
	inlinePair  = "allow = [\"list\", \"files\"], pair = \"OLD\""
	inlineLimit = "hold_mail = true, files_roots = [\"/srv/shared\"], files_read_roots = [\"/srv/shared\"], files_max_entries = 7"
	laptopTable = "# laptop note\n[hosts.laptop]\nallow = [\"list\"]\npair = \"LAPTOP\" # mine\n"
)

var pairLayouts = map[string]map[string]string{
	"config.toml":              {"config.toml": "[hosts.phone]\n" + pairLines + limitLines + "\n" + laptopTable},
	"config.d":                 {"config.toml": laptopTable, "config.d/phone.toml": "[hosts.phone]\n" + pairLines + limitLines},
	"limits in config.d":       {"config.toml": "[hosts.phone]\n" + pairLines + "\n" + laptopTable, "config.d/limits.toml": "[hosts.phone]\n" + limitLines},
	"limits in config.toml":    {"config.toml": "[hosts.phone]\n" + limitLines + "\n" + laptopTable, "config.d/phone.toml": "[hosts.phone]\n" + pairLines},
	"two files of config.d":    {"config.toml": laptopTable, "config.d/1.toml": "[hosts.phone]\n" + limitLines, "config.d/2.toml": "[hosts.phone]\n" + pairLines},
	"inline in config.d":       {"config.toml": laptopTable, "config.d/phone.toml": "[hosts]\nphone = { " + inlinePair + ", " + inlineLimit + " }\n"},
	"inline limits":            {"config.toml": "[hosts.phone]\n" + pairLines + "\n" + laptopTable, "config.d/limits.toml": "hosts = { phone = { " + inlineLimit + " } }\n"},
	"dotted in config.d":       {"config.toml": laptopTable, "config.d/phone.toml": "hosts.phone.allow = [\"list\", \"files\"]\nhosts.phone.pair = \"OLD\"\nhosts.phone.hold_mail = true\nhosts.phone.files_roots = [\"/srv/shared\"]\nhosts.phone.files_read_roots = [\"/srv/shared\"]\nhosts.phone.files_max_entries = 7\n"},
	"the pair id in two files": {"config.toml": "[hosts.phone]\n" + pairLines + "\n" + laptopTable, "config.d/phone.toml": "[hosts.phone]\n" + strings.Replace(pairLines, "OLD", "OLDER", 1) + limitLines},
}

type rig struct {
	t            *testing.T
	dir          string
	config, keys string
	phone        string
	ids          int
}

func newKey(t *testing.T) string {
	t.Helper()
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	k, err := ssh.NewPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(ssh.MarshalAuthorizedKey(k)))
}

func fingerprint(t *testing.T, key string) string {
	t.Helper()
	pub, _, _, _, err := ssh.ParseAuthorizedKey([]byte(key))
	if err != nil {
		t.Fatal(err)
	}
	return ssh.FingerprintSHA256(pub)
}

func keyLine(name, pair, key string) string {
	return `command="/usr/bin/tuios stdio-proxy --as ` + name + " --pair " + pair + `",restrict ` + key + " tuios-pair:" + name
}

func newRig(t *testing.T, files map[string]string) *rig {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("HOME", filepath.Join(dir, "home"))
	r := &rig{t: t, dir: dir, config: filepath.Join(dir, "config.toml"), keys: filepath.Join(dir, "ssh", "authorized_keys"), phone: newKey(t)}
	for name, body := range files {
		r.put(filepath.Join(dir, name), body)
	}
	r.put(r.keys, newKey(t)+" me@desk\n"+keyLine("phone", "OLD", r.phone)+"\n"+keyLine("laptop", "LAPTOP", newKey(t))+"\n")
	return r
}

func (r *rig) put(path, body string) {
	r.t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		r.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		r.t.Fatal(err)
	}
}

func (r *rig) files() map[string]string {
	r.t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(r.dir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !d.Type().IsRegular() || strings.HasSuffix(path, ".lock") {
			return err
		}
		body, err := os.ReadFile(path)
		out[path] = string(body)
		return err
	})
	if err != nil {
		r.t.Fatal(err)
	}
	return out
}

func (r *rig) restore(files map[string]string) {
	r.t.Helper()
	for path := range r.files() {
		if err := os.Remove(path); err != nil {
			r.t.Fatal(err)
		}
	}
	for path, body := range files {
		r.put(path, body)
	}
}

func (r *rig) hosts() map[string]config.HostConfig {
	r.t.Helper()
	hosts, err := config.HostsInFile(r.config)
	if err != nil {
		r.t.Fatalf("the config does not read: %v", err)
	}
	return hosts
}

func (r *rig) request(device string, allow ...string) (Request, error) {
	r.t.Helper()
	name, old, taken := Earlier(device, fingerprint(r.t, r.phone), r.hosts(), r.keys, false)
	if taken {
		return Request{}, fmt.Errorf("the key opens another name")
	}
	for _, k := range hostsetup.PinnedKeys(r.keys) {
		if strings.EqualFold(k.Name, name) && !slices.Contains(old, name) {
			return Request{}, fmt.Errorf("the name %s is in use", name)
		}
	}
	r.ids++
	id := fmt.Sprintf("NEW%d", r.ids)
	return Request{ConfigPath: r.config, KeysPath: r.keys, Device: name, Old: old, Allow: allow, Pair: id, Line: keyLine(name, id, r.phone)}, nil
}

func (r *rig) open() map[string]config.LinkPolicy {
	r.t.Helper()
	hosts, out := r.hosts(), map[string]config.LinkPolicy{}
	for _, k := range hostsetup.PinnedKeys(r.keys) {
		for name, h := range hosts {
			if strings.EqualFold(name, k.Name) && k.Pair != "" && h.Pair == k.Pair {
				p := config.LinkPolicyFor(hosts, name)
				p.Peer, p.Source, p.AllowSource = "", "", ""
				out[k.Name+" "+k.Pair] = p
			}
		}
	}
	return out
}

// TestAStopAfterEachWriteOfAPairing stops a pairing after each of its writes,
// and then the next pairing after each of its writes too, for every way the
// config can hold the table. At each stop no key can do more than before or
// than the yes, and the laptop keeps its own. After each stop the device pairs
// again, under the old name and under the new one.
//
// Negative controls: with the tables of the old names taken out before the keys
// file is written, the limits are gone at a stop while the old key works. With
// a table whose pair id differs from the key line not taken over, the phone
// cannot pair again.
func TestAStopAfterEachWriteOfAPairing(t *testing.T) {
	for layout, files := range pairLayouts {
		for _, device := range []string{"phone", "tablet", "Phone"} {
			t.Run(layout+" as "+device, func(t *testing.T) {
				r := newRig(t, files)
				before := r.open()
				was, ok := before["phone OLD"]
				if !ok || !was.HoldMail || was.FilesMaxEntries != 7 {
					t.Fatalf("setup: the phone has no limits: %+v", before)
				}
				yes := was
				yes.Allow = []string{"list", "mail"}
				stops := 0
				check := func(at string) {
					t.Helper()
					stops++
					for key, now := range r.open() {
						switch {
						case strings.HasPrefix(key, "laptop"):
							if !reflect.DeepEqual(now, before[key]) {
								t.Errorf("%s: the laptop changed to %+v", at, now)
							}
						case strings.HasSuffix(key, " OLD"):
							if !reflect.DeepEqual(now, was) {
								t.Errorf("%s: the old key can do %+v, before %+v", at, now, was)
							}
						case !reflect.DeepEqual(now, yes):
							t.Errorf("%s: the key %s can do %+v, the person said yes to %+v", at, key, now, yes)
						}
					}
					if _, ok := r.open()["laptop LAPTOP"]; !ok {
						t.Errorf("%s: the laptop cannot link", at)
					}
				}
				var pairStops func(at, name string, depth int)
				pairStops = func(at, name string, depth int) {
					t.Helper()
					start := r.files()
					for stop := 0; ; stop++ {
						r.restore(start)
						req, err := r.request(name, "list", "mail")
						if err != nil {
							t.Fatalf("%s: %v", at, err)
						}
						p, err := makePlan(req)
						if err != nil {
							t.Fatalf("%s: %s cannot pair: %v", at, name, err)
						}
						for _, s := range p.steps[:min(stop, len(p.steps))] {
							if err := s.write(); err != nil {
								t.Fatalf("%s: %v", at, err)
							}
						}
						here := fmt.Sprintf("%s, %s after write %d of %d", at, name, stop, len(p.steps))
						check(here)
						if stop >= len(p.steps) {
							open := r.open()
							delete(open, "laptop LAPTOP")
							if len(open) != 1 || !reflect.DeepEqual(open[req.Device+" "+req.Pair], yes) || len(p.result.Warnings) > 0 {
								t.Errorf("%s: the keys that work are %+v, warnings %v", here, open, p.result.Warnings)
							}
							if n := len(hostsetup.PinnedKeys(r.keys)); n != 2 {
								t.Errorf("%s: the keys file has %d lines of tuios, want 2", here, n)
							}
							if !strings.Contains(fmt.Sprint(r.files()), laptopTable) {
								t.Errorf("%s: the lines of the laptop changed:\n%v", here, r.files())
							}
							break
						}
						if depth > 0 {
							stopped := r.files()
							names := []string{"phone"}
							if device == "tablet" {
								names = append(names, device)
							}
							for _, again := range names {
								r.restore(stopped)
								pairStops(here, again, depth-1)
							}
						}
					}
				}
				pairStops("first", device, 1)
				if stops < 9 {
					t.Fatalf("only %d stops", stops)
				}
			})
		}
	}
}

// TestTheFirstPairingStops: a device that was never here stops after each
// write, also when config.toml is not there yet, and pairs again.
//
// Negative control: with a table that no key opens not taken over, the second
// pairing changes nothing and says that the table came while tuios waited.
func TestTheFirstPairingStops(t *testing.T) {
	for stop := range 3 {
		r := newRig(t, nil)
		if err := os.Remove(r.keys); err != nil {
			t.Fatal(err)
		}
		r.put(r.config, "")
		req, err := r.request("phone", "list")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(r.config); err != nil {
			t.Fatal(err)
		}
		p, err := makePlan(req)
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range p.steps[:stop] {
			if err := s.write(); err != nil {
				t.Fatal(err)
			}
		}
		if stop == 0 {
			r.put(r.config, "")
		}
		again, err := r.request("phone", "list", "mail")
		if err != nil {
			t.Fatalf("after write %d: %v", stop, err)
		}
		if _, err := Do(again); err != nil {
			t.Fatalf("after write %d the phone cannot pair: %v", stop, err)
		}
		open := r.open()
		if len(open) != 1 || !slices.Equal(open["phone "+again.Pair].Allow, []string{"list", "mail"}) {
			t.Errorf("after write %d the keys that work are %+v", stop, open)
		}
	}
}

// TestARefusedPairingChangesNoFile: tuios finds what it cannot change before
// the first write.
//
// Negative control: without CheckKeysWritable in makePlan, config.toml has a
// new pair id when the folder of the keys cannot be written.
func TestARefusedPairingChangesNoFile(t *testing.T) {
	table := pairLayouts["config.toml"]["config.toml"]
	for name, tc := range map[string]struct {
		files map[string]string
		lock  bool
		want  string
	}{
		"the folder of the keys is read-only": {files: map[string]string{"config.toml": table}, lock: true, want: "authorized_keys"},
		"inline in config.toml":               {files: map[string]string{"config.toml": "[hosts]\nphone = { " + inlinePair + " }\n"}, want: "Remove it from the file"},
		"other limits under the new name":     {files: map[string]string{"config.toml": table + "[hosts.tablet]\nallow = [\"list\"]\npair = \"TAB\"\n"}, want: "different limits"},
	} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t, tc.files)
			device := "phone"
			if strings.HasPrefix(name, "other") {
				device = "tablet"
				r.put(r.keys, r.files()[r.keys]+keyLine("tablet", "TAB", newKey(t))+"\n")
			}
			if tc.lock {
				if os.Getuid() == 0 {
					t.Skip("root can write to a read-only folder")
				}
				if err := os.Chmod(filepath.Dir(r.keys), 0o500); err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = os.Chmod(filepath.Dir(r.keys), 0o700) })
			}
			before := r.files()
			req, err := r.request(device, "list")
			if err != nil {
				t.Fatal(err)
			}
			if _, err := Do(req); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("the pairing said %v, want %q", err, tc.want)
			}
			if after := r.files(); !reflect.DeepEqual(after, before) {
				t.Errorf("a file changed:\n%v\nbefore:\n%v", after, before)
			}
			if !tc.lock {
				return
			}
			if err := os.Chmod(filepath.Dir(r.keys), 0o700); err != nil {
				t.Fatal(err)
			}
			if _, err := Do(req); err != nil {
				t.Errorf("the phone cannot pair after the person corrected the folder: %v", err)
			}
		})
	}
}

// TestARenameKeepsTheLinesOfThePerson: the table of the old name goes, and a
// line inside a string, a comment above the next table and a key line with a
// new comment are handled as the parsers of the files read them.
//
// Negative control: with the key lines matched by their last word, the old key
// of the phone stays.
func TestARenameKeepsTheLinesOfThePerson(t *testing.T) {
	note := "[x]\nnote = '''\n[hosts.phone]\nkeep = this\n'''\n\n"
	r := newRig(t, map[string]string{"config.toml": note + "[hosts.phone]\n" + pairLines + limitLines + "\n" + laptopTable})
	r.put(r.keys, keyLine("phone", "OLD", r.phone)+" my old phone\r\n"+newKey(t)+" me@desk\r\n"+newKey(t)+" last")
	req, err := r.request("tablet", "list")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Do(req); err != nil {
		t.Fatal(err)
	}
	files := r.files()
	if got := files[r.config]; !strings.Contains(got, note) || !strings.Contains(got, laptopTable) || strings.Count(got, "[hosts.phone]") != 1 {
		t.Errorf("config.toml lost a line of the person, or kept the old table:\n%s", got)
	}
	if got := files[r.keys]; strings.Contains(got, "OLD") || !strings.Contains(got, " me@desk\r\n") || !strings.Contains(got, " last\n") {
		t.Errorf("the keys file is wrong:\n%s", got)
	}
}

// TestARenameStoppedInItsCleanup: a rename stopped with one part of the old
// table gone. The device then goes to and fro between the two names, and each
// pairing stops after its first write. It keeps its limits all the time.
//
// Negative control: with the limits taken from every earlier table, the part
// that is left has other limits, and the phone cannot pair as phone.
func TestARenameStoppedInItsCleanup(t *testing.T) {
	r := newRig(t, pairLayouts["two files of config.d"])
	want := r.open()["phone OLD"]
	want.Allow = []string{"list"}
	pair := func(device string, writes int) Request {
		t.Helper()
		req, err := r.request(device, "list")
		if err != nil {
			t.Fatal(err)
		}
		p, err := makePlan(req)
		if err != nil {
			t.Fatalf("%s cannot pair: %v", device, err)
		}
		for _, s := range p.steps[:min(writes, len(p.steps))] {
			if err := s.write(); err != nil {
				t.Fatal(err)
			}
		}
		return req
	}
	pair("tablet", 3)
	if h := r.hosts()["phone"]; h.Pair != "OLD" || h.HoldMail != nil {
		t.Fatalf("setup: the old table is %+v, want the pair id without the limits", h)
	}
	for i, device := range []string{"tablet", "phone", "tablet", "phone", "phone"} {
		pair(device, 1)
		req := pair(device, 2+i%2*3)
		if got := r.open()[device+" "+req.Pair]; !reflect.DeepEqual(got, want) {
			t.Errorf("round %d: %s can do %+v, want %+v", i, device, got, want)
		}
	}
	last := pair("phone", 99)
	open := r.open()
	delete(open, "laptop LAPTOP")
	if len(open) != 1 || !reflect.DeepEqual(open["phone "+last.Pair], want) {
		t.Errorf("at the end the keys that work are %+v", open)
	}
}

// TestTwoPairingsAtOnce: two phones take the place of one pairing at the same
// moment. One of them works at the end, and the file has one line of the name.
//
// Negative control: without the lock in Do, both write from the same start,
// and the key in the file is at times not the one that the table names.
func TestTwoPairingsAtOnce(t *testing.T) {
	r := newRig(t, pairLayouts["config.toml"])
	for range 40 {
		var reqs []Request
		for range 2 {
			req, err := r.request("phone", "list")
			if err != nil {
				t.Fatal(err)
			}
			reqs = append(reqs, req)
		}
		var wg sync.WaitGroup
		for _, req := range reqs {
			wg.Go(func() {
				if _, err := Do(req); err != nil {
					t.Errorf("a pairing failed: %v", err)
				}
			})
		}
		wg.Wait()
		open := r.open()
		delete(open, "laptop LAPTOP")
		if n := len(hostsetup.PinnedKeys(r.keys)); len(open) != 1 || n != 2 {
			t.Fatalf("%d keys of the phone work, and the file has %d lines of tuios", len(open), n)
		}
	}
}

// TestEarlierLeavesWhatTuiosPairDidNotWrite: a table of a machine to dial, a
// table with no pair id and a key line with no pair id stay in use. With
// deadOnly, so does a pairing whose key works.
//
// Negative control: with the check of the address removed, the machine is
// taken for an earlier pairing.
func TestEarlierLeavesWhatTuiosPairDidNotWrite(t *testing.T) {
	r := newRig(t, map[string]string{"config.toml": "[hosts.phone]\n" + pairLines + "[hosts.build]\naddr = \"build\"\npair = \"X\"\n[hosts.plain]\nallow = [\"list\"]\n[hosts.legacy]\npair = \"L\"\n[hosts.dead]\npair = \"D\"\n"})
	body := r.files()[r.keys]
	r.put(r.keys, body+strings.Replace(keyLine("legacy", "L", newKey(t)), " --pair L", "", 1)+"\n"+keyLine("dead", "E", newKey(t))+"\n")
	for _, tc := range []struct {
		device string
		dead   bool
		want   []string
	}{
		{"phone", false, []string{"phone"}},
		{"PHONE", false, []string{"phone"}},
		{"phone", true, nil},
		{"build", false, nil},
		{"plain", false, nil},
		{"legacy", false, nil},
		{"dead", true, []string{"dead"}},
		{"unknown", false, nil},
	} {
		if _, old, _ := Earlier(tc.device, "", r.hosts(), r.keys, tc.dead); !slices.Equal(old, tc.want) {
			t.Errorf("Earlier(%s, deadOnly %v) = %v, want %v", tc.device, tc.dead, old, tc.want)
		}
	}
	if name, old, taken := Earlier("tablet", fingerprint(t, r.phone), r.hosts(), r.keys, false); taken || name != "tablet" || !slices.Equal(old, []string{"phone"}) {
		t.Errorf("the key of the phone under a new name gives %s and %v", name, old)
	}
}

// TestANewPairingDropsWhatTheOldKeyHad: allow_with_key belongs to the key that
// the person said Yes to. A new pairing under the same name or another one
// takes it out, and the limits stay.
//
// Negative control: with allow_with_key left in the limits, the new key gets
// respond, which the person did not allow for it.
func TestANewPairingDropsWhatTheOldKeyHad(t *testing.T) {
	for _, device := range []string{"phone", "tablet"} {
		r := newRig(t, map[string]string{"config.toml": "[hosts.phone]\n" + pairLines + "allow_with_key = [\"respond\"]\nhold_mail = true\n" + laptopTable})
		req, err := r.request(device, "list")
		if err != nil {
			t.Fatal(err)
		}
		p, err := makePlan(req)
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range p.steps {
			if err := s.write(); err != nil {
				t.Fatal(err)
			}
		}
		h, now := r.hosts()[device], r.open()[device+" "+req.Pair]
		if h.AllowWithKey != nil || now.WithKey().Allows(config.LinkAllowRespond) || !now.Allows(config.LinkAllowList) || !now.HoldMail {
			t.Errorf("after the new pairing %s has %+v", device, h)
		}
	}
}

// TestAnOldAllowListBelongsToItsKey: a table that no key opens has a long
// allow list. With nobody to see the list, another key gets the default, and
// the same key gets no word that its table left out. A person who sees the
// list can give it to another key.
//
// Negative control: with unseen ignored, the other key gets every word of the
// lost phone.
func TestAnOldAllowListBelongsToItsKey(t *testing.T) {
	def := []string{"list", "mail"}
	for _, tc := range []struct {
		name, table, pair string
		same, unseen      bool
		want              []string
	}{
		{"another key, unseen", `["list", "write", "respond"]`, "OLD", false, true, def},
		{"another key, seen", `["list", "write", "respond"]`, "OLD", false, false, []string{"list", "write", "respond"}},
		{"the same key, seen", `["list", "write"]`, "OLD", true, false, []string{"list", "write"}},
		{"the same key after a stop, unseen", `["list", "write"]`, "STOPPED", true, true, []string{"list"}},
		{"the same key may do nothing, unseen", "[]", "STOPPED", true, true, []string{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newRig(t, map[string]string{"config.toml": "[hosts.phone]\nallow = " + tc.table + "\npair = \"" + tc.pair + "\"\n"})
			if !tc.same {
				r.put(r.keys, "")
			}
			if got := AllowList([]string{"phone"}, fingerprint(t, r.phone), r.hosts(), r.keys, tc.unseen, def); !slices.Equal(got, tc.want) {
				t.Errorf("the phone gets %v, want %v", got, tc.want)
			}
		})
	}
	r := newRig(t, map[string]string{"config.toml": "[hosts.phone]\nallow = [\"list\"]\npair = \"OLD\"\n[hosts.tablet]\nallow = [\"list\", \"write\"]\npair = \"TAB\"\n"})
	r.put(r.keys, r.files()[r.keys]+keyLine("tablet", "TAB", newKey(t))+"\n")
	if got := AllowList([]string{"tablet", "phone"}, fingerprint(t, r.phone), r.hosts(), r.keys, false, def); !slices.Equal(got, []string{"list"}) {
		t.Errorf("the phone takes the name tablet and gets %v, want its own list", got)
	}
}

// TestTheSecondKeysFile: the key of the phone is in authorized_keys2. Under a
// new name it keeps its limits and the old line goes. A pairing under the same
// name leaves no old line in either file. With deadOnly, the key is taken.
//
// Negative control: with the key looked for in the given file only, the tablet
// has no limits and the phone still works.
func TestTheSecondKeysFile(t *testing.T) {
	for _, device := range []string{"phone", "tablet"} {
		r := newRig(t, pairLayouts["limits in config.d"])
		want := r.open()["phone OLD"]
		want.Allow = []string{"list"}
		second := filepath.Join(r.dir, "home", ".ssh", "authorized_keys2")
		r.put(second, r.files()[r.keys])
		r.put(r.keys, "")
		if _, _, taken := Earlier("tablet", fingerprint(t, r.phone), r.hosts(), r.keys, true); !taken {
			t.Error("the key works under another name, and a pairing that nobody sees is not refused")
		}
		req, err := r.request(device, "list")
		if err != nil {
			t.Fatal(err)
		}
		p, err := makePlan(req)
		if err != nil {
			t.Fatal(err)
		}
		for i, s := range p.steps {
			if err := s.write(); err != nil {
				t.Fatal(err)
			}
			if got, ok := r.open()[device+" "+req.Pair]; ok != (i > 0) || ok && !reflect.DeepEqual(got, want) {
				t.Errorf("after write %d %s can do %+v, want %+v", i+1, device, got, want)
			}
			if again, err := r.request(device, "list"); err != nil {
				t.Errorf("after write %d: %v", i+1, err)
			} else if _, err := makePlan(again); err != nil {
				t.Errorf("after write %d %s cannot pair: %v", i+1, device, err)
			}
		}
		if got := r.files()[second]; strings.Contains(got, "OLD") || !strings.Contains(got, "LAPTOP") {
			t.Errorf("authorized_keys2 after the pairing of %s:\n%s", device, got)
		}
		if _, ok := r.hosts()["phone"]; ok && device == "tablet" {
			t.Error("the table of the old name is still there")
		}
	}
}
