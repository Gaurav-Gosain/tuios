package cli

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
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

type wanted struct{ key, text string }

type question struct {
	kind    string
	items   []wanted
	yes, no func()

	shown time.Time
	top   int
	room  int
	rows  int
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

func allowCommand(file, cmd string) {
	who := whoIs(file)
	if who == "" {
		return
	}
	readAnswers(answersFile(), who).add(commandKey([]string{"sh", "-c", cmd}))
}

func shareAnswers(from, to string, src []byte) {
	doc, _, err := tml.Check(src, nil)
	if err != nil || whoIs(from) == "" {
		return
	}
	was, now := readAnswers(answersFile(), whoIs(from)), readAnswers(answersFile(), whoIs(to))
	give := func(cmd string) {
		if key := commandKey([]string{"sh", "-c", cmd}); was.has(key) {
			now.add(key)
		}
	}
	doc.Walk(func(n *tml.Node, _ string) bool {
		if n.Type == "data" {
			give(n.AttrString("cmd"))
		}
		for _, a := range n.Attrs {
			if !strings.HasPrefix(a.Name, "on-") {
				continue
			}
			acts, _ := tml.ParseActions(a.Value.Text())
			for _, act := range acts {
				if act.Name == "run" {
					give(act.Literal(1))
				}
			}
		}
		return true
	})
}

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
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == '\n':
			b.WriteRune(r)
		case r == unicode.ReplacementChar || !unicode.IsPrint(r):
			b.WriteString(strings.Trim(strconv.QuoteRuneToASCII(r), "'"))
		default:
			b.WriteRune(r)
		}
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
			text := d.cmd
			if file {
				text = d.file
			}
			mine = append(mine, d)
			q.items = append(q.items, wanted{key: commandKey([]string{"sh", "-c", d.cmd}), text: text})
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
	show := func() { a.s.Say("Open this page in your browser: " + address) }
	if a.quiet {
		show()
		return
	}
	a.want(&question{kind: "page", items: []wanted{{key: "open " + address, text: strings.Trim(strconv.QuoteToASCII(address), "\"")}}, yes: func() {
		if a.open(address) != nil {
			show()
		}
	}, no: func() {}})
}

func (a *tmlApp) want(q *question) {
	ok := a.all && q.kind != "page"
	if !ok {
		ok = true
		for _, w := range q.items {
			ok = ok && a.known.has(w.key)
		}
	}
	if ok {
		q.yes()
		return
	}
	for _, o := range a.asks {
		if o.kind == q.kind && o.items[0] == q.items[0] {
			return
		}
	}
	a.asks = append(a.asks, q)
}

func (q *question) words() (title, about, yes string) {
	switch q.kind {
	case "file":
		title, about, yes = questionStart+"read a file", "It shows the rows of this file.", "Read it"
		if len(q.items) > 1 {
			title, about, yes = questionStart+"read "+strconv.Itoa(len(q.items))+" files", "It shows the rows of these files.", "Read them"
		}
	case "page":
		title, about, yes = questionStart+"open a web page", "It opens in your browser. Check the address.", "Open it"
	default:
		title, about, yes = questionStart+"run a program", "A program can read and change your files. Say yes only if you trust this app.", "Run it"
		if len(q.items) > 1 {
			title, yes = questionStart+"run "+strconv.Itoa(len(q.items))+" programs", "Run them"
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
		for part := range strings.SplitSeq(plainly(item.text), "\n") {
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
	d.Width = min(64, max(f.Buf.W-4, 24))
	lines := q.lines(d.Width - 8)
	q.rows = len(lines)
	q.room = min(len(lines), max(f.Buf.H-13, 1))
	q.top = max(min(q.top, q.rows-q.room), 0)
	q.read = q.read || q.top+q.room >= q.rows
	d.BodyH = q.room
	d.Body = func(f *ui.Frame, r cell.Rect) {
		st := f.Style(ui.TextStrong, 0)
		for i := range q.room {
			f.TextCut(r.X+2, r.Y+i, lines[q.top+i], st, r.W-2)
			f.Set(r.X, r.Y+i, '▎', f.Style(ui.TextFaint, 0))
		}
	}
	d.Hint = ""
	d.Actions = []kit.DialogButton{{Label: "Not now", Kind: kit.Secondary}}
	if q.read {
		d.Actions = append(d.Actions, kit.DialogButton{Label: yes, Kind: kit.Secondary})
	} else {
		d.Hint = "Scroll down to read it all"
	}
	if first {
		d.Focus = 0
		d.Open(f.Now)
	}
	d.Focus = min(d.Focus, len(d.Actions)-1)
	d.Actions[d.Focus].Kind = kit.Primary
	d.Draw(f, f.Rect())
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
			a.known.add(w.key)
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
