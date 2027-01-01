// Package locate is the list of locations of guios: the person types a
// command, guios runs it in the folder of the pane, and the file and line
// places that it prints become rows with a preview. Enter opens one in the
// editor. It is the same list as in the terminal client.
package locate

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/locate"
	"github.com/Gaurav-Gosain/tuios/internal/plural"
	"github.com/Gaurav-Gosain/tuios/pkg/fuzzy"
)

const previewMax = 2 << 20

// Row is one location.
type Row struct {
	Hit   locate.Hit
	Label string
	Text  string
	key   string
}

// Preview is the file of the chosen row, or why it does not show.
type Preview struct {
	Path, Problem string
	Lines         []string
}

// Deps is what the list acts on.
type Deps struct {
	// Dir returns the folder commands run in. why says why none can run.
	Dir func() (dir, why string)
	// Edit opens path at line in the editor.
	Edit func(path string, line int)
	// Notify shows a short message. Post runs fn on the main thread.
	Notify func(text string)
	Post   func(fn func())
}

// Panel is the list of one window.
type Panel struct {
	Open *ui.Signal[bool]
	// Asking tells that the field takes a command. Then it filters the rows.
	Asking *ui.Signal[bool]
	Query  *ui.Signal[string]
	Rows   *ui.Signal[[]Row]
	Chosen *ui.Signal[string]
	// Title is the command that ran, State how it goes.
	Title, State *ui.Signal[string]
	Preview      *ui.Signal[Preview]

	d       Deps
	dir     string
	gen     int
	cancel  context.CancelFunc
	seen    map[string]bool
	shown   []Row
	loading string
}

// New returns a closed list.
func New(d Deps) *Panel {
	return &Panel{
		Open: ui.NewSignal(false), Asking: ui.NewSignal(true), Query: ui.NewSignal(""), Chosen: ui.NewSignal(""),
		Rows:  ui.NewSignalFunc[[]Row](nil, func(_, _ []Row) bool { return false }),
		Title: ui.NewSignal(""), State: ui.NewSignal(""),
		Preview: ui.NewSignalFunc(Preview{}, func(_, _ Preview) bool { return false }), d: d,
	}
}

// Ask opens the list on its command field, from a handler.
func (p *Panel) Ask() {
	dir, why := p.d.Dir()
	if why != "" {
		p.d.Notify(why)
		return
	}
	p.reset()
	p.dir = dir
	p.Asking.Set(true)
	p.Open.Set(true)
}

// Close puts the list away and stops the command.
func (p *Panel) Close() {
	p.reset()
	p.Open.Set(false)
}

func (p *Panel) reset() {
	if p.cancel != nil {
		p.cancel()
		p.cancel = nil
	}
	p.gen++
	p.seen, p.shown, p.loading = map[string]bool{}, nil, ""
	p.Query.Set("")
	p.Title.Set("")
	p.State.Set("")
	p.Chosen.Set("")
	p.Rows.Set(nil)
	p.Preview.Set(Preview{})
}

// Run runs a command and shows the locations it prints.
func (p *Panel) Run(line string) {
	line = strings.TrimSpace(line)
	if line == "" {
		p.d.Notify("Type a command first, such as rg -n TODO.")
		return
	}
	p.reset()
	p.Asking.Set(false)
	p.Title.Set(line)
	p.State.Set("running")
	ctx, cancel := context.WithCancel(context.Background())
	p.cancel = cancel
	gen, feed := p.gen, locate.Run(ctx, line, p.dir)
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case <-feed.More():
			}
			hits, done, exit, full := feed.Take()
			p.d.Post(func() { p.take(gen, hits, done, exit, full) })
			if done {
				return
			}
		}
	}()
}

// Again runs the same command once more.
func (p *Panel) Again() {
	if !p.Asking.Peek() {
		p.Run(p.Title.Peek())
	}
}

func (p *Panel) take(gen int, hits []locate.Hit, done bool, exit string, full bool) {
	if gen != p.gen {
		return
	}
	rows := p.Rows.Peek()
	for _, h := range hits {
		k := h.Key()
		if p.seen[k] || len(rows) >= locate.MaxHits {
			continue
		}
		p.seen[k] = true
		label := h.Path + ":" + strconv.Itoa(h.Line)
		if h.Col > 0 {
			label += ":" + strconv.Itoa(h.Col)
		}
		rows = append(rows, Row{Hit: h, Label: label, Text: strings.Join(strings.Fields(h.Text), " "), key: k})
	}
	if done {
		p.cancel()
		p.cancel = nil
		switch count := plural.Count(len(rows), "location"); {
		case full:
			p.State.Set("first " + strconv.Itoa(len(rows)))
		case exit != "":
			p.State.Set(exit + ", " + count)
		default:
			p.State.Set(count)
		}
	}
	p.Rows.Set(rows)
	if p.Chosen.Peek() == "" {
		p.first()
	}
}

// Filter returns the rows that match q, best first.
func Filter(rows []Row, q string) []Row {
	q = strings.TrimSpace(q)
	if q == "" {
		return rows
	}
	var m fuzzy.Matcher
	var out []Row
	for _, h := range m.FilterIndex(q, len(rows), func(i int) string { return rows[i].Label + " " + rows[i].Text }) {
		out = append(out, rows[h.Index])
	}
	return out
}

func (p *Panel) first() {
	p.shown = Filter(p.Rows.Peek(), p.Query.Peek())
	key := ""
	if len(p.shown) > 0 {
		key = p.shown[0].key
	}
	p.choose(key)
}

func (p *Panel) at() int {
	key := p.Chosen.Peek()
	return slices.IndexFunc(p.shown, func(r Row) bool { return r.key == key })
}

// Move chooses the row d rows on.
func (p *Panel) Move(d int) {
	if n := len(p.shown); n > 0 {
		p.choose(p.shown[min(max(p.at()+d, 0), n-1)].key)
	}
}

func (p *Panel) choose(key string) {
	p.Chosen.Set(key)
	i := slices.IndexFunc(p.Rows.Peek(), func(r Row) bool { return r.key == key })
	if i < 0 {
		p.Preview.Set(Preview{})
		p.loading = ""
		return
	}
	path, _ := locate.Resolve(p.dir, p.Rows.Peek()[i].Hit.Path)
	if path == p.loading {
		return
	}
	p.loading = path
	gen := p.gen
	go func() {
		view := load(path)
		p.d.Post(func() {
			if gen == p.gen && path == p.loading {
				p.Preview.Set(view)
			}
		})
	}()
}

// Accept runs the command of the field, or opens the chosen location.
func (p *Panel) Accept() {
	if p.Asking.Peek() {
		p.Run(p.Query.Peek())
		return
	}
	i := p.at()
	if i < 0 {
		return
	}
	hit := p.shown[i].Hit
	path, found := locate.Resolve(p.dir, hit.Path)
	if !found {
		p.d.Notify("tuios can not find " + hit.Path + " on this machine.")
		return
	}
	p.Close()
	p.d.Edit(path, hit.Line)
}

func load(path string) Preview {
	out := Preview{Path: path}
	f, err := os.Open(path)
	if err != nil {
		out.Problem = "tuios can not read " + filepath.Base(path) + "."
		return out
	}
	defer func() { _ = f.Close() }()
	b, err := io.ReadAll(io.LimitReader(f, previewMax))
	switch {
	case err != nil:
		out.Problem = "tuios can not read " + filepath.Base(path) + "."
	case slices.Contains(b[:min(len(b), 8000)], 0):
		out.Problem = filepath.Base(path) + " is a binary file."
	default:
		out.Lines = strings.Split(strings.ReplaceAll(strings.ToValidUTF8(string(b), "?"), "\t", "    "), "\n")
	}
	return out
}
