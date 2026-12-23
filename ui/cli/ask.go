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

type wanted struct {
	key, text string
	now       func() (id, text string)
}

type question struct {
	kind    string
	items   []wanted
	again   bool
	yes, no func()

	shown time.Time
	top   int
	room  int
	wide  int
	seen  []bool
	read  bool
}

type answers struct {
	file, who string
	yes       map[string]bool
}

func answersFile() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "tuios", "tml-allowed")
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

func readAnswers(file, who string) *answers {
	a := &answers{file: file, who: who, yes: map[string]bool{}}
	if b, err := os.ReadFile(file); err == nil {
		for line := range strings.Lines(string(b)) {
			a.yes[strings.TrimSpace(line)] = true
		}
	}
	return a
}

func (a *answers) sum(key string) string {
	h := sha256.Sum256([]byte(a.who + "\x00" + key))
	return hex.EncodeToString(h[:])
}

func (a *answers) has(key string) bool { return a.yes[a.sum(key)] }

func (a *answers) add(key string) {
	sum := a.sum(key)
	if a.yes[sum] {
		return
	}
	a.yes[sum] = true
	if a.who == "" || a.file == "" || os.MkdirAll(filepath.Dir(a.file), 0o700) != nil {
		return
	}
	f, err := os.OpenFile(a.file, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	_, _ = f.WriteString(sum + "\n")
	_ = f.Close()
}

func allowed(doc, name string) bool {
	who := whoIs(doc)
	if who == "" {
		return false
	}
	a, w := readAnswers(answersFile(), who), fileWanted(name)
	if !a.has(w.key) {
		return false
	}
	id, _ := w.now()
	return id == "" || a.has(w.key+"\x00"+id)
}

func allow(doc string, w wanted) {
	if who := whoIs(doc); who != "" {
		readAnswers(answersFile(), who).addNow(w)
	}
}

func (a *answers) addNow(w wanted) {
	a.add(w.key)
	if w.now == nil {
		return
	}
	if id, _ := w.now(); id != "" {
		a.add(w.key + "\x00" + id)
	}
}

func shareAnswers(from, to string, src []byte) {
	doc, _, err := tml.Check(src, nil)
	if err != nil || whoIs(from) == "" {
		return
	}
	was, now := readAnswers(answersFile(), whoIs(from)), readAnswers(answersFile(), whoIs(to))
	give := func(w wanted) {
		if !was.has(w.key) {
			return
		}
		now.add(w.key)
		if id, _ := w.now(); id != "" && was.has(w.key+"\x00"+id) {
			now.add(w.key + "\x00" + id)
		}
	}
	doc.Walk(func(n *tml.Node, _ string) bool {
		if n.Type == "data" {
			if name := n.AttrString("file"); name != "" {
				give(fileWanted(name))
			} else {
				give(programWanted(shellLine(n.AttrString("cmd"))))
			}
		}
		for _, a := range n.Attrs {
			if !strings.HasPrefix(a.Name, "on-") {
				continue
			}
			acts, _ := tml.ParseActions(a.Value.Text())
			for _, act := range acts {
				if act.Name == "run" && act.Literal(1) != "" {
					give(programWanted(shellLine(act.Literal(1))))
				}
			}
		}
		return true
	})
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
		return unicode.IsPrint(r) && (!unicode.IsLetter(r) || unicode.Is(unicode.Latin, r) || !strings.ContainsFunc(s, func(r rune) bool { return r < unicode.MaxASCII && unicode.IsLetter(r) }))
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
	for _, file := range []bool{true, false} {
		q := &question{kind: "program"}
		if file {
			q.kind = "file"
		}
		var mine []*dataSource
		for _, d := range list {
			if d.stop != nil || (d.file != "") != file {
				continue
			}
			mine = append(mine, d)
			q.items = append(q.items, d.wanted())
		}
		if len(mine) == 0 {
			continue
		}
		q.yes = func() {
			for _, d := range mine {
				if d.stop == nil {
					ctx, stop := context.WithCancel(a.ctx)
					d.stop = stop
					go a.loop(ctx, d)
				}
			}
		}
		q.no = func() {
			msg := notAllowed
			if file {
				msg = notRead
			}
			for _, d := range mine {
				a.post(d.ptr+"_error", msg)
			}
		}
		a.want(q)
	}
}

func (a *tmlApp) link(address string) {
	name, isFile := strings.CutPrefix(address, "file:")
	show := func() { a.s.Say("Open this page in your browser: " + address) }
	if isFile {
		show = func() { a.s.Say("Open this file: " + name) }
	}
	if a.quiet {
		show()
		return
	}
	q := &question{kind: "page", items: []wanted{{key: "open " + address, text: plainly(address)}}, no: func() {}}
	if isFile {
		q.kind = "open"
		w := fileWanted(name)
		w.key = "open " + w.key
		q.items = []wanted{w}
	}
	q.yes = func() {
		at := address
		if isFile {
			at = realFile(name)
		}
		if a.open(at) != nil {
			show()
		}
	}
	a.want(q)
}

func (a *tmlApp) want(q *question) {
	if a.all && q.kind != "page" && q.kind != "open" {
		q.yes()
		return
	}
	ask := &question{kind: q.kind, no: q.no, yes: func() { a.want(q) }}
	var changed []wanted
	for _, w := range q.items {
		if !a.known.has(w.key) {
			ask.items = append(ask.items, w)
			continue
		}
		if w.now == nil {
			continue
		}
		if id, text := w.now(); id != "" && !a.known.has(w.key+"\x00"+id) {
			changed = append(changed, wanted{key: w.key + "\x00" + id, text: text})
		}
	}
	if len(ask.items) == 0 && len(changed) == 0 {
		q.yes()
		return
	}
	if len(ask.items) == 0 {
		ask.items, ask.again = changed, true
	}
	for _, o := range a.asks {
		if o.kind == ask.kind && o.items[0].key == ask.items[0].key {
			return
		}
	}
	a.asks = append(a.asks, ask)
}

func (q *question) words() (title, about, yes string) {
	n := len(q.items)
	switch {
	case q.kind == "file" && q.again:
		title, about, yes = questionStart+"read another file", "The name that you allowed is a link. It leads to this file.", "Read it"
		if n > 1 {
			title, about, yes = questionStart+"read other files", "The names that you allowed are links. They lead to these files.", "Read them"
		}
	case q.kind == "file":
		title, about, yes = questionStart+"read a file", "It shows the rows of this file.", "Read it"
		if n > 1 {
			title, about, yes = questionStart+"read "+strconv.Itoa(n)+" files", "It shows the rows of these files.", "Read them"
		}
	case q.kind == "page":
		title, about, yes = questionStart+"open a web page", "It opens in your browser. Check the address.", "Open it"
	case q.kind == "open" && q.again:
		title, about, yes = questionStart+"open another file", "The name that you allowed is a link. It leads to this file. A file can start a program.", "Open it"
	case q.kind == "open":
		title, about, yes = questionStart+"open a file", "It opens in another program. A file can also start a program. Say yes only if you know this file.", "Open it"
	case q.again:
		title, about, yes = questionStart+"run a changed program", "A file of this program is not the same as when you said yes.", "Run it"
		if n > 1 {
			title, yes = questionStart+"run "+strconv.Itoa(n)+" changed programs", "Run them"
		}
	default:
		title, about, yes = questionStart+"run a program", "A program can read and change your files. Say yes only if you trust this app.", "Run it"
		if n > 1 {
			title, yes = questionStart+"run "+strconv.Itoa(n)+" programs", "Run them"
		}
	}
	return title, about, yes
}

func (q *question) lines(w int) []string {
	var out []string
	for i, item := range q.items {
		if i > 0 {
			out = append(out, "")
		}
		for part := range strings.SplitSeq(item.text, "\n") {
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
	d.ID, d.Title, d.Text = hit.Key("tml.ask"), title, about
	d.Width = min(64, f.Buf.W-4)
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
	d.Actions = []kit.DialogButton{{Label: "Not now", Kind: kit.Secondary}}
	if q.read {
		d.Actions = append(d.Actions, kit.DialogButton{Label: yes, Kind: kit.Secondary})
	} else {
		d.Hint = "Scroll down to read it all"
		if d.Width < 24 || f.Buf.H < 12 {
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
	switch act := a.box.Update(ev); act.Kind {
	case ui.Activate:
		a.asks = a.asks[1:]
		if act.Index != 1 {
			q.no()
			break
		}
		for _, w := range q.items {
			if q.kind == "program" {
				a.known.addNow(w)
			} else {
				a.known.add(w.key)
			}
		}
		q.yes()
	case ui.Dismiss:
		a.asks = a.asks[1:]
		q.no()
	default:
		return
	}
	a.apply()
}

func step(ev ui.Event, room int) int {
	if ev.Is("pgdown", "pgup") {
		return max(room-1, 1)
	}
	return 1
}
