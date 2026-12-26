// Command fakeagy is a stand-in for Antigravity's CLI, built as bin/agy. It
// draws the screens measured on 1.6.2: the prompt box at rest, the box with
// text in it, a turn, a permission dialog, and a background job under the box.
// As the real one does, it reports working for as long as a job runs.
//
// It reads its keys from the pane, as the real one does, and turns bracketed
// paste on. Each prompt it takes is one JSON string in got-PANE beside its bin
// folder, each key a dialog takes is "KEY x", and its arguments are in
// args-PANE. The prompt /ask shows a dialog, /trap opens a
// question under the next paste, in a drawing that no rule knows, "/job COMMAND" starts a job, /job
// ends it, and /long is a turn of six seconds.
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"golang.org/x/term"
)

const (
	pasteOpen  = "\x1b[200~"
	pasteClose = "\x1b[201~"
)

type agent struct {
	dir, pane string
	last      string
	draft     string
	busy      bool
	asks      int
	dialog    bool
	trap      bool
	question  bool
	job       string
}

func (a *agent) note(name string, v any) {
	f, err := os.OpenFile(filepath.Join(a.dir, name+"-"+a.pane), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	b, _ := json.Marshal(v)
	fmt.Fprintf(f, "%s\n", b)
}

func (a *agent) draw() {
	w, _, err := term.GetSize(int(os.Stdout.Fd()))
	if err != nil || w <= 0 {
		w = 80
	}
	var b strings.Builder
	b.WriteString("\x1b[2J\x1b[H")
	line := func(s string) { b.WriteString(s + "\r\n") }
	if a.dialog {
		line("Command")
		line(strings.Repeat("─", w-1))
		line("")
		line("Requesting permission for:")
		line(fmt.Sprintf("   git push origin work-%d", a.asks))
		line("")
		line("Run this command?")
		line("> 1. Yes, run command")
		line("  2. Yes, and always allow in this conversation for commands that start with 'git push'")
		line("  3. No, cancel")
		line("")
		line("  ↑/↓ Navigate · tab Amend · ctrl+g edit/expand command")
		b.WriteString("esc to cancel")
		fmt.Print(b.String())
		return
	}
	if a.question {
		line("> " + strings.ReplaceAll(a.draft, "\n", "\r\n  "))
		line("")
		b.WriteString("Remove the work folder? [y/N]")
		fmt.Print(b.String())
		return
	}
	if a.last != "" {
		line("> " + strings.ReplaceAll(a.last, "\n", "\r\n  "))
	}
	hint, model := "? for shortcuts", ""
	if a.job != "" {
		model = "auto · Gemini Neon · high · 1 task(s) · /tasks"
	}
	if a.busy {
		line("⢿ Generating...")
		hint = "esc to cancel"
	} else if a.draft != "" {
		hint = ""
	}
	line(strings.Repeat("─", w-1))
	line("> " + strings.ReplaceAll(a.draft, "\n", "\r\n  "))
	line(strings.Repeat("─", w-1))
	if a.job != "" {
		job, room := []rune(a.job), max(w-26, 8)
		if len(job) > room {
			job = append(job[:room-3], []rune("...")...)
		}
		line("  ● [21:34:10] " + string(job) + " running")
		line(strings.Repeat("─", w-1))
	}
	for _, cut := range []string{" · 1 task(s) · /tasks", "auto · Gemini Neon · high"} {
		if len([]rune(hint+model)) < w-2 {
			break
		}
		model = strings.TrimSuffix(model, cut)
	}
	gap := max(w-1-len([]rune(hint))-len([]rune(model)), 1)
	b.WriteString(strings.TrimRight(hint+strings.Repeat(" ", gap)+model, " "))
	fmt.Print(b.String())
}

func (a *agent) setJob(job string) {
	a.job = job
	state := "done"
	if job != "" {
		state = "working"
	}
	fmt.Print("\x1b]7501;state=" + state + ":app=antigravity\x1b\\")
}

func (a *agent) submit() {
	text := a.draft
	a.draft = ""
	turn := 700 * time.Millisecond
	job, isJob := strings.CutPrefix(text, "/job")
	switch {
	case text == "":
		return
	case text == "/ask":
		a.asks++
		a.dialog = true
		return
	case text == "/trap":
		a.trap = true
		return
	case isJob:
		a.setJob(strings.TrimSpace(job))
	case text == "/long":
		turn = 6 * time.Second
	default:
		a.note("got", text)
	}
	a.last, a.busy = text, true
	a.draw()
	time.Sleep(turn)
	a.busy = false
}

func (a *agent) take(in string) {
	for in != "" {
		if a.dialog || a.question {
			a.note("got", "KEY "+in[:1])
			a.dialog, a.question = false, false
			in = in[1:]
			continue
		}
		if rest, ok := strings.CutPrefix(in, pasteOpen); ok {
			text, after, _ := strings.Cut(rest, pasteClose)
			a.draft += strings.ReplaceAll(text, "\r", "\n")
			in = after
			a.trap, a.question = false, a.trap
			continue
		}
		switch c := in[0]; {
		case c == '\r' || c == '\n':
			a.submit()
		case c == 0x15:
			a.draft = ""
		case c >= 0x20:
			a.draft += in[:1]
		}
		in = in[1:]
	}
	a.draw()
}

func main() {
	exe, err := os.Executable()
	if err != nil {
		os.Exit(1)
	}
	a := &agent{dir: filepath.Dir(filepath.Dir(exe)), pane: os.Getenv("TUIOS_PANE_ID")}
	a.note("args", os.Args[1:])
	old, err := term.MakeRaw(int(os.Stdin.Fd()))
	if err != nil {
		os.Exit(1)
	}
	defer func() { _ = term.Restore(int(os.Stdin.Fd()), old) }()
	fmt.Print("\x1b[?2004h")
	a.draw()
	var mu sync.Mutex
	resized := make(chan os.Signal, 1)
	signal.Notify(resized, syscall.SIGWINCH)
	go func() {
		for range resized {
			mu.Lock()
			a.draw()
			mu.Unlock()
		}
	}()
	buf := make([]byte, 64<<10)
	held := ""
	for {
		n, err := os.Stdin.Read(buf)
		if err != nil {
			return
		}
		held += string(buf[:n])
		if strings.Count(held, pasteOpen) > strings.Count(held, pasteClose) {
			continue
		}
		if held == "\x03" {
			return
		}
		in := held
		held = ""
		mu.Lock()
		a.take(in)
		mu.Unlock()
	}
}
