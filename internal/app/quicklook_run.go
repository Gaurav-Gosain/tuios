package app

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/composer"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/previewspec"
	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/charmbracelet/x/ansi"
)

const quickLookViewRun = "run:"

const quickLookRunKeep = 8

type quickLookRun struct {
	target      quickLookTarget
	name        string
	output      string
	lines       []string
	img         *composer.Image
	note        string
	warn        bool
	cut         bool
	w, h, line  int
	sized       bool
	mtime, size int64
}

type quickLookRunMsg struct {
	gen   int
	names []string
	named bool
	run   *quickLookRun
}

func quickLookRunName(v string) string {
	name, _ := strings.CutPrefix(v, quickLookViewRun)
	if name == v {
		return ""
	}
	return name
}

func (ql *quickLookState) quickLookRunNames() []string {
	if r := ql.res; r != nil && r.target == ql.target {
		return r.previewers
	}
	return nil
}

func (ql *quickLookState) quickLookRunEnd() {
	if ql.runCancel != nil {
		ql.runCancel()
		ql.runCancel = nil
	}
	ql.runOut = false
	ql.runGen++
}

func (m *OS) quickLookRunSize() (w, h int) {
	innerW, bodyH := m.quickLookSize()
	return max(innerW-3, 1), max(bodyH-3, 1)
}

func (m *OS) quickLookRunRead() tea.Cmd {
	ql := &m.quickLook
	r := ql.res
	if !ql.open || ql.runOut || r == nil || r.target != ql.target || m.previewResizing() {
		return nil
	}
	t := ql.target
	name := quickLookRunName(ql.view)
	probe := name == "" && t.dir && !m.quickLookHere(t) && !ql.runProbed && r.kind == "dir"
	if name == "" && !probe {
		return nil
	}
	line := 1
	if quickLookText(r) && r.firstLine > 0 {
		line = r.firstLine + ql.scroll
	}
	w, h := m.quickLookRunSize()
	if run := ql.run; !probe && run != nil && run.target == t && run.name == name && run.line == line && (!run.sized || run.w == w && run.h == h) {
		return nil
	}
	if !probe {
		ql.run = nil
		for _, kept := range ql.runKept {
			if kept.target == t && kept.name == name && kept.line == line && kept.mtime == r.mtime && kept.size == r.size && (!kept.sized || kept.w == w && kept.h == h) {
				ql.run = kept
				return nil
			}
		}
	}
	ql.runProbed = ql.runProbed || probe
	size := previewspec.Size{Width: w, Height: h, Line: line}
	ql.runGen++
	gen := ql.runGen
	ql.runOut = true
	ascii := chromekit.UseASCII()
	ctx, cancel := context.WithCancel(context.Background())
	ql.runCancel = cancel
	call := m.verbOnHostCallerFor(ctx.Done(), previewspec.TimeoutMax+transferCallTimeout)
	here := m.quickLookHere(t)
	mtime, fsize := r.mtime, r.size
	return func() tea.Msg {
		defer cancel()
		var reply session.PreviewRunReply
		var err error
		if here {
			reply, err = session.PreviewRunHere(ctx, t.path, name, size)
		} else {
			var raw json.RawMessage
			if raw, err = call(t.host, "file-preview-run", map[string]any{"path": t.path, "name": name, "width": size.Width, "height": size.Height, "line": size.Line}); err == nil {
				err = jsonx.Unmarshal(raw, &reply)
			}
		}
		msg := quickLookRunReply(t, name, gen, reply, err, ascii)
		if run := msg.run; run != nil {
			run.w, run.h, run.line, run.mtime, run.size = w, h, line, mtime, fsize
		}
		return msg
	}
}

func (m *OS) quickLookHere(t quickLookTarget) bool {
	return t.host == "" && m.DaemonClient == nil
}

func quickLookRunReply(t quickLookTarget, name string, gen int, reply session.PreviewRunReply, err error, ascii bool) quickLookRunMsg {
	msg := quickLookRunMsg{gen: gen}
	if err != nil {
		msg.run = &quickLookRun{target: t, name: name, note: quickLookErrorText(t, err), warn: true}
		return msg
	}
	msg.names, msg.named = reply.Previewers, true
	switch {
	case reply.Run != nil:
		msg.run = quickLookRunFrom(t, reply.Run, ascii)
		msg.run.sized = reply.Run.Sized
	case name != "":
		msg.run = &quickLookRun{target: t, name: name, note: name + " is not set up on this machine.", warn: true}
	}
	return msg
}

func quickLookRunFrom(t quickLookTarget, run *session.PreviewRun, ascii bool) *quickLookRun {
	out := &quickLookRun{target: t, name: run.Name, output: run.Output, cut: run.Cut}
	switch {
	case run.Missing:
		out.note, out.warn = "The program of "+run.Name+" is not on this machine.", true
	case run.TimedOut:
		out.note, out.warn = run.Name+" did not finish in time.", true
	case run.Exit != 0:
		out.note, out.warn = run.Name+" stopped with exit code "+strconv.Itoa(run.Exit)+".", true
		if run.Stderr != "" {
			out.lines = strings.Split(run.Stderr, "\n")
		}
	case run.Cut && run.Output == previewspec.OutputImage:
		out.note, out.warn = "The picture that "+run.Name+" made is too large.", true
	case len(run.Data) == 0:
		out.note = run.Name + " printed nothing."
	case run.Output == previewspec.OutputImage:
		if img, err := composer.NewImage(run.Data); err == nil && img.Width > 0 && img.Height > 0 {
			img.Name = t.name
			out.img = img
		} else {
			out.note, out.warn = "tuios cannot read the picture that "+run.Name+" made.", true
		}
	case run.Output == previewspec.OutputText:
		out.lines, _, _ = quickLookLines("", string(run.Data), ascii)
	default:
		out.lines = strings.Split(strings.TrimRight(quickLookSGROnly(string(run.Data)), "\n"), "\n")
	}
	return out
}

func (m *OS) applyQuickLookRun(msg quickLookRunMsg) {
	ql := &m.quickLook
	if msg.gen != ql.runGen {
		return
	}
	ql.runOut, ql.runCancel = false, nil
	r := ql.res
	if msg.named && r != nil && r.target == ql.target {
		r.previewers = msg.names
		if ql.view == "" && len(msg.names) > 0 {
			ql.quickLookSetView(quickLookViewRun + msg.names[0])
		}
	}
	run := msg.run
	if run == nil {
		return
	}
	if run.name == "" {
		run.name = quickLookRunName(ql.view)
	}
	ql.run = run
	if run.target.host == "" && !run.target.dir && !run.warn {
		kept := ql.runKept[:0]
		for _, k := range ql.runKept {
			if k.target != run.target || k.name != run.name {
				kept = append(kept, k)
			}
		}
		ql.runKept = append(kept[max(len(kept)+1-quickLookRunKeep, 0):], run)
	}
}

func (ql *quickLookState) quickLookRunShown() *quickLookRun {
	name := quickLookRunName(ql.view)
	if run := ql.run; name != "" && run != nil && run.target == ql.target && run.name == name {
		return run
	}
	return nil
}

func (m *OS) quickLookDrawRun(c *ckCanvas, pal *chromekit.Palette, top, rows, w int) {
	ql := &m.quickLook
	run := ql.quickLookRunShown()
	if run == nil {
		c.text(1, top, w-1, ckSeg{t: "Running " + quickLookRunName(ql.view) + chromekit.Ellipsis(), fg: pal.FgMute})
		return
	}
	y := top
	if run.note != "" {
		ink := pal.FgDim
		if run.warn {
			ink = pal.Warn
		}
		c.text(1, y, w-1, ckSeg{t: run.note, fg: ink})
		y, rows = y+2, max(rows-2, 0)
	}
	if run.cut {
		rows = max(rows-1, 0)
		c.text(1, top+rows+(y-top), w-1, ckSeg{t: "The output is too long. This is the start of it.", fg: pal.FgMute})
	}
	ql.viewScroll = max(min(ql.viewScroll, len(run.lines)-rows), 0)
	for i := 0; i < rows && ql.viewScroll+i < len(run.lines); i++ {
		line := run.lines[ql.viewScroll+i]
		if run.output == previewspec.OutputANSI && run.note == "" {
			c.draw(1, y+i, w-2, line)
			continue
		}
		c.text(1, y+i, w-1, ckSeg{t: line, fg: pal.Fg})
	}
}

func (ql *quickLookState) quickLookRunPictureRes() *quickLookResult {
	run := ql.quickLookRunShown()
	if run == nil || run.img == nil {
		return nil
	}
	return &quickLookResult{target: run.target, kind: "image", img: run.img, width: run.img.Width, height: run.img.Height}
}

func quickLookSGROnly(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	var state byte
	for len(s) > 0 {
		seq, width, n, next := ansi.DecodeSequence(s, state, nil)
		r, _ := utf8.DecodeRuneInString(seq)
		switch {
		case width > 0 || r >= 0x300 || seq == "\n" || ansi.HasCsiPrefix(seq) && strings.HasSuffix(seq, "m"):
			b.WriteString(seq)
		case seq == "\t":
			b.WriteString("    ")
		}
		state, s = next, s[n:]
	}
	return b.String()
}
