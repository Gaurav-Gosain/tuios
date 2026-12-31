package phonetest

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"image"
	"image/color"
	"image/png"
	"path"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/files"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

// Files is a phone.Files with fixed data. Set its fields before the app reads
// them.
type Files struct {
	// Tree holds the entries of each folder.
	Tree map[string][]files.Entry
	// Changed is what git says, and Patch how each file differs.
	Changed []files.Entry
	Patch   map[string]string
	// Views is what each file holds.
	Views map[string]files.View
	// Raw is the content of files that the app reads whole.
	Raw map[string][]byte
	// Access is what the device may do on a machine.
	Access map[string]files.Access
	// Home is the home folder of each machine, or empty for /home/me.
	Home string
	// Refused is why a machine does not make the folder that takes files, and
	// Received what the device may do in it.
	Refused  error
	Received *files.Access
	// Fail is what each call to a machine returns.
	Fail error
	// Gone are folders that a machine names and does not have.
	Gone []string
	// Picked is what the picker and the camera give.
	Picked []files.Taken
	// Moved runs after the copies change.
	Moved func()

	mu    sync.Mutex
	list  []files.Copy
	calls []string
}

const token = `package auth

import "time"

const refreshSkew = 30 * time.Second

type Token struct {
	Value     string
	ExpiresAt time.Time
}

// Stale says that the token ends soon.
func (t Token) Stale() bool {
	left := time.Until(t.ExpiresAt)
	return left <= refreshSkew
}
`

const tokenPatch = `diff --git a/internal/auth/token.go b/internal/auth/token.go
--- a/internal/auth/token.go
+++ b/internal/auth/token.go
@@ -9,7 +9,9 @@ type Token struct {
 	ExpiresAt time.Time
 }
 
+// Stale says that the token ends soon.
 func (t Token) Stale() bool {
-	return time.Now().After(t.ExpiresAt)
+	left := time.Until(t.ExpiresAt)
+	return left <= refreshSkew
 }
`

const legacyPatch = `diff --git a/internal/auth/legacy.go b/internal/auth/legacy.go
deleted file mode 100644
--- a/internal/auth/legacy.go
+++ /dev/null
@@ -1,6 +0,0 @@
-package auth
-
-// Old reports a token of the first version, which had no end time and was checked by the server alone.
-func Old(t Token) bool {
-	return t.ExpiresAt.IsZero()
-}
`

const readme = `# web

The site and its sign-in.

## Run it

    go run ./cmd/web

- Open **localhost:8080**
- Sign in with a test user

![The sign-in page](login-screen.png)

| Part | Folder |
|---|---|
| Sign-in | internal/auth |
| Pages | web/pages |
`

// Entry is a name in a folder. A size under 0 makes it a folder.
func Entry(file string, size int64, age time.Duration) files.Entry {
	e := files.Entry{FileInfo: session.FileInfo{Name: path.Base(file), Path: file, Kind: "file", Size: size, MTime: Now.Add(-age).UnixMilli()}}
	if size < 0 {
		e.Kind, e.Size = "dir", 0
	}
	return e
}

func said(e files.Entry, rel, git string) files.Entry {
	e.Rel, e.Git = rel, git
	return e
}

var picture = sync.OnceValue(func() []byte {
	m := image.NewRGBA(image.Rect(0, 0, 900, 1400))
	for y := range 1400 {
		for x := range 900 {
			c := color.RGBA{uint8(40 + y/14), uint8(60 + x/9), 150, 255}
			if x > 120 && x < 780 && (y > 500 && y < 600 || y > 660 && y < 760) {
				c = color.RGBA{245, 245, 248, 255}
			}
			m.SetRGBA(x, y, c)
		}
	}
	var b bytes.Buffer
	_ = png.Encode(&b, m)
	return b.Bytes()
})

// NewFiles is a project on devbox, a machine that takes files, and build-01,
// which lets the device see names only.
func NewFiles() *Files {
	const web, auth = "/home/me/src/web", "/home/me/src/web/internal/auth"
	all := files.Access{Files: true, Write: true, Roots: []string{"/home/me"}}
	tok, tokTest := Entry(auth+"/token.go", 1920, 4*time.Minute), Entry(auth+"/token_test.go", 4100, 4*time.Minute)
	return &Files{
		Tree: map[string][]files.Entry{
			"/home/me": {Entry("/home/me/Downloads", -1, 26*time.Hour), Entry("/home/me/src", -1, 3*time.Hour)},
			web: {Entry(web+"/docs", -1, 26*time.Hour), Entry(web+"/internal", -1, 4*time.Minute), Entry(web+"/web", -1, 6*24*time.Hour),
				Entry(web+"/README.md", 6200, 26*time.Hour), Entry(web+"/go.mod", 830, 9*24*time.Hour), Entry(web+"/login-screen.png", 412000, 62*time.Minute), Entry(web+"/seed.db", 2_100_000, 3*24*time.Hour),
				Entry(web+"/release-notes-for-the-sign-in-with-many-more-words.txt", 90000, 400*24*time.Hour)},
			web + "/internal": {Entry(auth, -1, 4*time.Minute)},
			auth:              {tok, tokTest},
			web + "/docs":     {},
			"/srv/infra":      {Entry("/srv/infra/modules", -1, 26*time.Hour), Entry("/srv/infra/main.tf", 2300, 6*time.Minute), Entry("/srv/infra/users_v2.sql", 700, 6*time.Minute)},
		},
		Changed: []files.Entry{said(tok, "internal/auth/token.go", "modified"), said(tokTest, "internal/auth/token_test.go", "untracked"),
			said(Entry(auth+"/legacy.go", 0, 20*time.Minute), "internal/auth/legacy.go", "deleted")},
		Patch: map[string]string{auth + "/token.go": tokenPatch, auth + "/legacy.go": legacyPatch},
		Views: map[string]files.View{
			auth + "/token.go":        {Kind: "text", Text: token, Size: 1920, MTime: tok.MTime},
			web + "/README.md":        {Kind: "text", Text: readme, Size: 6200, MTime: Now.Add(-26 * time.Hour).UnixMilli()},
			web + "/login-screen.png": {Kind: "image", Image: bytes.Clone(picture()), Mime: "image/png", Size: 412000, MTime: Now.Add(-time.Hour).UnixMilli()},
			web + "/go.mod":           {Kind: "text", Text: "module example.com/web\n\ngo 1.26\n", Size: 830},
			web + "/seed.db":          {Kind: "binary", Size: 2_100_000, MTime: Now.Add(-3 * 24 * time.Hour).UnixMilli()},
		},
		Access: map[string]files.Access{"devbox": all, "laptop": all, "build-01": {}},
	}
}

// Copying is copies in each state.
func Copying() []files.Copy {
	at := func(id, name, state string, src, dst session.Endpoint, size, done int64) files.Copy {
		return files.Copy{TransferRow: session.TransferRow{ID: id, Name: name, State: state, Src: src, Dst: dst, Size: size, Done: done, Verified: state == "done"}, For: files.ToSave}
	}
	here := func(name string) session.Endpoint { return session.Endpoint{Path: "/app/in/" + name} }
	on := func(machine, p string) session.Endpoint { return session.Endpoint{Host: machine, Path: p} }
	trace := at("c1", "trace.zip", "running", on("devbox", "/tmp/trace.zip"), here("trace.zip"), 120_000_000, 48_000_000)
	trace.ETAms = 9000
	list := []files.Copy{trace}
	for _, id := range []string{"c2", "c3", "c4"} {
		c := at(id, "photo-"+id+".jpg", "waiting", here(id), on("laptop", "/home/me/Pictures/"+id), 3_000_000, 1_800_000)
		c.For, c.Group = files.ToFolder, "photos"
		list = append(list, c)
	}
	report := at("c5", "report.pdf", "conflict", on("devbox", "/home/me/report.pdf"), on("laptop", "/home/me/Documents/report.pdf"), 1_400_000, 0)
	report.For, report.ConflictCount = files.ToFolder, 1
	report.Conflicts = []session.ConflictItem{{Rel: "report.pdf", DstSize: 1_200_000, DstMTime: Now.Add(-6 * 24 * time.Hour).UnixMilli(), SrcSize: 1_400_000, SrcMTime: Now.Add(-time.Hour).UnixMilli()}}
	notes := at("c6", "notes.txt", "failed", here("notes.txt"), on("build-01", "/srv/infra/notes.txt"), 900, 0)
	notes.For, notes.Code, notes.Error = files.ToFolder, "forbidden", "the path is outside files_roots"
	build := at("c7", "build.log", "done", on("build-01", "/srv/infra/build.log"), here("build.log"), 2_000_000, 2_000_000)
	sent := at("c8", "login-screen.png", "done", here("login-screen.png"), on("laptop", "/home/me/Downloads/tuios/login-screen.png"), 412_000, 412_000)
	sent.For, sent.Final = files.ToFolder, sent.Dst.Path
	return append(list, report, notes, build, sent)
}

// Set changes the copies.
func (f *Files) Set(list []files.Copy) {
	f.mu.Lock()
	f.list = list
	f.mu.Unlock()
	if f.Moved != nil {
		f.Moved()
	}
}

// Calls are what the app asked so far.
func (f *Files) Calls() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.calls)
}

func (f *Files) note(words ...string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, strings.Join(words, " "))
	return f.Fail
}

// Open implements phone.Files, as the other methods do.
func (f *Files) Open(machine, dir string, _ int, hidden bool) (files.Folder, error) {
	if err := f.note("open", machine, dir); err != nil {
		return files.Folder{}, err
	}
	home := cmp.Or(f.Home, "/home/me")
	if below, ok := strings.CutPrefix(dir, "~/"); ok {
		dir = home + "/" + below
	}
	if slices.Contains(f.Gone, dir) {
		return files.Folder{}, &dc.VerbCallError{Code: session.ErrVerbNoFile, Message: "list: " + dir + " does not exist"}
	}
	if dir == "" {
		dir = home
	}
	access := f.Access[machine]
	list := f.Tree[dir]
	if hidden {
		list = append(slices.Clone(list), Entry(dir+"/.env.example", 120, time.Hour))
	}
	return files.Folder{Dir: dir, Parent: path.Dir(dir), Home: home, Entries: list, Total: len(list), Access: &access}, nil
}

func (f *Files) Find(machine, dir, what, query string, _ bool) (files.Found, error) {
	if err := f.note("find", machine, dir, what, query); err != nil {
		return files.Found{}, err
	}
	out := files.Found{Dir: dir, Git: true}
	if what == files.Changed {
		out.Entries = f.Changed
		return out, nil
	}
	for at, list := range f.Tree {
		for _, e := range list {
			if rel, ok := strings.CutPrefix(e.Path, dir+"/"); ok && strings.HasPrefix(at, dir) && (what == files.Recent && !e.Folder() || what == files.ByName && strings.Contains(strings.ToLower(e.Name), strings.ToLower(query))) {
				e.Rel = rel
				out.Entries = append(out.Entries, e)
			}
		}
	}
	slices.SortFunc(out.Entries, func(a, b files.Entry) int {
		if a.MTime != b.MTime {
			return int((b.MTime - a.MTime) / 1000)
		}
		return strings.Compare(a.Path, b.Path)
	})
	return out, nil
}

func (f *Files) View(machine, file string, _, _ int) (files.View, error) {
	if err := f.note("view", machine, file); err != nil {
		return files.View{}, err
	}
	if v, ok := f.Views[file]; ok {
		return v, nil
	}
	return files.View{Kind: "binary"}, nil
}

func (f *Files) Text(_, file string, _ int64) (string, int64, error) {
	return f.Views[file].Text, 0, f.Fail
}

func (f *Files) Diff(_, file string) (string, string, error) {
	p := f.Patch[file]
	if p == "" {
		return "", "", f.Fail
	}
	return "modified", p, f.Fail
}

func (f *Files) MakeFolder(machine, dir, name string) (string, error) {
	err := f.note("make-folder", machine, dir, name)
	if err == nil {
		f.Tree[dir] = append([]files.Entry{Entry(dir+"/"+name, -1, 0)}, f.Tree[dir]...)
	}
	return dir + "/" + name, err
}

// Receive makes the first folder of the machine that takes files.
func (f *Files) Receive(machine string) (string, error) {
	if err := cmp.Or(f.note("receive", machine), f.Refused); err != nil {
		return "", err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	at := f.Access[machine]
	if len(at.Roots) == 0 {
		return "", errors.New("no folder")
	}
	dir := strings.Replace(at.Roots[0], "~", cmp.Or(f.Home, "/home/me"), 1)
	if _, ok := f.Tree[dir]; !ok {
		f.Tree[dir] = []files.Entry{}
	}
	if f.Received != nil {
		f.Access[machine] = *f.Received
	}
	return dir, nil
}

func (f *Files) Rename(machine, file, name string) error {
	return f.note("rename", machine, file, name)
}

func (f *Files) Trash(machine string, paths ...string) ([]files.Trashed, error) {
	if err := f.note("trash", machine, strings.Join(paths, " ")); err != nil {
		return nil, err
	}
	return []files.Trashed{{From: paths[0], File: "t1"}}, nil
}

func (f *Files) Untrash(machine string, list []files.Trashed) error {
	return f.note("untrash", machine, list[0].From)
}

func (f *Files) add(c files.Copy) files.Copy {
	f.mu.Lock()
	c.ID = "n" + string(rune('0'+len(f.list)))
	f.list = append([]files.Copy{c}, f.list...)
	f.mu.Unlock()
	return c
}

func (f *Files) Get(machine, file string, p files.Purpose) (files.Copy, error) {
	err := f.note("get", machine, file, string(p))
	return f.add(files.Copy{TransferRow: session.TransferRow{Name: path.Base(file), State: "running", Size: 1000, Src: session.Endpoint{Host: machine, Path: file}}, For: p}), err
}

func (f *Files) Between(from, file, to, dir string) (files.Copy, error) {
	if err := f.note("between", from, file, to, dir); err != nil {
		return files.Copy{}, err
	}
	return f.add(files.Copy{TransferRow: session.TransferRow{Name: path.Base(file), State: "running", Size: 1000, Src: session.Endpoint{Host: from, Path: file}, Dst: session.Endpoint{Host: to, Path: dir}}, For: files.ToFolder}), nil
}

func (f *Files) Put(machine, dir string, list []files.Taken) ([]files.Copy, error) {
	return nil, f.note("put", machine, dir, names(list))
}

func names(list []files.Taken) string {
	var out []string
	for _, t := range list {
		out = append(out, t.Name)
	}
	return strings.Join(out, " ")
}

func (f *Files) Give(a files.Agent, say string, list []files.Taken) ([]files.Copy, error) {
	return nil, f.note("give", a.Machine, a.Window, say, names(list))
}

func (f *Files) Hand(a files.Agent, say, from, file string, _ int64) (files.Copy, error) {
	return files.Copy{}, f.note("hand", a.Machine, a.Window, say, from, file)
}

func (f *Files) Elsewhere(id, machine, dir string) error {
	return f.note("elsewhere", id, machine, dir)
}

func (f *Files) Given(group string) (files.Agent, []string, bool) {
	var a files.Agent
	var paths []string
	ready := true
	for _, c := range f.Copies() {
		if c.Group == group {
			a, paths, ready = c.Agent, append(paths, c.Final), ready && c.Complete()
		}
	}
	return a, paths, ready && len(paths) > 0
}

func (f *Files) mark(group string, fn func(*files.Copy)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.list = slices.Clone(f.list)
	for i := range f.list {
		if f.list[i].Group == group || f.list[i].ID == group {
			fn(&f.list[i])
		}
	}
}

func (f *Files) MarkTaken(group string) {
	_ = f.note("taken", group)
	f.mark(group, func(c *files.Copy) { c.Taken = true })
}

func (f *Files) MarkTried(group string) {
	_ = f.note("tried", group)
	f.mark(group, func(c *files.Copy) { c.Tried = true })
}

func (f *Files) Copies() []files.Copy {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.list)
}

// Keep implements phone.Files.
func (f *Files) Keep(list []files.Taken) ([]files.Taken, error) {
	out := slices.Clone(list)
	for i := range out {
		out[i].Path = "kept/" + out[i].Name
	}
	return out, f.note("keep", names(list))
}

// KeepOnly implements phone.Files.
func (f *Files) KeepOnly(paths []string) { _ = f.note("keeps", strings.Join(paths, " ")) }

// Local implements phone.Files.
func (f *Files) Local(p string) string { return "/app/" + p }

// Carry implements phone.Files with copies that begin and do not move. Copied
// moves them.
func (f *Files) Carry(a files.Agent, group string, list []files.Taken) error {
	if err := f.note("carry", a.Machine, a.Window, group, names(list)); err != nil {
		return err
	}
	f.mu.Lock()
	f.list = slices.DeleteFunc(slices.Clone(f.list), func(c files.Copy) bool { return c.Group == group })
	f.mu.Unlock()
	for _, t := range list {
		to := "/run/user/1000/tuios/drop/1/" + t.Name
		f.add(files.Copy{TransferRow: session.TransferRow{Name: t.Name, State: "running", Size: t.Size, Src: session.Endpoint{Path: f.Local(t.Path)}, Dst: session.Endpoint{Host: a.Machine, Path: to}, Target: to}, For: files.ToMessage, Group: group, Agent: a})
	}
	f.moved()
	return nil
}

// Copied moves each copy of a message to the part done of its size, with state
// and the code of its error.
func (f *Files) Copied(done float64, state, code string) {
	f.mu.Lock()
	f.list = slices.Clone(f.list)
	for i := range f.list {
		if c := &f.list[i]; c.For == files.ToMessage {
			c.Done, c.State, c.Code = int64(done*float64(c.Size)), state, code
		}
	}
	f.mu.Unlock()
	f.moved()
}

func (f *Files) moved() {
	if f.Moved != nil {
		f.Moved()
	}
}

// Carried implements phone.Files.
func (f *Files) Carried(group string, list []files.Taken) {
	_ = f.note("carried", group, names(list))
	f.mu.Lock()
	defer f.mu.Unlock()
	f.list = slices.DeleteFunc(slices.Clone(f.list), func(c files.Copy) bool { return c.Group == group })
}

func (f *Files) Drop(list []files.Taken)        { _ = f.note("drop", names(list)) }
func (f *Files) Pause(id string) error          { return f.note("pause", id) }
func (f *Files) Resume(id string) error         { return f.note("resume", id) }
func (f *Files) Cancel(id string) error         { return f.note("cancel", id) }
func (f *Files) Answer(id, choice string) error { return f.note("answer", id, choice) }
func (f *Files) Clear(id string)                { _ = f.note("clear", id) }

func (f *Files) PickFiles() ([]files.Taken, error) { return f.Picked, f.note("pick") }
func (f *Files) TakePhoto() ([]files.Taken, error) { return f.Picked, f.note("photo") }
func (f *Files) Save(c files.Copy) (bool, error)   { return true, f.note("save", c.Name) }
func (f *Files) Share(c files.Copy) error          { return f.note("share", c.Name) }
func (f *Files) OpenWith(c files.Copy) error       { return f.note("open with", c.Name) }

// Bytes implements phone.Files with Raw, or with the preview of the file.
func (f *Files) Bytes(_ context.Context, machine, file string, most int64) ([]byte, error) {
	if err := f.note("bytes", machine, file); err != nil {
		return nil, err
	}
	data, ok := f.Raw[file]
	if v := f.Views[file]; !ok {
		if data = v.Image; v.Text != "" {
			data = []byte(v.Text)
		}
	}
	switch {
	case data == nil:
		return nil, errors.New("no such file")
	case int64(len(data)) > most:
		return nil, files.ErrTooLarge
	}
	return data, nil
}

func (f *Files) Part(ctx context.Context, machine, file string, offset int64, length int) ([]byte, int64, error) {
	data, err := f.Bytes(ctx, machine, file, 1<<40)
	if err != nil {
		return nil, 0, err
	}
	size := int64(len(data))
	offset = min(offset, size)
	return data[offset:min(size, offset+int64(length))], size, nil
}

func (f *Files) Has(_, file string) bool {
	_, raw := f.Raw[file]
	_, view := f.Views[file]
	return raw || view || f.Tree[file] != nil
}

// ErrAway is the error of a machine that does not answer.
var ErrAway = errors.New("devbox does not answer")
