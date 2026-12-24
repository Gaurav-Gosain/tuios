package cli

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"tuios.dev/cell"
	"tuios.dev/cellstr"
	"tuios.dev/tml"
	"tuios.dev/ui"
	"tuios.dev/ui/hit"
	"tuios.dev/ui/kit"
)

const (
	notAllowed = "You did not allow this program"
	notRead    = "You did not allow this file"
	askPause   = 400 * time.Millisecond

	questionStart = "This app wants to "
)

type wanted struct{ key, text string }

type question struct {
	wanted
	kind, by string
	yes, no  func()

	shown time.Time
	top   int
	room  int
	wide  int
	seen  []bool
	read  bool
}

func ownFolder() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "tuios")
}

func whoIs(file string) string {
	if file == "" || file == "-" {
		return ""
	}
	at, err := filepath.Abs(file)
	if err != nil {
		return ""
	}
	if to, err := filepath.EvalSymlinks(at); err == nil {
		return to
	}
	return at
}

func sum(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

func madeMark(file string) string {
	who, dir := whoIs(file), ownFolder()
	if who == "" || dir == "" {
		return ""
	}
	return filepath.Join(dir, "tml-made", sum([]byte(who)))
}

func isMine(file string, src []byte) bool {
	at := madeMark(file)
	b, err := os.ReadFile(at)
	return at != "" && err == nil && string(b) == sum(src)
}

func setMine(file string, src []byte) {
	if at := madeMark(file); at != "" && os.MkdirAll(filepath.Dir(at), 0o700) == nil {
		_ = os.WriteFile(at, []byte(sum(src)), 0o600)
	}
}

// Built says that the app at to is a copy of src, the TML file at from. When
// the person made that file here, the app runs its programs without a question
// too.
func Built(from, to string, src []byte) {
	if isMine(from, src) {
		setMine(to, src)
	}
}

func knownOf(doc *tml.Node) map[string]bool {
	known := map[string]bool{}
	doc.Walk(func(n *tml.Node, _ string) bool {
		if n.Type == "data" {
			known[wantedBy(n.AttrString("file"), n.AttrString("cmd")).key] = true
		}
		for _, a := range n.Attrs {
			if a.Name == "href" {
				known[linkWanted(a.Value.Text()).key] = true
			}
			if !strings.HasPrefix(a.Name, "on-") {
				continue
			}
			acts, _ := tml.ParseActions(a.Value.Text())
			for _, act := range acts {
				switch act.Name {
				case "run":
					if cmd, err := act.Args[1].Eval(nil); err == nil && len(act.Args[1].Deps()) == 0 {
						known[programWanted(argvOf(cmd)).key] = true
					}
				case "open":
					known[linkWanted(act.Literal(0)).key] = true
				}
			}
		}
		return true
	})
	return known
}

func askedBy(doc *tml.Node, ptr string) string {
	n := doc.At(ptr)
	if n == nil {
		return "This app"
	}
	name := n.AttrString("title")
	if name == "" {
		name = n.AttrString("label")
	}
	if name == "" {
		n.Walk(func(n *tml.Node, _ string) bool {
			name += n.Text
			return true
		})
	}
	name = strings.Join(strings.Fields(strings.ReplaceAll(fileText(name), "\"", "'")), " ")
	if name == "" || strings.Contains(name, "{") {
		return "A " + n.Type
	}
	if n.Type != "button" {
		return "A part with the name \"" + cellstr.Cut(name, 30, "…") + "\""
	}
	return "The button \"" + cellstr.Cut(name, 30, "…") + "\""
}

func shellLine(cmd string) []string { return []string{"sh", "-c", cmd} }

func commandKey(argv []string) string {
	b, _ := json.Marshal(argv)
	return "run " + string(b)
}

func commandText(argv []string) string {
	if len(argv) == 3 && argv[0] == "sh" && argv[1] == "-c" {
		return argv[2]
	}
	words := make([]string, len(argv))
	for i, w := range argv {
		if words[i] = shellWord(w); w == "" {
			words[i] = "''"
		}
	}
	return strings.Join(words, " ")
}

func plainly(s string) string {
	return escaped(s, func(r rune) bool { return r < unicode.MaxASCII })
}

func fileText(s string) string {
	return escaped(s, func(r rune) bool {
		return unicode.IsPrint(r) && (!unicode.IsLetter(r) || r <= unicode.MaxLatin1 || !strings.ContainsFunc(s, func(r rune) bool { return r < unicode.MaxASCII && unicode.IsLetter(r) }))
	})
}

func escaped(s string, plain func(r rune) bool) string {
	var b strings.Builder
	for _, r := range s {
		if r == '\n' || r != unicode.ReplacementChar && unicode.IsPrint(r) && plain(r) {
			b.WriteRune(r)
			continue
		}
		b.WriteString(strings.Trim(strconv.QuoteRuneToASCII(r), "'"))
	}
	return b.String()
}

func (a *tmlApp) wantData(list []*dataSource) {
	for _, d := range list {
		if d.stop != nil {
			continue
		}
		q := &question{kind: "program", wanted: wantedBy(d.file, d.cmd), by: "This app runs a program when it starts.", no: func() { a.post(d.ptr+"_error", notAllowed) }}
		if d.every > 0 {
			q.by = "This app runs a program when it starts, and again every " + d.every.String() + "."
		}
		if d.file != "" {
			q.kind, q.by = "file", ""
			q.no = func() { a.post(d.ptr+"_error", notRead) }
		}
		real := realFile(d.file)
		q.yes = func() {
			if d.stop == nil {
				ctx, stop := context.WithCancel(a.ctx)
				d.stop = stop
				go a.loop(ctx, d, real)
			}
		}
		a.want(q)
	}
}

func (a *tmlApp) link(address, by string) {
	name, isFile := strings.CutPrefix(address, "file:")
	show := func() { a.s.Say("Open this page in your browser: " + address) }
	if isFile {
		show = func() { a.s.Say("Open this file: " + name) }
	}
	if a.quiet {
		show()
		return
	}
	q := &question{kind: "page", by: by, wanted: linkWanted(address), no: func() {}}
	at := address
	if isFile {
		q.kind, at = "open", realFile(name)
	}
	q.yes = func() {
		if a.open(at) != nil {
			show()
		}
	}
	a.want(q)
}

func (a *tmlApp) want(q *question) {
	if a.known[q.key] || a.all && (q.kind == "program" || q.kind == "file") {
		q.yes()
		return
	}
	a.asks = append(a.asks, q)
}

func (q *question) words() (title, about, yes string) {
	switch q.kind {
	case "file":
		return "read a file", "It shows the rows of this file.", "Read it"
	case "page":
		return "open a web page", q.by + " opens this address in your browser. Check the address.", "Open it"
	case "open":
		return "open a file", q.by + " opens this file in another program. A file can also start a program. Say yes only if you know this file.", "Open it"
	}
	return "run a program", q.by + " It can read and change your files. Say yes only if you trust this app.", "Run it"
}

func (q *question) lines(w int) []string {
	var out []string
	for part := range strings.SplitSeq(q.text, "\n") {
		line, n := "", 0
		for _, r := range part {
			k := ui.Width(string(r))
			if n+k > w && n > 0 {
				out = append(out, line)
				line, n = "", 0
			}
			line += string(r)
			n += k
		}
		out = append(out, line)
	}
	return out
}

func (a *tmlApp) drawQuestion(f *ui.Frame) {
	if len(a.asks) == 0 {
		return
	}
	q, d := a.asks[0], &a.box
	first := q.shown.IsZero()
	if first {
		q.shown = a.clock()
	}
	title, about, yes := q.words()
	no := "Not now"
	d.Width = min(64, f.Buf.W-4)
	if d.Width < 38 {
		title, no = strings.ToUpper(title[:1])+title[1:]+"?", "No"
	} else {
		title = questionStart + title
	}
	d.ID, d.Title, d.Text = hit.Key("tml.ask"), title, about
	wide := max(d.Width-8, 1)
	lines := q.lines(wide)
	if wide != q.wide {
		q.wide, q.seen = wide, make([]bool, len(lines))
	}
	q.room = max(min(len(lines), f.Buf.H-9-linesOf(about, d.Width-6)), 1)
	q.top = max(min(q.top, len(lines)-q.room), 0)
	d.BodyH = q.room
	d.Body = func(f *ui.Frame, r cell.Rect) {
		st := f.Style(ui.TextStrong, 0)
		for i := range q.room {
			at, line := q.top+i, lines[q.top+i]
			f.TextCut(r.X+2, r.Y+i, line, st, r.W-2)
			f.Set(r.X, r.Y+i, '▎', f.Style(ui.TextFaint, 0))
			if ui.Width(line) <= r.W-2 && r.X >= 0 && r.X+r.W <= f.Buf.W && r.Y+i < f.Buf.H-2 {
				q.seen[at] = true
			}
		}
	}
	d.Hint = ""
	d.Actions = []kit.DialogButton{{Label: no, Kind: kit.Secondary}}
	if q.read {
		d.Actions = append(d.Actions, kit.DialogButton{Label: yes, Kind: kit.Secondary})
	} else {
		d.Hint = strconv.Itoa(len(lines)-q.top-q.room) + " more lines below"
		if d.Width < 38 {
			d.Hint = "Scroll down"
		}
		if d.Width < 18 || f.Buf.H < 12 {
			d.Hint = "Make this window bigger"
		}
	}
	if first {
		d.Focus = 0
		d.Open(f.Now)
	}
	d.Focus = min(d.Focus, len(d.Actions)-1)
	d.Actions[d.Focus].Kind = kit.Primary
	d.Draw(f, f.Rect())
	if !q.read && !slices.Contains(q.seen, false) {
		q.read = true
		f.Wake(f.Now)
	}
}

func linesOf(s string, w int) int {
	n, used := 1, 0
	for _, word := range strings.Fields(s) {
		k := ui.Width(word)
		if used > 0 && used+1+k > w {
			n, used = n+1, 0
		}
		used += k + 1
	}
	return n
}

func (a *tmlApp) answer(ev ui.Event) {
	q := a.asks[0]
	if q.shown.IsZero() || a.clock().Sub(q.shown) < askPause {
		return
	}
	switch {
	case ev.Is("down", "j", "pgdown"), ev.Kind == ui.MouseEvent && ev.Mouse.Button == ui.WheelDown:
		q.top += step(ev, q.room)
		return
	case ev.Is("up", "k", "pgup"), ev.Kind == ui.MouseEvent && ev.Mouse.Button == ui.WheelUp:
		q.top -= step(ev, q.room)
		return
	}
	act := a.box.Update(ev)
	if act.Kind != ui.Activate && act.Kind != ui.Dismiss {
		return
	}
	yes := act.Kind == ui.Activate && act.Index == 1
	if yes {
		a.known[q.key] = true
	}
	var left []*question
	for _, o := range a.asks {
		switch {
		case o.key != q.key:
			left = append(left, o)
		case yes:
			o.yes()
		default:
			o.no()
		}
	}
	a.asks = left
	a.apply()
}

func step(ev ui.Event, room int) int {
	if ev.Is("pgdown", "pgup") {
		return max(room-1, 1)
	}
	return 1
}
