package session

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"unicode"

	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
)

const resumeProgramCommand = "resume-program"

var errResumeUnsafePath = errors.New("the path of tuios or of the resume file needs quoting, so nothing was typed")

type programOffers struct {
	mu sync.Mutex
	m  map[string]*SavedProgram
}

func (o *programOffers) put(window string, sp *SavedProgram) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.m == nil {
		o.m = make(map[string]*SavedProgram)
	}
	o.m[window] = sp
}

func (o *programOffers) get(window string) *SavedProgram {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.m[window]
}

func (o *programOffers) take(window string, sp *SavedProgram) bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.m[window] != sp {
		return false
	}
	delete(o.m, window)
	return true
}

func (d *Daemon) programOfferFor(sessionName string, w *WindowState) (resumeOffer, bool) {
	sp := w.ProgramResume
	if sp == nil || len(sp.Argv) == 0 || !d.manager.ProgramResume() {
		return resumeOffer{}, false
	}
	if _, err := d.toolBinary(); err != nil {
		return resumeOffer{}, false
	}
	if sp.UID != os.Getuid() {
		logPrintf("Not resuming the program of window %s: it was reported by another user", shortID(w.ID))
		return resumeOffer{}, false
	}
	if sp.Cwd != "" {
		if info, err := os.Stat(sp.Cwd); err != nil || !info.IsDir() {
			logPrintf("Not resuming the program of window %s: the folder it named is gone", shortID(w.ID))
			return resumeOffer{}, false
		}
	}
	d.programOffers.put(w.ID, sp)
	return resumeOffer{
		session:   sessionName,
		window:    w.ID,
		workspace: w.Workspace,
		name:      windowLabelOf(*w),
		argv:      sp.Argv,
		program:   sp,
	}, true
}

func (d *Daemon) typeProgramResume(sess *Session, pty *PTY, plan *resumePlan) (bool, error) {
	if !d.takeProgram(sess, plan) {
		return false, errResumeNothing
	}
	if err := sess.persist(sess.ResurrectionState()); err != nil {
		LogError("Saving session %q before a program resume failed: %v", sess.Name(), err)
	}
	line, remove, err := d.programResumeLine(sess, plan.program)
	if err != nil {
		d.offerProgram(sess, plan.window.ID, plan.program)
		return false, err
	}
	typed, err := pty.writeAtPrompt(line)
	if err != nil || !typed {
		remove()
		d.offerProgram(sess, plan.window.ID, plan.program)
	}
	return typed, err
}

func clearProgramResumeFiles() {
	dir := programResumeDir()
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), "program-") {
			_ = os.Remove(filepath.Join(dir, e.Name()))
		}
	}
}

func programResumeDir() string {
	return filepath.Join(filepath.Dir(getResurrectionDir()), "resume")
}

type programResumeFile struct {
	Argv []string `json:"argv"`
	Cwd  string   `json:"cwd,omitempty"`
	Dir  string   `json:"dir,omitempty"`
}

func (d *Daemon) programResumeLine(sess *Session, sp *SavedProgram) (string, func(), error) {
	bin, path, remove, err := d.programResumeFile(sp)
	if err != nil {
		return "", nil, err
	}
	if !plainPath(bin) || !plainPath(path) {
		remove()
		return "", nil, errResumeUnsafePath
	}
	shell, _ := sess.resolveShell()
	return " " + shellCommandPrefix(shell) + bin + " " + resumeProgramCommand + " " + path, remove, nil
}

func (d *Daemon) programResumeFile(sp *SavedProgram) (bin, path string, remove func(), err error) {
	bin, err = d.toolBinary()
	if err != nil {
		return "", "", nil, err
	}
	dir := programResumeDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", "", nil, err
	}
	if err := os.Chmod(dir, 0o700); err != nil { //nolint:gosec // a folder needs the x bit, and 0700 is owner only
		return "", "", nil, err
	}
	data, err := jsonx.Marshal(programResumeFile{Argv: sp.Argv, Cwd: sp.Cwd, Dir: sp.Dir})
	if err != nil {
		return "", "", nil, err
	}
	f, err := os.CreateTemp(dir, "program-*.json")
	if err != nil {
		return "", "", nil, err
	}
	path = f.Name()
	remove = func() { _ = os.Remove(path) }
	_, werr := f.Write(data)
	cerr := f.Close()
	if werr != nil || cerr != nil {
		remove()
		return "", "", nil, errors.Join(werr, cerr)
	}
	return bin, path, remove, nil
}

func shellCommandPrefix(shell string) string {
	switch strings.TrimSuffix(filepath.Base(shell), ".exe") {
	case "bash", "zsh", "sh", "dash", "ksh", "mksh", "yash", "ash", "busybox":
		return "\\command "
	case "fish":
		return "command "
	case "nu":
		return "^"
	}
	return ""
}

func plainPath(p string) bool {
	if !filepath.IsAbs(p) {
		return false
	}
	for i := 0; i < len(p); i++ {
		c := p[i]
		if !isAlnum(c) && !strings.ContainsRune("_./+-", rune(c)) {
			return false
		}
	}
	return true
}

func isAlnum(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9'
}

// ProgramCommandText is a reported command as the Inbox, list-attention and
// resume-agent show it: each argument as written when it is plain, and
// quoted with every character that is not plain printable text escaped,
// such as a right-to-left override. A program chose these bytes, so they are
// never shown raw.
func ProgramCommandText(argv []string) string {
	parts := make([]string, len(argv))
	for i, a := range argv {
		if a != "" && plainArg(a) {
			parts[i] = a
			continue
		}
		parts[i] = strconv.QuoteToGraphic(a)
	}
	return strings.Join(parts, " ")
}

func plainArg(a string) bool {
	for _, r := range a {
		if r > unicode.MaxASCII || !(isAlnum(byte(r)) || strings.ContainsRune("_@%+=:,./-", r)) {
			return false
		}
	}
	return true
}
