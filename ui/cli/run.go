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
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"tuios.dev/loom"
	"tuios.dev/tml"
	"tuios.dev/tml/rows"
	"tuios.dev/ui"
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
			"The file runs its commands as a shell script does. Run only files you trust.\n"+
			"Use --no-commands to look at a file without running its commands. tuios tml\n"+
			"show never runs the commands of a file.\n\n"+
			"Press q or esc to quit, when the app does not use the key. A close action\n"+
			"quits and prints its value as JSON.", sio)
	noCmd := fs.Bool("no-commands", false, "show the file, but run none of its commands")
	events := fs.Bool("events", false, "print each emit action as a JSON line")
	if code, ok := fs.parse(args); !ok {
		return code
	}
	if fs.NArg() != 1 {
		fmt.Fprintf(sio.Err, "%s run: give one TML file. Run %s run --help for the flags.\n", sio.prog, sio.prog)
		return Usage
	}
	src, err := readTML(fs.Arg(0), sio.In)
	if err != nil {
		fmt.Fprintf(sio.Err, "%s run: %v\n", sio.prog, err)
		return Usage
	}
	limits := tml.PersonLimits()
	doc, problems, err := tml.Check(src, &tml.ValidateOptions{Limits: &limits})
	if err != nil {
		for _, p := range problems {
			if p.Line > 0 {
				fmt.Fprintf(sio.Err, "%s:%d:%d: %s\n", fs.Arg(0), p.Line, p.Col, p.Message)
			} else {
				fmt.Fprintf(sio.Err, "%s: %s\n", fs.Arg(0), p.Message)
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
	s, err := loom.New(doc, &loom.Options{Palette: loom.ThemePalette(host.Frame.Theme, false), Limits: &limits, Placement: "popup"})
	if err != nil {
		host.Close()
		fmt.Fprintf(sio.Err, "%s run: %v\n", sio.prog, err)
		return Usage
	}
	app := &tmlApp{s: s, wake: host.Wake, quiet: *noCmd}
	ctx, cancel := context.WithCancel(context.Background())
	if !*noCmd {
		app.startData(ctx, doc)
	}
	var value any
	closed := false
	theme := host.Frame.Theme
	_ = host.Run(func(f *ui.Frame) {
		if f.Theme != theme {
			theme = f.Theme
			s.SetPalette(loom.ThemePalette(theme, false))
		}
		src := s.Render(f.Buf.W, f.Buf.H).Cells()
		src.TouchAll()
		src.Blit(f.Buf, 0, 0, f.Rect())
		if d, ok := s.NextFrame(); ok {
			f.Wake(f.Now.Add(d))
		}
	}, func(ev ui.Event) bool {
		var res loom.Result
		var err error
		switch ev.Kind {
		case ui.KeyEvent:
			if ev.Is("ctrl+c") {
				return true
			}
			res, err = s.Key(ev.Key)
			if err == nil && ev.Is("q", "esc") && len(res.Changed) == 0 && !res.View && len(res.Effects) == 0 {
				return true
			}
		case ui.PasteEvent:
			res, err = s.Paste(ev.Text)
		case ui.MouseEvent:
			m := ev.Mouse
			if m.Action == 0 || m.Button > ui.WheelDown {
				return false
			}
			res, err = s.Mouse(loom.Mouse{X: m.X, Y: m.Y, Button: loom.MouseButton(m.Button), Action: loom.MouseAction(m.Action - 1)})
		default:
			app.apply()
			return false
		}
		if err != nil {
			return false
		}
		for _, e := range res.Effects {
			switch e.Action {
			case "close":
				value, closed = e.Value, e.HasValue
				return true
			case "emit":
				if *events {
					line, _ := json.Marshal(map[string]any{"event": e.Name, "value": e.Value})
					fmt.Fprintf(sio.Out, "%s\n", line)
				}
			case "run":
				if !*noCmd {
					go app.run(ctx, e.Name, e.Value)
				}
			case "refresh":
				app.refresh(e.Name)
			case "link":
				if *noCmd || openPage(e.Name) != nil {
					s.Say("Open this page in your browser: " + e.Name)
				}
			}
		}
		return false
	})
	cancel()
	host.Close()
	if !closed {
		return No
	}
	out, _ := json.Marshal(value)
	fmt.Fprintf(sio.Out, "%s\n", out)
	return OK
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
		err = fmt.Errorf("the file is larger than %d bytes", limit)
	}
	return b, err
}

type tmlApp struct {
	s     *loom.Surface
	wake  func()
	quiet bool

	mu      sync.Mutex
	pending [][]tml.Op
	data    []*dataSource
}

type dataSource struct {
	ptr, cmd, format string
	app              bool
	fields           []sourceField
	every            time.Duration
	again            chan struct{}
}

func (a *tmlApp) startData(ctx context.Context, doc *tml.Node) {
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
		a.data = append(a.data, d)
		go a.loop(ctx, d)
		return true
	})
}

func (a *tmlApp) loop(ctx context.Context, d *dataSource) {
	for {
		out, err := runCommand(ctx, []string{"sh", "-c", d.cmd}, d.app)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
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

// Commit a reading and its time in one patch. An invalid or oversized
// result must never make an earlier reading look current.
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
		ops = append(ops, tml.Op{Op: "add", Path: d.ptr + "_time", Value: stamp})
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
			select {
			case d.again <- struct{}{}:
			default:
			}
		}
	}
}

func (a *tmlApp) run(ctx context.Context, path string, cmd any) {
	ptr, err := tml.PathPointer(path)
	if err != nil {
		return
	}
	var argv []string
	switch c := cmd.(type) {
	case string:
		argv = []string{"sh", "-c", c}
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
	if len(argv) == 0 {
		return
	}
	a.post(ptr+"_running", true)
	out, err := runCommand(ctx, argv, false)
	if ctx.Err() != nil {
		return
	}
	a.post(ptr, strings.TrimRight(string(out), "\n"))
	if err != nil {
		a.post(ptr+"_error", commandError(err, nil))
	} else {
		a.post(ptr+"_error", "")
	}
	a.post(ptr+"_running", false)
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

func (a *tmlApp) apply() {
	a.mu.Lock()
	ops := a.pending
	a.pending = nil
	a.mu.Unlock()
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
	err := c.Run()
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
