package files

import (
	"archive/zip"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/session"
)

// Purpose is what happens with a copy once it is here or there.
type Purpose string

// The purposes of a copy.
const (
	// ToSave opens the save sheet of the system.
	ToSave Purpose = "save"
	// ToShare opens the share sheet of the system.
	ToShare Purpose = "share"
	// ToOpen shows the file in another app of the device.
	ToOpen Purpose = "open"
	// ToFolder leaves the copy in the folder of a machine.
	ToFolder Purpose = "folder"
	// ToAgent names the copy in the message to an agent.
	ToAgent Purpose = "agent"
	// ToMessage is a file of a message that waits on this device. The group of
	// the copy is the id of the message.
	ToMessage Purpose = "message"
)

// MostBytes is the most that the files of one message take together. A machine
// keeps this much of the files that it gets for its agents.
const MostBytes = 256 << 20

// keepThere is how long the app trusts that a file of a message is still on the
// machine, which removes such files after a day.
const keepThere = 20 * time.Hour

// Agent is the pane of an agent that gets files.
type Agent struct {
	Machine string `json:"machine,omitempty"`
	Session string `json:"session,omitempty"`
	Window  string `json:"window,omitempty"`
	// Name and Harness are what the person sees of the agent.
	Name    string `json:"name,omitempty"`
	Harness string `json:"harness,omitempty"`
	// Talk is the conversation of the agent, or empty when it is not known.
	Talk string `json:"talk,omitempty"`
}

type note struct {
	For   Purpose   `json:"for"`
	Group string    `json:"group,omitempty"`
	Agent Agent     `json:"agent"`
	Say   string    `json:"say,omitempty"`
	Tried bool      `json:"tried,omitempty"`
	Taken bool      `json:"taken,omitempty"`
	At    time.Time `json:"at"`
}

// Copy is a copy between two machines, or a machine and this device.
type Copy struct {
	session.TransferRow
	For   Purpose
	Group string
	Agent Agent
	// Say is what the person wrote to the agent about the files. Tried says
	// that the app began to send the message.
	Say   string
	Tried bool
	// Taken says that the person has saved or shared the file, or that the
	// message to the agent has it.
	Taken bool
}

// Ended reports whether the copy does nothing more.
func (c Copy) Ended() bool {
	return c.State == "done" || c.State == "failed" || c.State == "cancelled"
}

// Complete reports whether the copy is complete and checked.
func (c Copy) Complete() bool { return c.State == "done" }

// Ready reports whether the copy waits for the person to save or share it.
func (c Copy) Ready() bool {
	return c.Complete() && !c.Taken && (c.For == ToSave || c.For == ToShare || c.For == ToOpen)
}

// Machine is the machine at the other end, seen from this device. It is the
// one that gets the file when both ends are machines.
func (c Copy) Machine() string {
	if c.Dst.Host != "" {
		return c.Dst.Host
	}
	return c.Src.Host
}

// Here is the file on this device, or empty for a copy that goes to a machine.
func (c Copy) Here() string {
	if c.Dst.Host != "" {
		return ""
	}
	for _, p := range []string{c.Final, c.Target, c.Dst.Path} {
		if p != "" {
			return p
		}
	}
	return ""
}

const (
	keepHere  = 24 * time.Hour
	notesFile = "notes.json"
)

// New opens the store in o.Dir and goes on with the copies of the last run.
func New(o Options) (*Store, error) {
	s := &Store{o: o, notes: map[string]note{}}
	for _, d := range []string{"in", "out", "kept", "journal"} {
		if err := os.MkdirAll(filepath.Join(o.Dir, d), 0o700); err != nil {
			return nil, err
		}
	}
	if data, err := os.ReadFile(filepath.Join(o.Dir, notesFile)); err == nil {
		_ = json.Unmarshal(data, &s.notes)
	}
	s.copier = session.NewCopier(session.CopierOptions{
		Dir:  filepath.Join(o.Dir, "journal"),
		Dial: o.Dial,
		Keep: keepHere,
		Changed: func(session.TransferRow) {
			if o.Changed != nil {
				o.Changed()
			}
		},
	})
	s.sweep()
	return s, nil
}

// Close stops the copies where they are. A new Store goes on with them.
func (s *Store) Close() { s.copier.Close() }

func (s *Store) sweep() {
	used := map[string]bool{}
	live := map[string]bool{}
	for _, r := range s.copier.Copies() {
		live[r.ID] = true
		for _, e := range []session.Endpoint{r.Src, r.Dst} {
			if e.Host == "" {
				if rel, err := filepath.Rel(s.o.Dir, e.Path); err == nil {
					if parts := strings.Split(rel, string(filepath.Separator)); len(parts) > 1 {
						used[filepath.Join(parts[0], parts[1])] = true
					}
				}
			}
		}
	}
	for _, d := range []string{"in", "out"} {
		names, _ := os.ReadDir(filepath.Join(s.o.Dir, d))
		for _, n := range names {
			rel := filepath.Join(d, n.Name())
			if info, err := n.Info(); err == nil && !used[rel] && time.Since(info.ModTime()) > keepHere {
				_ = os.RemoveAll(filepath.Join(s.o.Dir, rel))
			}
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, n := range s.notes {
		if !live[id] && time.Since(n.At) > keepHere {
			delete(s.notes, id)
		}
	}
	s.saveLocked()
}

func (s *Store) saveLocked() {
	data, err := json.Marshal(s.notes)
	if err == nil {
		tmp := filepath.Join(s.o.Dir, notesFile+".new")
		if err = os.WriteFile(tmp, data, 0o600); err == nil {
			err = os.Rename(tmp, filepath.Join(s.o.Dir, notesFile))
		}
	}
	if err != nil {
		log.Printf("save copies: %v", err)
	}
}

func (s *Store) begin(src, dst session.Endpoint, o session.CopyOptions, n note) (Copy, error) {
	row, err := s.copier.Start(src, dst, o)
	if err != nil {
		return Copy{}, err
	}
	n.At = time.Now()
	s.mu.Lock()
	s.notes[row.ID] = n
	s.saveLocked()
	s.mu.Unlock()
	return joined(row, n), nil
}

func joined(r session.TransferRow, n note) Copy {
	return Copy{TransferRow: r, For: n.For, Group: n.Group, Agent: n.Agent, Say: n.Say, Tried: n.Tried, Taken: n.Taken}
}

func (s *Store) fresh(kind string) (string, error) {
	dir := filepath.Join(s.o.Dir, kind, rand.Text())
	return dir, os.MkdirAll(dir, 0o700)
}

// Get copies a file or folder of a machine to this device, to save or share
// it.
func (s *Store) Get(machine, file string, p Purpose) (Copy, error) {
	dir, err := s.fresh("in")
	if err != nil {
		return Copy{}, err
	}
	return s.begin(session.Endpoint{Host: machine, Path: file}, session.Endpoint{Path: filepath.Join(dir, localName(file))}, session.CopyOptions{}, note{For: p})
}

func localName(file string) string {
	name := strings.Map(func(r rune) rune {
		if r < ' ' || r >= 0x7f && r < 0xa0 || r == 0x2028 || r == 0x2029 || strings.ContainsRune(`\/:*?"<>|`, r) {
			return '_'
		}
		return r
	}, path.Base(file))
	if !plainName(name) {
		return "file"
	}
	return name
}

// Between copies a file or folder of one machine into a folder of another. An
// empty dir is the folder where that machine takes files.
func (s *Store) Between(from, file, to, dir string) (Copy, error) {
	dir, err := s.takes(to, dir)
	if err != nil {
		return Copy{}, err
	}
	return s.begin(session.Endpoint{Host: from, Path: file}, session.Endpoint{Host: to, Path: path.Join(dir, path.Base(file))}, session.CopyOptions{Conflict: "ask"}, note{For: ToFolder})
}

func (s *Store) takes(machine, dir string) (string, error) {
	if dir != "" {
		return dir, nil
	}
	return s.Receive(machine)
}

// Receive makes the folder in which a machine takes files from this device, when
// it is not there, and returns its path.
func (s *Store) Receive(machine string) (string, error) {
	var out struct{ Path string }
	err := s.o.Call(machine, "file-mkdir", map[string]any{"path": "~", "receive": true}, &out)
	return out.Path, err
}

// Taken is a file from another app, or from the picker or the camera, that is
// now in the app's own files.
type Taken struct {
	Name string
	Path string
	Size int64
}

var errOwn = errors.New("This file belongs to the app itself. Choose another file.")

// Take moves files that the system copied for the app into the app's own
// files, so that they stay until they are sent. It refuses the app's private
// files: another app can name any path when it shares a file.
func (s *Store) Take(private string, paths ...string) ([]Taken, error) {
	dir, err := s.fresh("out")
	if err != nil {
		return nil, err
	}
	var got []Taken
	fail := func(err error) ([]Taken, error) {
		_ = os.RemoveAll(dir)
		return nil, err
	}
	for i, p := range paths {
		real, err := filepath.EvalSymlinks(p)
		if err != nil {
			return fail(err)
		}
		if within(private, real) || within(s.o.Dir, real) {
			return fail(errOwn)
		}
		info, err := os.Stat(real)
		if err != nil {
			return fail(err)
		}
		if !info.Mode().IsRegular() {
			return fail(fmt.Errorf("%s is not a file", filepath.Base(p)))
		}
		to := filepath.Join(dir, fmt.Sprint(i), localName(p))
		if err := os.Mkdir(filepath.Dir(to), 0o700); err != nil {
			return fail(err)
		}
		if err := move(real, to); err != nil {
			return fail(err)
		}
		got = append(got, Taken{Name: filepath.Base(to), Path: to, Size: info.Size()})
	}
	return got, nil
}

// Hold keeps data as a file of the app's own, to save or share it. The app
// removes it at a later start.
func (s *Store) Hold(name string, data []byte) (string, error) {
	dir, err := s.fresh("out")
	if err != nil {
		return "", err
	}
	to := filepath.Join(dir, localName(name))
	return to, os.WriteFile(to, data, 0o600)
}

func within(dir, p string) bool {
	if dir == "" {
		return false
	}
	under := func(dir string) bool {
		rel, err := filepath.Rel(dir, p)
		return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
	}
	real, err := filepath.EvalSymlinks(dir)
	return under(dir) || err == nil && under(real)
}

func move(from, to string) error {
	if os.Rename(from, to) == nil {
		return nil
	}
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(to, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	if err = errors.Join(err, out.Close()); err == nil {
		_ = os.Remove(from)
	}
	return err
}

// Drop removes taken files that the person does not send.
func (s *Store) Drop(files []Taken) {
	for _, f := range files {
		if p := s.Local(f.Path); s.owns(p) {
			_ = os.RemoveAll(filepath.Dir(p))
		}
	}
}

// owns reports whether p is a copy that the app made and may remove.
func (s *Store) owns(p string) bool {
	return slices.ContainsFunc([]string{"in", "out", "kept"}, func(d string) bool { return within(filepath.Join(s.o.Dir, d), p) })
}

// Keep moves taken files to where they stay until the message that has them is
// sent. Their new paths count from the folder of the store, because a new
// version of the app can have another folder.
func (s *Store) Keep(files []Taken) ([]Taken, error) {
	dir, err := s.fresh("kept")
	if err != nil {
		return nil, err
	}
	var got []Taken
	for i, f := range files {
		to := filepath.Join(dir, fmt.Sprint(i), localName(f.Name))
		if err = os.Mkdir(filepath.Dir(to), 0o700); err == nil {
			err = move(s.Local(f.Path), to)
		}
		if err != nil {
			_ = os.RemoveAll(dir)
			return nil, err
		}
		rel, err := filepath.Rel(s.o.Dir, to)
		if err != nil {
			return nil, err
		}
		got = append(got, Taken{Name: filepath.Base(to), Path: rel, Size: f.Size})
	}
	return got, nil
}

// Local is the full path of a kept file.
func (s *Store) Local(p string) string {
	if filepath.IsAbs(p) {
		return p
	}
	return filepath.Join(s.o.Dir, p)
}

// KeepOnly removes the kept files that no message has.
func (s *Store) KeepOnly(paths []string) {
	names, _ := os.ReadDir(filepath.Join(s.o.Dir, "kept"))
	for _, n := range names {
		dir := filepath.Join(s.o.Dir, "kept", n.Name())
		if !slices.ContainsFunc(paths, func(p string) bool { return within(dir, s.Local(p)) }) {
			_ = os.RemoveAll(dir)
		}
	}
}

// Carry copies the kept files of the message group to the machine of its agent.
// Call it again to try the copies that failed again. A copy that is there or on
// its way stays as it is.
func (s *Store) Carry(a Agent, group string, files []Taken) error {
	s.carry.Lock()
	defer s.carry.Unlock()
	has := map[string]bool{}
	for _, c := range s.Copies() {
		if c.Group != group || c.For != ToMessage {
			continue
		}
		s.mu.Lock()
		at := s.notes[c.ID].At
		s.mu.Unlock()
		switch {
		case c.State == "failed" && s.copier.Resume(c.ID) == nil:
		case c.Ended() && (!c.Complete() || time.Since(at) > keepThere):
			s.forget(c.ID)
			continue
		}
		has[c.Src.Path] = true
	}
	var size int64
	var left []Taken
	for _, f := range files {
		if f.Path = s.Local(f.Path); !has[f.Path] {
			left, size = append(left, f), size+f.Size
		}
	}
	if len(left) == 0 {
		return nil
	}
	dir, err := s.dropDir(a.Machine, size)
	if err != nil {
		return err
	}
	_, err = s.put(a.Machine, dir, left, note{For: ToMessage, Group: group, Agent: a})
	return err
}

func (s *Store) forget(id string) {
	s.copier.Clear(id)
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.notes, id)
	s.saveLocked()
}

// Carried ends the copies of the message group and removes its files from this
// device.
func (s *Store) Carried(group string, files []Taken) {
	for _, c := range s.Copies() {
		if c.Group == group && c.For == ToMessage {
			if !c.Ended() {
				_ = s.copier.Cancel(c.ID)
			}
			s.forget(c.ID)
		}
	}
	s.Drop(files)
}

// Put sends taken files to a folder of a machine. An empty dir is the folder
// where the machine takes files. It returns the copies that started also when
// one did not. Each copy names its full path, because the engine lets one copy
// at a time write to a path and refuses a second file for the same folder.
func (s *Store) Put(machine, dir string, files []Taken) ([]Copy, error) {
	dir, err := s.takes(machine, dir)
	if err != nil {
		return nil, err
	}
	return s.put(machine, dir, files, note{For: ToFolder, Group: rand.Text()})
}

// Give sends taken files to the machine of an agent, into a private folder
// for its next message, which says say. Given has their paths when all are
// there.
func (s *Store) Give(a Agent, say string, files []Taken) ([]Copy, error) {
	var size int64
	for _, f := range files {
		size += f.Size
	}
	dir, err := s.dropDir(a.Machine, size)
	if err != nil {
		return nil, err
	}
	return s.put(a.Machine, dir, files, note{For: ToAgent, Group: rand.Text(), Agent: a, Say: say})
}

// Hand is Give for a file of size bytes on a machine that is not the one of
// the agent.
func (s *Store) Hand(a Agent, say, from, file string, size int64) (Copy, error) {
	dir, err := s.dropDir(a.Machine, size)
	if err != nil {
		return Copy{}, err
	}
	return s.begin(session.Endpoint{Host: from, Path: file}, session.Endpoint{Host: a.Machine, Path: path.Join(dir, path.Base(file))}, session.CopyOptions{Conflict: "keep-both"}, note{For: ToAgent, Group: rand.Text(), Agent: a, Say: say})
}

func (s *Store) dropDir(machine string, size int64) (string, error) {
	var out struct {
		Dir       string
		KeepBytes int64 `json:"keep_bytes"`
	}
	err := s.o.Call(machine, "file-drop-dir", map[string]any{"bytes": size}, &out)
	if err == nil && out.KeepBytes > 0 && size > out.KeepBytes {
		return "", fmt.Errorf("%s takes up to %d MB of files in a message. Send less.", machine, out.KeepBytes>>20)
	}
	return out.Dir, err
}

// Elsewhere starts a copy that failed again, into another folder of a machine,
// and removes the failed one.
func (s *Store) Elsewhere(id, machine, dir string) error {
	for _, c := range s.Copies() {
		if c.ID != id {
			continue
		}
		if !c.Ended() || c.Complete() || c.Dst.Host == "" {
			return errNotFailed
		}
		o, n := session.CopyOptions{Conflict: "ask"}, note{For: ToFolder}
		if c.Src.Host == "" {
			o.Move, o.Label = true, "from this device"
		}
		if _, err := s.begin(c.Src, session.Endpoint{Host: machine, Path: path.Join(dir, path.Base(c.Dst.Path))}, o, n); err != nil {
			return err
		}
		s.copier.Clear(id)
		s.mu.Lock()
		delete(s.notes, id)
		s.saveLocked()
		s.mu.Unlock()
		return nil
	}
	return errNotFailed
}

var errNotFailed = errors.New("This copy did not fail.")

func (s *Store) put(machine, dir string, files []Taken, n note) ([]Copy, error) {
	conflict := "ask"
	if n.For != ToFolder {
		conflict = "keep-both"
	}
	files = slices.Clone(files)
	var got []Copy
	for i, f := range files {
		name := f.Name
		for n := 2; slices.ContainsFunc(files[:i], func(o Taken) bool { return o.Name == name }); n++ {
			ext := path.Ext(f.Name)
			name = fmt.Sprintf("%s %d%s", strings.TrimSuffix(f.Name, ext), n, ext)
		}
		files[i].Name = name
		c, err := s.begin(session.Endpoint{Path: f.Path}, session.Endpoint{Host: machine, Path: path.Join(dir, name)}, session.CopyOptions{Move: n.For != ToMessage, Conflict: conflict, Label: "from this device"}, n)
		if err != nil {
			return got, err
		}
		got = append(got, c)
	}
	return got, nil
}

// Given returns the paths of the files of a group on the machine of the
// agent, once every one is there. The message then names them.
func (s *Store) Given(group string) (a Agent, paths []string, ready bool) {
	ready = true
	for _, c := range s.Copies() {
		if group == "" || c.Group != group {
			continue
		}
		a = c.Agent
		if !c.Complete() {
			ready = false
			continue
		}
		paths = append(paths, cmpPath(c))
	}
	slices.Reverse(paths)
	return a, paths, ready && len(paths) > 0
}

func cmpPath(c Copy) string {
	if c.Final != "" {
		return c.Final
	}
	return c.Target
}

// Copies lists the copies, the newest first.
func (s *Store) Copies() []Copy {
	rows := s.copier.Copies()
	s.mu.Lock()
	defer s.mu.Unlock()
	got := make([]Copy, len(rows))
	for i, r := range rows {
		got[i] = joined(r, s.notes[r.ID])
	}
	return got
}

// MarkTaken says that the person saved or shared a copy, or that the message
// to the agent has the files of a group.
func (s *Store) MarkTaken(idOrGroup string) {
	s.mark(idOrGroup, func(n *note) { n.Taken = true })
}

// MarkTried says that the message to the agent with the files of a group is on
// its way. A group that is tried and not taken after a restart may have
// arrived, so only the person sends it again.
func (s *Store) MarkTried(group string) { s.mark(group, func(n *note) { n.Tried = true }) }

func (s *Store) mark(idOrGroup string, fn func(*note)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, n := range s.notes {
		if id == idOrGroup || n.Group != "" && n.Group == idOrGroup {
			fn(&n)
			s.notes[id] = n
		}
	}
	s.saveLocked()
}

// Pause stops a copy and keeps what is there.
func (s *Store) Pause(id string) error { return s.copier.Pause(id) }

// Resume goes on with a copy, or tries a failed one again from where it
// stopped.
func (s *Store) Resume(id string) error { return s.copier.Resume(id) }

// Cancel stops a copy and removes the unfinished file.
func (s *Store) Cancel(id string) error { return s.copier.Cancel(id) }

// Answer says what happens with files that are there already: replace,
// keep-both or skip.
func (s *Store) Answer(id, choice string) error { return s.copier.Answer(id, choice) }

// Clear removes a copy that ended from the list, and its file on this device.
func (s *Store) Clear(id string) {
	for _, c := range s.Copies() {
		if c.ID != id || !c.Ended() {
			continue
		}
		s.copier.Clear(id)
		for _, e := range []session.Endpoint{c.Src, c.Dst} {
			if e.Host == "" && s.owns(e.Path) {
				_ = os.RemoveAll(filepath.Dir(e.Path))
			}
		}
		s.mu.Lock()
		delete(s.notes, id)
		s.saveLocked()
		s.mu.Unlock()
	}
}

// Wake tries the copies that wait for a machine again now, for when the app
// comes back to the screen or a machine connects.
func (s *Store) Wake() {
	for _, r := range s.copier.Copies() {
		if r.State == "waiting" {
			_ = s.copier.Resume(r.ID)
		}
	}
}

// Pack returns the file to save or share for a copy that is here: the file
// itself, or a zip file of a folder.
func (s *Store) Pack(c Copy) (string, error) {
	here := c.Here()
	info, err := os.Stat(here)
	if err != nil || !info.IsDir() {
		return here, err
	}
	name := here + ".zip"
	f, err := os.OpenFile(name, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return "", err
	}
	z := zip.NewWriter(f)
	err = errors.Join(z.AddFS(os.DirFS(here)), z.Close(), f.Close())
	if err != nil {
		_ = os.Remove(name)
		return "", err
	}
	return name, nil
}
