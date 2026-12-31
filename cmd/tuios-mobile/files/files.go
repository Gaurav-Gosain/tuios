// Package files reads the folders and files of a machine and copies files
// between machines and this device. It has no views.
package files

import (
	"context"
	"errors"
	"net"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/internal/feedback"
	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

// Options say how a Store reaches the machines and where it keeps its files.
type Options struct {
	// Dir is a folder of the app for the copies on their way.
	Dir string
	// Call runs a verb on a machine and decodes the reply into out.
	Call func(machine, verb string, params map[string]any, out any) error
	// Dial opens a connection to the daemon of a machine for a copy. It must
	// not wake links that rest because the app is in the background.
	Dial func(ctx context.Context, machine string, bulk bool) (net.Conn, error)
	// Changed runs after a copy changes. It must not block.
	Changed func()
}

// Store is the files of every machine, as this device sees them.
type Store struct {
	o      Options
	copier *session.Copier

	mu    sync.Mutex
	notes map[string]note
	carry sync.Mutex
}

// Entry is one name in a folder or in the result of a search.
type Entry struct {
	session.FileInfo
	// Rel is the path below the folder of a search.
	Rel string `json:"rel"`
	// Git is modified, added, deleted, renamed or untracked, for Changed.
	Git string `json:"git"`
}

// Folder reports whether a touch on the entry opens a folder.
func (e Entry) Folder() bool {
	return e.Kind == "dir" || e.Kind == "symlink" && e.LinkKind == "dir"
}

// Access is what this device may do in a folder of a machine.
type Access struct {
	Files bool     `json:"files"`
	Write bool     `json:"write"`
	Roots []string `json:"roots"`
}

// Folder is a page of a folder.
type Folder struct {
	Dir     string  `json:"dir"`
	Parent  string  `json:"parent"`
	Home    string  `json:"home"`
	Entries []Entry `json:"entries"`
	Total   int     `json:"total"`
	// Next is the offset of the next page, 0 on the last one.
	Next   int  `json:"next"`
	Capped bool `json:"capped"`
	// Denied counts the names that the machine keeps from this device.
	Denied int `json:"denied"`
	// Access is nil when the machine does not say it.
	Access *Access `json:"access"`
}

// Open reads the page of a folder that starts at offset. An empty dir is the
// home folder of the machine.
func (s *Store) Open(machine, dir string, offset int, hidden bool) (Folder, error) {
	var f Folder
	params := map[string]any{"offset": offset, "limit": 500, "hidden": hidden}
	if dir != "" {
		params["dir"] = dir
	}
	err := s.o.Call(machine, "file-list", params, &f)
	return f, err
}

// What Find looks for.
const (
	ByName  = "name"
	Recent  = "recent"
	Changed = "changed"
)

// Found is the result of a search.
type Found struct {
	Dir     string  `json:"dir"`
	Entries []Entry `json:"entries"`
	// Capped says that there can be more.
	Capped bool `json:"capped"`
	Git    bool `json:"git"`
	// OneFolder says that the machine has an older tuios, so only the folder
	// itself was searched and not the folders in it.
	OneFolder bool `json:"-"`
}

// Find looks for files below a folder: ByName with a query, Recent for the
// newest files, or Changed for what git says changed.
func (s *Store) Find(machine, dir, what, query string, hidden bool) (Found, error) {
	var f Found
	params := map[string]any{"what": what, "query": query, "hidden": hidden}
	if dir != "" {
		params["dir"] = dir
	}
	err := s.o.Call(machine, "file-find", params, &f)
	if dc.VerbErrCode(err) != session.ErrVerbUnknownVerb || what == Changed {
		return f, err
	}
	return s.findHere(machine, dir, what, query, hidden)
}

func (s *Store) findHere(machine, dir, what, query string, hidden bool) (Found, error) {
	f := Found{OneFolder: true}
	words := strings.Fields(strings.ToLower(query))
	for offset := 0; ; {
		page, err := s.Open(machine, dir, offset, hidden)
		if err != nil {
			return f, err
		}
		f.Dir, f.Capped = page.Dir, page.Capped
		for _, e := range page.Entries {
			name := strings.ToLower(e.Name)
			if what == Recent && e.Kind != "file" || slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(name, w) }) {
				continue
			}
			e.Rel = e.Name
			f.Entries = append(f.Entries, e)
		}
		if page.Next <= offset {
			break
		}
		offset = page.Next
	}
	if what == Recent {
		slices.SortStableFunc(f.Entries, func(a, b Entry) int { return int(min(1, max(-1, b.MTime-a.MTime))) })
	}
	return f, nil
}

// View is what a file looks like.
type View struct {
	// Kind is image, svg, pdf, video, text, archive, dir or binary.
	Kind   string `json:"kind"`
	Image  []byte `json:"image"`
	Mime   string `json:"mime"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
	Text   string `json:"text"`
	// Truncated says that the text goes on: read on with Text.
	Truncated bool `json:"truncated"`
	Pages     int  `json:"pages"`
	// PDF is the file itself when the machine cannot draw its pages.
	PDF []byte `json:"pdf"`
	// NoTool names the program that the machine misses to draw the file.
	NoTool string `json:"no_tool"`
	// Entries are the names in an archive, and Capped says that it has more.
	Entries []Inside `json:"entries"`
	Capped  bool     `json:"capped"`
	// Head is the first bytes of a file that has no preview.
	Head []byte `json:"head"`
	// Note says why the machine sends no preview.
	Note       string `json:"note"`
	DurationMs int64  `json:"duration_ms"`
	Size       int64  `json:"size"`
	MTime      int64  `json:"mtime"`
}

// Inside is a file or a folder in an archive.
type Inside struct {
	Name string `json:"name"`
	Size int64  `json:"size"`
	Dir  bool   `json:"dir"`
}

// ErrTooLarge says that a file is larger than what the caller takes.
var ErrTooLarge = errors.New("the file is too large")

const readAtOnce = 1 << 20

// Bytes reads a whole file of a machine into memory, most bytes at most.
func (s *Store) Bytes(ctx context.Context, machine, file string, most int64) ([]byte, error) {
	var data []byte
	var want int64
	for {
		part, size, err := s.Part(ctx, machine, file, int64(len(data)), readAtOnce)
		if err != nil {
			return nil, err
		}
		if size > most {
			return nil, ErrTooLarge
		}
		if len(data) == 0 {
			want = size
		}
		left := want - int64(len(data))
		if size != want || left < int64(len(part)) || left > 0 && len(part) == 0 {
			return nil, errors.New("The file changed during the read. Read it again.")
		}
		data = append(data, part...)
		if int64(len(data)) == want {
			return data, nil
		}
	}
}

// Part reads a part of a file, and says how large the file is.
func (s *Store) Part(ctx context.Context, machine, file string, offset int64, length int) (part []byte, size int64, err error) {
	if err := ctx.Err(); err != nil {
		return nil, 0, err
	}
	var out struct {
		Content []byte `json:"content"`
		Size    int64  `json:"size"`
	}
	err = s.o.Call(machine, "file-read", map[string]any{"path": file, "offset": offset, "length": length}, &out)
	return out.Content, out.Size, err
}

// Has reports whether a machine has a file or a folder at a path.
func (s *Store) Has(machine, file string) bool {
	var out struct {
		Exists bool `json:"exists"`
	}
	return s.o.Call(machine, "file-stat", map[string]any{"path": file}, &out) == nil && out.Exists
}

// View reads the preview of a file. page is the page of a PDF, from 1, and
// maxPx the longest side of a picture.
func (s *Store) View(machine, file string, page, maxPx int) (View, error) {
	var v View
	err := s.o.Call(machine, "file-preview", map[string]any{"path": file, "page": max(1, page), "max_px": min(4096, maxPx)}, &v)
	return v, err
}

// Text reads the lines of a text file from a byte offset. next is where to
// read on, 0 at the end.
func (s *Store) Text(machine, file string, offset int64) (text string, next int64, err error) {
	var out struct {
		Text string `json:"text"`
		Next int64  `json:"next_offset"`
		Size int64  `json:"size"`
	}
	err = s.o.Call(machine, "file-preview", map[string]any{"path": file, "offset": offset, "limit": 256 << 10}, &out)
	if out.Next >= out.Size || out.Next <= offset {
		out.Next = 0
	}
	return out.Text, out.Next, err
}

// Diff reads what git says of a file and how it differs from the last commit.
func (s *Store) Diff(machine, file string) (git, diff string, err error) {
	var out struct {
		Git  string `json:"git"`
		Diff string `json:"diff"`
	}
	err = s.o.Call(machine, "file-preview", map[string]any{"path": file, "details": true}, &out)
	return out.Git, out.Diff, err
}

// MakeFolder makes a folder in dir and returns its path.
func (s *Store) MakeFolder(machine, dir, name string) (string, error) {
	if !plainName(name) {
		return "", errName
	}
	var out struct{ Path string }
	err := s.o.Call(machine, "file-mkdir", map[string]any{"path": path.Join(dir, name)}, &out)
	return out.Path, err
}

// Rename gives a file or folder another name in its folder.
func (s *Store) Rename(machine, file, name string) error {
	if !plainName(name) {
		return errName
	}
	return s.o.Call(machine, "file-rename", map[string]any{"from": file, "to": path.Join(path.Dir(file), name)}, nil)
}

// Trashed is a file in the trash of a machine.
type Trashed struct {
	From string `json:"from"`
	File string `json:"file"`
}

// Trash moves files to the trash of the machine. It returns the ones that
// went there also when others did not.
func (s *Store) Trash(machine string, files ...string) ([]Trashed, error) {
	var out struct {
		Trashed []Trashed `json:"trashed"`
		Error   string    `json:"error"`
	}
	err := s.o.Call(machine, "file-trash", map[string]any{"paths": files}, &out)
	if err == nil && out.Error != "" {
		err = errors.New(out.Error)
	}
	return out.Trashed, err
}

// Untrash puts files back where they were.
func (s *Store) Untrash(machine string, files []Trashed) error {
	var errs []error
	for _, f := range files {
		errs = append(errs, s.o.Call(machine, "file-untrash", map[string]any{"file": f.File, "to": f.From}, nil))
	}
	return errors.Join(errs...)
}

var errName = errors.New("Use a name without a slash.")

func plainName(name string) bool {
	return name != "" && name != "." && name != ".." && !strings.ContainsAny(name, "/\x00") && filepath.Base(name) == name
}

// Problem is an error in words for the person.
type Problem struct {
	Text string
	// Right is the right that this device misses there, or empty. The app
	// says how to allow it.
	Right string
}

// Explain puts an error of a machine in words.
func Explain(machine string, err error) Problem {
	if err == nil {
		return Problem{}
	}
	if g := appui.MissingGrant(err); len(g.Missing) > 0 {
		return Problem{Text: machine + " does not let this device use files.", Right: g.Missing[0]}
	}
	if p, ok := known(machine, dc.VerbErrCode(err)); ok {
		return p
	}
	if feedback.Older(dc.VerbErrCode(err), err.Error()) {
		return Problem{Text: feedback.Update}
	}
	if errors.Is(err, ErrTooLarge) {
		return Problem{Text: "This file is too large. Choose a smaller file."}
	}
	return Problem{Text: "The file request failed. Check the connection and try again."}
}

// Why puts the error of a copy in words.
func Why(c Copy) Problem {
	if c.Code == session.ErrVerbForbidden && c.Dst.Host != "" {
		return Problem{Text: "This folder takes no files from this device."}
	}
	if p, ok := known(c.Machine(), c.Code); ok {
		return p
	}
	if feedback.Older(c.Code, c.Error) {
		return Problem{Text: feedback.Update}
	}
	if c.Code == session.ErrVerbInvalidParams {
		return Problem{Text: "The copy stopped. Choose a different folder and try again."}
	}
	return Problem{Text: "The copy stopped. Check the connection and try again."}
}

func known(machine, code string) (Problem, bool) {
	words := map[string]string{
		session.ErrVerbUnknownVerb:     feedback.Update,
		session.ErrVerbForbidden:       machine + " keeps this folder from your other machines. Choose another folder.",
		session.ErrVerbCrossDevice:     "The trash of " + machine + " is on another disk. Remove this file on the machine.",
		session.ErrVerbNoTrash:         machine + " has no trash. Remove this file on the machine.",
		session.ErrVerbHostUnreachable: machine + " does not answer. Try again when it is back.",
		session.ErrVerbNoFile:          "This file is not there now.",
		session.ErrVerbFileExists:      "This name is in use here. Use another name.",
		session.ErrVerbNoPermission:    machine + " does not let its own user do this here. Choose another folder.",
		session.ErrVerbDiskFull:        "The disk is full. Free some room, then try again.",
		session.ErrVerbHashMismatch:    "The file changed while it was copied. Try again.",
	}[code]
	return Problem{Text: words}, words != ""
}
