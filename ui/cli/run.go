package cli

import (
	"bufio"
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"tuios.dev/loom"
	"tuios.dev/tml"
	"tuios.dev/tml/rows"
	"tuios.dev/ui"
	"tuios.dev/ui/cli/editor"
	"tuios.dev/ui/kit"
	"tuios.dev/ui/token"
)

const (
	runOutputMax = 1 << 20
	runTimeout   = time.Minute
)

func runRun(args []string, sio IO) int {
	fs := newFlags("run", "run [FLAGS] FILE",
		"Run a TML file as an app on the whole screen. FILE is a .tml file, or - for\n"+
			"standard input. A data element fills the state from a command, and a run\n"+
			"action runs a command when the person presses a button.\n\n"+
			"An app that you made with tml edit on this computer runs its programs. Each\n"+
			"other app asks you at each start, before it runs a program, reads a file or\n"+
			"opens a page. A yes counts until you close the app.\n"+
			"Use --no-commands to look at a file without running its commands. tuios tml\n"+
			"show never runs the commands of a file.\n\n"+
			"Press q or esc to quit, when the app does not use the key. A close action\n"+
			"quits and prints its value as JSON.", sio)
	noCmd := fs.Bool("no-commands", false, "show the file, but run none of its commands")
	allow := fs.Bool("allow-commands", false, "run the commands of a file you trust, without a question")
	events := fs.Bool("events", false, "print each emit action as a JSON line")
	files, code, ok := fs.parseFiles(args)
	if !ok {
		return code
	}
	if len(files) != 1 {
		fmt.Fprintf(sio.Err, "%s run: give one TML file. Run %s run --help for the flags.\n", sio.prog, sio.prog)
		return Usage
	}
	src, err := readTML(files[0], sio.In)
	if err != nil {
		fmt.Fprintf(sio.Err, "%s run: %v\n", sio.prog, err)
		return Usage
	}
	return runDoc(fs, files[0], src, *noCmd, *allow, *events, isMine(files[0], src), false)
}

// RunApp runs src as the app of the program at file, which Builder made. args
// are the words after the program name. It returns the exit status.
func RunApp(file string, src []byte, args []string, sio IO) int {
	sio.prog = filepath.Base(file)
	fs := newFlags("app", "[FLAGS]",
		"Run this app on the whole screen. Press q or esc to quit.\n\n"+
			"An app from another person asks you at each start, before it runs a program,\n"+
			"reads a file or opens a page.", sio)
	noCmd := fs.Bool("no-commands", false, "show the app, but run none of its commands")
	allow := fs.Bool("allow-commands", false, "run the commands of an app you trust, without a question")
	if code, ok := fs.parse(args); !ok {
		return code
	}
	if fs.NArg() > 0 {
		fs.Usage()
		return Usage
	}
	return runDoc(fs, file, movedFiles(whoIs(file), src), *noCmd, *allow, false, isMine(file, src), true)
}

func runDoc(fs *flags, file string, src []byte, noCmd, allow, events, mine, own bool) int {
	sio := fs.io
	limits := tml.PersonLimits()
	doc, problems, err := tml.Check(src, &tml.ValidateOptions{Limits: &limits})
	if err != nil {
		for _, p := range problems {
			if p.Line > 0 {
				fmt.Fprintf(sio.Err, "%s:%d:%d: %s\n", file, p.Line, p.Col, p.Message)
			} else {
				fmt.Fprintf(sio.Err, "%s: %s\n", file, p.Message)
			}
		}
		if len(problems) == 0 {
			fmt.Fprintf(sio.Err, "%s run: %v\n", sio.prog, err)
		}
		return Usage
	}
	host, code, ok := fs.open(0)
	if !ok {
		return code
	}
	app, err := newApp(file, doc, &limits, host.Frame.Theme, host.Wake, noCmd, allow, mine, own)
	if err != nil {
		host.Close()
		fmt.Fprintf(sio.Err, "%s run: %v\n", sio.prog, err)
		return Usage
	}
	if events {
		app.events = sio.Out
	}
	_ = host.Run(app.Draw, func(ev ui.Event) bool {
		app.Update(ev)
		return app.done
	})
	app.Close()
	host.Close()
	if app.eventErr != nil {
		fmt.Fprintln(sio.Err, "Could not write the event. Check the output file.", app.eventErr)
		return Usage
	}
	if !app.closed {
		return No
	}
	return sio.writeStatus(json.NewEncoder(sio.Out).Encode(app.value))
}

// App runs a TML file in an existing frame.
type App struct {
	*tmlApp
	cancel context.CancelFunc
}

// OpenApp uses the same limits and permissions as tml run. Wake requests an
// empty Update on the host loop when a data source has new values.
func OpenApp(file string, src []byte, theme *token.Fitted, wake func()) (*App, error) {
	limits := tml.PersonLimits()
	doc, problems, err := tml.Check(src, &tml.ValidateOptions{Limits: &limits})
	if err != nil {
		if len(problems) > 0 {
			p := problems[0]
			return nil, fmt.Errorf("Line %d. %s", p.Line, p.Message)
		}
		return nil, err
	}
	return newApp(file, doc, &limits, theme, wake, false, false, isMine(file, src), false)
}

// Close stops the data sources and any running commands.
func (a *App) Close() { a.cancel() }

// Done reports whether the app closed and the optional result of close.
func (a *App) Done() (bool, any, bool) { return a.done, a.value, a.closed }

func newApp(file string, doc *tml.Node, limits *tml.Limits, theme *token.Fitted, wake func(), noCmd, allow, mine, own bool) (*App, error) {
	s, err := loom.New(doc, &loom.Options{Palette: paletteOf(doc.ID() == loom.AppID, theme), Limits: limits, Placement: "popup"})
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	saved := &appFile{path: file}
	app := &tmlApp{s: s, doc: doc, file: whoIs(file), list: saved.list, wake: wake, quiet: noCmd, all: allow, ctx: ctx, clock: time.Now, theme: theme, open: openPage, known: map[string]bool{}}
	if mine {
		app.known = knownOf(doc)
	}
	if own {
		app.keep = func(was, name string) error { return rememberMove(app.file, was, name) }
	}
	if doc.ID() == loom.AppID {
		app.marks = &editor.Marks{Pick: true}
	}
	app.startKept(newKeeper(file, doc, s.State()))
	app.startData(doc)
	return &App{app, cancel}, nil
}

func openPage(address string) error {
	name, args := "xdg-open", []string{address}
	switch runtime.GOOS {
	case "darwin":
		name = "open"
	case "windows":
		name, args = "rundll32", []string{"url.dll,FileProtocolHandler", address}
	}
	cmd := exec.Command(name, args...)
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}

func readTML(name string, stdin io.Reader) ([]byte, error) {
	r := stdin
	if name != "-" {
		f, err := os.Open(name)
		if err != nil {
			return nil, err
		}
		defer func() { _ = f.Close() }()
		r = f
	}
	limit := int64(tml.PersonLimits().DocBytes)
	b, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err == nil && int64(len(b)) > limit {
		err = fmt.Errorf("the file is larger than %d MB", limit>>20)
	}
	return b, err
}

type tmlApp struct {
	s      *loom.Surface
	wake   func()
	quiet  bool
	all    bool
	ctx    context.Context
	clock  func() time.Time
	open   func(address string) error
	known  map[string]bool
	events io.Writer
	theme  *token.Fitted

	eventErr error

	done   bool
	closed bool
	value  any

	asks []*question
	box  kit.Dialog

	doc    *tml.Node
	file   string
	marks  *editor.Marks
	picker *editor.FilePicker
	pickAt *dataSource
	keep   func(was, name string) error
	kept   *keeper
	list   func(dir string) (editor.Folder, error)

	mu      sync.Mutex
	pending [][]tml.Op
	todo    []func()
	data    []*dataSource
}

func paletteOf(app bool, t *token.Fitted) *loom.Palette {
	if app {
		return editor.Palette(t)
	}
	return loom.ThemePalette(t, false)
}

func (a *tmlApp) Draw(f *ui.Frame) {
	if a.picker != nil {
		a.picker.Draw(f)
		return
	}
	if f.Theme != a.theme {
		a.theme = f.Theme
		a.s.SetPalette(paletteOf(a.marks != nil, f.Theme))
	}
	src := a.s.Render(f.Buf.W, f.Buf.H).Cells()
	src.TouchAll()
	src.Blit(f.Buf, 0, 0, f.Rect())
	if d, ok := a.s.NextFrame(); ok {
		f.Wake(f.Now.Add(d))
	}
	if a.marks != nil {
		a.marks.Draw(f, a.doc, a.s, a.clock())
	}
	a.drawQuestion(f)
}

func (a *tmlApp) Update(ev ui.Event) ui.Action {
	did := ui.Action{Kind: ui.Handled}
	if ev.Is("ctrl+c") {
		a.done = true
		return did
	}
	if len(a.asks) > 0 && (ev.Kind == ui.KeyEvent || ev.Kind == ui.MouseEvent || ev.Kind == ui.PasteEvent) {
		a.answer(ev)
		return did
	}
	if a.picker != nil && (ev.Kind == ui.KeyEvent || ev.Kind == ui.MouseEvent || ev.Kind == ui.PasteEvent) {
		a.picker.Update(ev)
		if name, done := a.picker.Done(); done {
			a.picker = nil
			a.moved(name)
		}
		return did
	}
	if m := ev.Mouse; ev.Kind == ui.MouseEvent && a.marks != nil && m.Action == ui.Press && m.Button == ui.Left {
		if what, key := a.marks.At(m.X, m.Y); what != "" {
			a.repair(what, "/"+key)
			return did
		}
	}
	var res loom.Result
	var err error
	switch ev.Kind {
	case ui.KeyEvent:
		res, err = a.s.Key(ev.Key)
		if err == nil && ev.Is("q", "esc") && len(res.Changed) == 0 && !res.View && len(res.Effects) == 0 {
			a.done = true
			return did
		}
	case ui.PasteEvent:
		res, err = a.s.Paste(ev.Text)
	case ui.MouseEvent:
		m := ev.Mouse
		if m.Action == 0 || m.Button > ui.WheelDown {
			return ui.Action{}
		}
		res, err = a.s.Mouse(loom.Mouse{X: m.X, Y: m.Y, Button: loom.MouseButton(m.Button), Action: loom.MouseAction(m.Action - 1)})
	default:
		a.apply()
		return did
	}
	if err != nil {
		if a.marks != nil {
			a.s.Say("This does not fit in your app. Remove something, then try again.")
		}
		return did
	}
	if len(res.Changed) > 0 {
		a.saveKept()
	}
	for _, e := range res.Effects {
		switch e.Action {
		case "close":
			a.value, a.closed, a.done = e.Value, e.HasValue, true
			return did
		case "emit":
			if a.events != nil {
				if err := json.NewEncoder(a.events).Encode(map[string]any{"event": e.Name, "value": e.Value}); err != nil {
					a.eventErr = err
					a.done = true
					return did
				}
			}
		case "run":
			if !a.quiet {
				a.run(e.Name, e.Value, askedBy(a.s.Document(), e.Source))
			}
		case "refresh":
			a.refresh(e.Name)
		case "link":
			a.link(e.Name, askedBy(a.s.Document(), e.Source))
		case "open":
			a.link("file:"+e.Name, askedBy(a.s.Document(), e.Source))
		}
	}
	return did
}

type dataSource struct {
	ptr, cmd, format string
	file             string
	app              bool
	stop             func()
	fields           []sourceField
	every            time.Duration
	again            chan struct{}
}

func (a *tmlApp) startData(doc *tml.Node) {
	if a.quiet {
		return
	}
	var fields map[string][]sourceField
	if doc.ID() == loom.AppID {
		fields = sourceFields(doc)
	}
	doc.Walk(func(n *tml.Node, _ string) bool {
		if n.Type != "data" {
			return true
		}
		ptr, err := tml.PathPointer(n.AttrString("bind"))
		if err != nil {
			return true
		}
		d := &dataSource{ptr: ptr, cmd: n.AttrString("cmd"), format: n.AttrString("format"), again: make(chan struct{}, 1)}
		d.app = doc.ID() == loom.AppID
		if d.app && d.format == "csv" {
			d.fields = fields[n.AttrString("bind")]
		}
		if every := n.AttrString("every"); every != "" {
			d.every, _ = time.ParseDuration(every)
		}
		d.file = n.AttrString("file")
		a.data = append(a.data, d)
		return true
	})
	a.wantData(a.data)
}

func (a *tmlApp) loop(ctx context.Context, d *dataSource, real string) {
	for {
		if !a.all && d.file != "" && realFile(d.file) != real {
			a.do(func() {
				if d.stop != nil {
					d.stop()
				}
				d.stop = nil
				a.wantData([]*dataSource{d})
			})
			return
		}
		var out []byte
		var err error
		if d.file != "" {
			out, err = readRows(real)
		} else {
			out, err = runCommand(ctx, shellLine(d.cmd), true)
		}
		if ctx.Err() != nil {
			return
		}
		if err != nil && d.file != "" {
			a.post(d.ptr+"_error", err.Error())
		} else if err != nil {
			a.post(d.ptr+"_error", commandError(err, out))
		} else {
			a.receive(d, out, time.Now())
		}
		var tick <-chan time.Time
		var t *time.Timer
		if d.every > 0 {
			t = time.NewTimer(d.every)
			tick = t.C
		}
		select {
		case <-ctx.Done():
			if t != nil {
				t.Stop()
			}
			return
		case <-tick:
		case <-d.again:
			if t != nil {
				t.Stop()
			}
		}
	}
}

type sourceField struct {
	key, label string
	numeric    bool
}

func sourceFields(doc *tml.Node) map[string][]sourceField {
	fields := map[string][]sourceField{}
	doc.Walk(func(n *tml.Node, _ string) bool {
		if n.Type == "table" {
			bind := n.AttrString("rows")
			for _, c := range n.Children {
				fields[bind] = append(fields[bind], sourceField{key: c.AttrString("field")})
			}
		}
		bind := n.AttrString("data")
		if !strings.HasPrefix(bind, "state.") {
			return true
		}
		label := n.AttrString("x")
		if n.Type == "pie" {
			label = n.AttrString("label")
		}
		if label != "" {
			fields[bind] = append(fields[bind], sourceField{key: label})
		}
		for _, k := range []string{"y", "v"} {
			for key := range strings.SplitSeq(n.AttrString(k), ",") {
				if key = strings.TrimSpace(key); key != "" {
					fields[bind] = append(fields[bind], sourceField{key: key, label: label, numeric: k == "v" || n.Type != "heatmap"})
				}
			}
		}
		return true
	})
	return fields
}

func (d *dataSource) decode(out []byte) (any, error) {
	if !d.app || d.format != "csv" {
		return readOutput(out, d.format)
	}
	table, err := rows.Parse(string(out))
	if err != nil {
		return nil, err
	}
	data := table.Data()
	first := data[0].(map[string]any)
	for _, field := range d.fields {
		if _, ok := first[field.key]; !ok {
			return nil, fmt.Errorf("the table has no %s column. Check the file", field.key)
		}
		if field.numeric {
			r := rows.Calculate(data, field.label, field.key, "sum")
			if len(r.Issues) > 0 {
				issue := r.Issues[0]
				return nil, fmt.Errorf("%s has %q in %s. %s", issue.Name, issue.Value, field.key, issue.Reason)
			}
		}
	}
	return data, nil
}

func (a *tmlApp) receive(d *dataSource, out []byte, now time.Time) {
	v, err := d.decode(out)
	if err != nil {
		a.post(d.ptr+"_error", err.Error())
		return
	}
	raw, err := json.Marshal(v)
	if err != nil {
		a.post(d.ptr+"_error", "Cannot read the result. Check the source.")
		return
	}
	ops := []tml.Op{{Op: "add", Path: d.ptr, Value: raw}}
	if d.app {
		stamp, _ := json.Marshal(now.Format("15:04"))
		ops = append(ops, tml.Op{Op: "add", Path: d.ptr + "_time", Value: stamp},
			tml.Op{Op: "add", Path: d.ptr + "_at", Value: json.RawMessage(strconv.FormatInt(now.Unix(), 10))})
	}
	a.enqueue(append(ops, tml.Op{Op: "add", Path: d.ptr + "_error", Value: json.RawMessage(`""`)}))
}

func (a *tmlApp) refresh(path string) {
	ptr, err := tml.PathPointer(path)
	if err != nil {
		return
	}
	for _, d := range a.data {
		if d.ptr == ptr {
			a.again(d)
		}
	}
}

func (a *tmlApp) again(d *dataSource) {
	if d.stop == nil {
		a.wantData([]*dataSource{d})
		return
	}
	select {
	case d.again <- struct{}{}:
	default:
	}
}

func argvOf(cmd any) (argv []string) {
	switch c := cmd.(type) {
	case string:
		argv = shellLine(c)
	case []any:
		for _, x := range c {
			if s, ok := x.(string); ok {
				argv = append(argv, s)
			} else {
				b, _ := json.Marshal(x)
				argv = append(argv, string(b))
			}
		}
	}
	return argv
}

func (a *tmlApp) run(path string, cmd any, by string) {
	ptr, err := tml.PathPointer(path)
	if err != nil {
		return
	}
	argv := argvOf(cmd)
	if len(argv) == 0 {
		return
	}
	a.want(&question{kind: "program", by: by + " runs this program.", wanted: programWanted(argv), yes: func() { go a.start(ptr, argv) }, no: func() {
		a.post(ptr+"_error", notAllowed)
	}})
}

func (a *tmlApp) start(ptr string, argv []string) {
	a.post(ptr+"_running", true)
	out, err := runCommand(a.ctx, argv, false)
	if a.ctx.Err() != nil {
		return
	}
	a.finishRun(ptr, out, err)
}

func (a *tmlApp) finishRun(ptr string, out []byte, err error) {
	msg := ""
	if err != nil {
		msg = commandError(err, nil)
	}
	value, _ := json.Marshal(strings.TrimRight(string(out), "\n"))
	issue, _ := json.Marshal(msg)
	a.enqueue([]tml.Op{
		{Op: "add", Path: ptr, Value: value},
		{Op: "add", Path: ptr + "_error", Value: issue},
	})
	a.post(ptr+"_running", false)
}

func (a *tmlApp) startKept(k *keeper) {
	if k == nil {
		return
	}
	a.kept = k
	for key, v := range k.start() {
		a.post("/"+key, v)
	}
	a.apply()
}

func (a *tmlApp) saveKept() {
	if a.kept == nil {
		return
	}
	news, err := a.kept.save(a.s.State())
	if err == errFileBusy {
		a.s.Say("Another save blocked your change. Change the value again to save it.")
		return
	}
	if err != nil {
		a.s.Say("Your last change is not saved. Check the disk space and file permissions.")
		return
	}
	for key, v := range news {
		a.post("/"+key, v)
	}
}

func (a *tmlApp) post(ptr string, v any) {
	raw, err := json.Marshal(v)
	if err != nil {
		return
	}
	a.enqueue([]tml.Op{{Op: "add", Path: ptr, Value: raw}})
}

func (a *tmlApp) enqueue(ops []tml.Op) {
	a.mu.Lock()
	a.pending = append(a.pending, ops)
	a.mu.Unlock()
	a.wake()
}

func (a *tmlApp) do(what func()) {
	a.mu.Lock()
	a.todo = append(a.todo, what)
	a.mu.Unlock()
	a.wake()
}

func (a *tmlApp) apply() {
	a.mu.Lock()
	ops, todo := a.pending, a.todo
	a.pending, a.todo = nil, nil
	a.mu.Unlock()
	for _, what := range todo {
		what()
	}
	for _, batch := range ops {
		if err := a.s.Patch(batch); err != nil && len(batch) > 1 {
			issue := batch[len(batch)-1]
			issue.Value, _ = json.Marshal(err.Error())
			_ = a.s.Patch([]tml.Op{issue})
		}
	}
}

func runCommand(ctx context.Context, argv []string, whole bool) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, runTimeout)
	defer cancel()
	c := exec.CommandContext(ctx, argv[0], argv[1:]...)
	out := &tail{}
	c.Stdout, c.Stderr = out, out
	var diagnostics tail
	if whole {
		c.Stderr = &diagnostics
	}
	err := c.Run()
	if whole {
		if err != nil && len(diagnostics.Bytes()) > 0 {
			return diagnostics.Bytes(), err
		}
		if err == nil && out.truncated {
			return nil, fmt.Errorf("the command returned more than %d bytes. Make its output smaller", spinKeep)
		}
	}
	return out.Bytes(), err
}

func commandError(err error, out []byte) string {
	msg := err.Error()
	if last := lastLine(out); last != "" {
		msg += ": " + last
	}
	return msg
}

func lastLine(b []byte) string {
	b = bytes.TrimRight(b, "\n")
	if i := bytes.LastIndexByte(b, '\n'); i >= 0 {
		b = b[i+1:]
	}
	return string(b)
}

func readOutput(out []byte, format string) (any, error) {
	switch format {
	case "json":
		var v any
		if err := json.Unmarshal(out, &v); err != nil {
			return nil, fmt.Errorf("the output is not JSON: %w", err)
		}
		return v, nil
	case "lines":
		lines := []any{}
		sc := bufio.NewScanner(bytes.NewReader(out))
		sc.Buffer(make([]byte, 64*1024), runOutputMax)
		for sc.Scan() {
			if l := strings.TrimRight(sc.Text(), "\r"); l != "" {
				lines = append(lines, l)
			}
		}
		if err := sc.Err(); err != nil {
			return nil, fmt.Errorf("cannot read the output lines: %w", err)
		}
		return lines, nil
	case "csv":
		r := csv.NewReader(bytes.NewReader(out))
		r.FieldsPerRecord = -1
		recs, err := r.ReadAll()
		if err != nil {
			return nil, fmt.Errorf("the output is not CSV: %w", err)
		}
		rows := []any{}
		if len(recs) == 0 {
			return rows, nil
		}
		head := recs[0]
		for _, rec := range recs[1:] {
			row := map[string]any{}
			for j, h := range head {
				if j >= len(rec) {
					break
				}
				if f, err := strconv.ParseFloat(strings.TrimSpace(rec[j]), 64); err == nil {
					row[h] = f
				} else {
					row[h] = rec[j]
				}
			}
			rows = append(rows, row)
		}
		return rows, nil
	}
	return strings.TrimRight(string(out), "\n"), nil
}
