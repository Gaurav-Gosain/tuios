package tuie2e

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
)

type rexApp struct {
	t      *testing.T
	ws     *websocket.Conn
	mu     sync.Mutex
	answer func(q rexQuestion) map[string]any
	asked  []rexQuestion
	log    []string
}

type rexQuestion struct {
	CallID string
	Raw    map[string]any
}

func (q rexQuestion) title() string {
	var find func(v any) string
	find = func(v any) string {
		switch x := v.(type) {
		case map[string]any:
			if s, ok := x["title"].(string); ok {
				return s
			}
			for _, e := range x {
				if s := find(e); s != "" {
					return s
				}
			}
		}
		return ""
	}
	return find(q.Raw)
}

func (q rexQuestion) items() []map[string]any {
	var out []map[string]any
	var walk func(v any)
	walk = func(v any) {
		switch x := v.(type) {
		case map[string]any:
			if list, ok := x["items"].([]any); ok {
				for _, it := range list {
					if m, ok := it.(map[string]any); ok {
						out = append(out, m)
					}
				}
				return
			}
			for _, e := range x {
				walk(e)
			}
		}
	}
	walk(q.Raw)
	return out
}

func (q rexQuestion) pickID(want ...string) string {
	for _, it := range q.items() {
		id, _ := it["id"].(string)
		title, _ := it["title"].(string)
		for _, w := range want {
			if strings.Contains(id, w) || strings.Contains(title, w) {
				return id
			}
		}
	}
	return ""
}

func newRexApp(t *testing.T, base string, answer func(q rexQuestion) map[string]any) *rexApp {
	t.Helper()
	sock := filepath.Join(xdgDir(base, "XDG_RUNTIME_DIR"), "rex", "server.sock")
	client := &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", sock)
	}}}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	ws, _, err := websocket.Dial(ctx, "ws://localhost/api/control", &websocket.DialOptions{HTTPClient: client, Subprotocols: []string{"rex.control.v1"}})
	if err != nil {
		t.Fatalf("connect the stand-in Rex app to %s: %v", sock, err)
	}
	ws.SetReadLimit(8 << 20)
	hello := `{"type":"hello","api_revision":19,"api_min_revision":17,"client":{"kind":"app","platform":"linux","name":"tuios-e2e","label":"stand-in app"}}`
	if err := ws.Write(ctx, websocket.MessageText, []byte(hello)); err != nil {
		t.Fatalf("hello: %v", err)
	}
	_, msg, err := ws.Read(ctx)
	if err != nil || !strings.Contains(string(msg), "welcome") {
		t.Fatalf("the Rex server did not welcome the stand-in app: %v %s", err, msg)
	}
	a := &rexApp{t: t, ws: ws, answer: answer}
	done := make(chan struct{})
	go a.loop(done)
	t.Cleanup(func() {
		_ = ws.Close(websocket.StatusNormalClosure, "")
		<-done
		a.mu.Lock()
		saveText(t, "rex-app-transcript", strings.Join(a.log, "\n"))
		a.mu.Unlock()
	})
	return a
}

func (a *rexApp) loop(done chan struct{}) {
	defer close(done)
	n := 0
	for {
		_, msg, err := a.ws.Read(context.Background())
		if err != nil {
			return
		}
		var env struct {
			Type    string          `json:"type"`
			Payload json.RawMessage `json:"payload"`
		}
		if json.Unmarshal(msg, &env) != nil || env.Type != "event" {
			a.note("<< " + string(msg))
			continue
		}
		var ev struct {
			Type    string         `json:"type"`
			Payload map[string]any `json:"payload"`
		}
		if json.Unmarshal(env.Payload, &ev) != nil || ev.Type != "client_prompt_requested" {
			continue
		}
		a.note("question " + string(env.Payload))
		q := rexQuestion{Raw: ev.Payload}
		q.CallID, _ = ev.Payload["call_id"].(string)
		a.mu.Lock()
		a.asked = append(a.asked, q)
		answer := a.answer
		a.mu.Unlock()
		res := answer(q)
		n++
		req := map[string]any{"type": "request", "id": "app-" + time.Now().Format("150405.000000") + "-" + string(rune('a'+n%26)), "method": "client.reply",
			"payload": map[string]any{"call_id": q.CallID, "result": res}}
		raw, _ := json.Marshal(req)
		a.note("answer " + string(raw))
		_ = a.ws.Write(context.Background(), websocket.MessageText, raw)
	}
}

func (a *rexApp) note(s string) {
	a.mu.Lock()
	a.log = append(a.log, s)
	a.mu.Unlock()
}

func (a *rexApp) questions() []rexQuestion {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]rexQuestion(nil), a.asked...)
}

func (a *rexApp) setAnswer(f func(q rexQuestion) map[string]any) {
	a.mu.Lock()
	a.answer = f
	a.mu.Unlock()
}

func pickRow(id string) map[string]any { return map[string]any{"ids": []string{id}} }
func typeText(s string) map[string]any { return map[string]any{"text": s} }
func cancelQuestion() map[string]any   { return map[string]any{"cancelled": true} }

func cliJSON(t *testing.T, base string, args ...string) map[string]any {
	t.Helper()
	out, err := tuiosCLI(t, base, args...)
	if err != nil {
		t.Fatalf("tuios %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	var v map[string]any
	if i := strings.Index(out, "{"); i < 0 || json.Unmarshal([]byte(out[i:]), &v) != nil {
		t.Fatalf("tuios %s gave no JSON: %s", strings.Join(args, " "), out)
	}
	return v
}

func inboxOf(t *testing.T, base, kind string) []map[string]any {
	t.Helper()
	var out []map[string]any
	items, _ := cliJSON(t, base, "list-attention", "--json", "--kind", kind)["items"].([]any)
	for _, it := range items {
		if m, ok := it.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out
}

type agentsRig struct {
	base, window, repo string
	rex                *rexBackend
}

func newAgentsRig(t *testing.T, grant bool) *agentsRig {
	t.Helper()
	base := t.TempDir()
	killDaemon(t, base)
	dir := filepath.Join(xdgDir(base, "XDG_CONFIG_HOME"), "tuios")
	mustMkdir(dir)
	cfg := ""
	if grant {
		cfg = "[daemon]\nrespond_from_shell = true\n"
	}
	if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	repo := filepath.Join(base, "repo")
	mustMkdir(repo)
	if out, err := exec.Command("git", "-C", repo, "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}
	if err := os.WriteFile(filepath.Join(repo, "retry.go"), []byte("package retry\n\nconst attempts = 3\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := tuiosCLIIn(t, base, repo, "new", "demo", "--detach"); err != nil {
		t.Fatalf("tuios new: %v\n%s", err, out)
	}
	w, _ := cliJSON(t, base, "list-windows", "-s", "demo", "--json")["focused_window_id"].(string)
	if w == "" {
		t.Fatal("the session has no pane")
	}
	if out, err := tuiosCLI(t, base, "set-window", "-s", "demo", "-w", w, "--name", "worker"); err != nil {
		t.Fatalf("name the pane: %v\n%s", err, out)
	}
	r := &agentsRig{base: base, window: w, repo: repo, rex: newRexBackend(t, base, "")}
	r.rex.run("new", "work")
	return r
}

func (r *agentsRig) ask(t *testing.T, q string) string {
	t.Helper()
	id, _ := cliJSON(t, r.base, "ask-human", "-s", "demo", "-w", r.window, q, "-o", "yes", "-o", "no", "--no-wait", "--json")["request_id"].(string)
	if id == "" {
		t.Fatal("ask-human gave no request id")
	}
	return id
}

func (r *agentsRig) answerOf(t *testing.T, id string) string {
	t.Helper()
	out, err := tuiosCLI(t, r.base, "ask-human", "--request-id", id, "-s", "demo", "--timeout", "500")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(out)
}

// TestRexAgentsInboxNeedsTheGrant: without [daemon] respond_from_shell,
// tuios_inbox in Rex says what to add and answers nothing. The question
// stays in the Inbox.
func TestRexAgentsInboxNeedsTheGrant(t *testing.T) {
	requireReal(t, "it runs a real Rex server and a stand-in Rex app")
	r := newAgentsRig(t, false)
	id := r.ask(t, "Deploy to staging?")
	newRexApp(t, r.base, func(q rexQuestion) map[string]any {
		if q.title() == "Inbox" {
			return pickRow(q.pickID("worker"))
		}
		return pickRow(q.pickID("answer:yes"))
	})
	out, err := r.rex.try("do", "--json", "-s", "work", "tuios_inbox")
	saveText(t, "rex-do-inbox", out)
	if err == nil || !strings.Contains(out, "respond_from_shell") {
		t.Errorf("ASSERTION: tuios_inbox without the grant did not name it: %v\n%s", err, out)
	}
	if got := r.answerOf(t, id); got != "" {
		t.Errorf("ASSERTION: the question got the answer %q without the grant", got)
	}
	if n := len(inboxOf(t, r.base, "ask")); n != 1 {
		t.Errorf("ASSERTION: the question left the Inbox: %d open", n)
	}
}

// TestRexAgentsInbox answers each kind of Inbox item from Rex, with no tuios
// client: a stand-in Rex app picks the rows as a person would. Negative
// controls: an answer for a closed item, a reply the person closes, and
// tuios_next with nothing waiting change nothing.
func TestRexAgentsInbox(t *testing.T) {
	requireReal(t, "it runs a real Rex server and a stand-in Rex app")
	r := newAgentsRig(t, true)
	var answer func(q rexQuestion) map[string]any
	app := newRexApp(t, r.base, func(q rexQuestion) map[string]any { return answer(q) })
	_ = app
	do := func(args ...string) (map[string]any, string, error) {
		out, err := r.rex.try(append([]string{"do", "--json", "-s", "work"}, args...)...)
		var v map[string]any
		if i := strings.Index(out, "{"); i >= 0 {
			_ = json.Unmarshal([]byte(out[i:]), &v)
		}
		return v, out, err
	}

	t.Run("ask-human", func(t *testing.T) {
		id := r.ask(t, "Deploy to staging?")
		answer = func(q rexQuestion) map[string]any {
			if q.title() == "Inbox" {
				return pickRow(q.pickID("worker"))
			}
			return pickRow(q.pickID("answer:yes"))
		}
		v, out, err := do("tuios_inbox")
		saveText(t, "rex-do-inbox-ask", out)
		if err != nil || v["answered"] != true {
			t.Fatalf("ASSERTION: tuios_inbox did not answer the question: %v\n%s", err, out)
		}
		if got := r.answerOf(t, id); got != "yes" {
			t.Errorf("ASSERTION: the asking pane got %q, want yes", got)
		}
		if n := len(inboxOf(t, r.base, "ask")); n != 0 {
			t.Errorf("ASSERTION: the answered question is still in the Inbox: %d", n)
		}
	})

	t.Run("a closed item", func(t *testing.T) {
		id := r.ask(t, "Push the tag?")
		items := inboxOf(t, r.base, "ask")
		if len(items) != 1 {
			t.Fatalf("want one question, got %d", len(items))
		}
		item, _ := items[0]["id"].(string)
		if v, out, err := do("tuios_inbox", "id="+item, "answer=no"); err != nil || v["answered"] != true {
			t.Fatalf("ASSERTION: an answer in args was not sent: %v\n%s", err, out)
		}
		_, out, err := do("tuios_inbox", "id="+item, "answer=yes")
		saveText(t, "rex-do-inbox-stale", out)
		if err == nil || !strings.Contains(out, "has no item") {
			t.Errorf("ASSERTION: a second answer for a closed item was not refused: %v\n%s", err, out)
		}
		if got := r.answerOf(t, id); got != "no" {
			t.Errorf("ASSERTION: the first answer did not stand: %q", got)
		}
	})

	t.Run("mail", func(t *testing.T) {
		if out, err := tuiosCLI(t, r.base, "send-agent-message", "-s", "demo", "-w", "human", "--from", r.window, "build is green, merge?"); err != nil {
			t.Fatalf("send mail: %v\n%s", err, out)
		}
		answer = func(q rexQuestion) map[string]any {
			if q.title() == "Mail for you" {
				return pickRow(q.pickID("worker"))
			}
			return cancelQuestion()
		}
		if v, out, err := do("tuios_mail"); err != nil || v["cancelled"] != true {
			t.Fatalf("ASSERTION: a closed question did not stop tuios_mail: %v\n%s", err, out)
		}
		if n := len(inboxOf(t, r.base, "mail")); n != 1 {
			t.Fatalf("ASSERTION: mail the person did not answer left the Inbox: %d open", n)
		}
		answer = func(q rexQuestion) map[string]any {
			switch {
			case q.title() == "Mail for you":
				return pickRow(q.pickID("worker"))
			case strings.HasPrefix(q.title(), "Mail from"):
				return pickRow(q.pickID("reply:"))
			}
			return typeText("yes, merge it")
		}
		v, out, err := do("tuios_mail")
		saveText(t, "rex-do-mail", out)
		if err != nil || v["replied"] != true {
			t.Fatalf("ASSERTION: tuios_mail did not reply: %v\n%s", err, out)
		}
		got := cliJSON(t, r.base, "read-agent-messages", "-s", "demo", "-w", r.window, "--peek", "--json")
		msgs, _ := got["messages"].([]any)
		found := false
		for _, m := range msgs {
			mm, _ := m.(map[string]any)
			if mm["text"] == "yes, merge it" && mm["from"] == "human" && mm["reply_to"] != nil {
				found = true
			}
		}
		if !found {
			t.Errorf("ASSERTION: the worker has no reply from human in the thread: %v", msgs)
		}
		if n := len(inboxOf(t, r.base, "mail")); n != 0 {
			t.Errorf("ASSERTION: the mail is still in the Inbox after the reply: %d", n)
		}
	})

	t.Run("next", func(t *testing.T) {
		before := strings.Count(r.rex.run("block", "ls"), "block:")
		_, out, err := do("tuios_next")
		if err == nil || !strings.Contains(out, "No agent needs you") {
			t.Errorf("ASSERTION: tuios_next with nothing waiting did not say so: %v\n%s", err, out)
		}
		if after := strings.Count(r.rex.run("block", "ls"), "block:"); after != before {
			t.Errorf("ASSERTION: tuios_next with nothing waiting opened a block: %d, then %d", before, after)
		}
		r.ask(t, "Run the migration?")
		v, out, err := do("tuios_next")
		saveText(t, "rex-do-next", out)
		blocks, _ := v["block_ids"].([]any)
		if err != nil || len(blocks) != 1 {
			t.Fatalf("ASSERTION: tuios_next did not open the waiting pane in a split: %v\n%s", err, out)
		}
		block, _ := blocks[0].(string)
		waitTextOf(t, "the worker pane in the new split", uiTimeout*3, func() string {
			out, _ := tuiosCLI(t, r.base, "list-windows", "--all", "--json")
			return out
		}, func(s string) bool { return strings.Contains(s, block) })
		if v, out, err := do("tuios_next"); err != nil || v["focused"] != true || v["block_id"] != block {
			t.Errorf("ASSERTION: a second tuios_next did not focus the same block: %v\n%s", err, out)
		}
		r.rex.saveRexFrame("rex-next-split", block)
	})

	t.Run("task", func(t *testing.T) {
		if out, err := tuiosCLI(t, r.base, "task", "add", "-s", "demo", "-p", "Add jitter to the backoff.", "make", "the", "backoff", "jitter"); err != nil {
			t.Fatalf("task add: %v\n%s", err, out)
		}
		stage := func() string {
			tasks, _ := cliJSON(t, r.base, "task", "ls", "-s", "demo", "--json")["tasks"].([]any)
			if len(tasks) != 1 {
				return ""
			}
			s, _ := tasks[0].(map[string]any)["stage"].(string)
			return s
		}
		if _, out, err := do("tuios_task", "session=demo", "id=t1", "do=bogus"); err == nil || stage() != "todo" {
			t.Errorf("ASSERTION: an unknown do changed the card: %v %s\n%s", err, stage(), out)
		}
		if _, out, err := do("tuios_task", "session=demo", "id=t1", "do=stage", "stage=review"); err != nil || stage() != "review" {
			t.Errorf("ASSERTION: do=stage did not move the card: %v %s\n%s", err, stage(), out)
		}
		answer = func(q rexQuestion) map[string]any {
			if q.title() == "Task cards" {
				return pickRow("t1")
			}
			return pickRow("done")
		}
		_, out, err := do("tuios_task", "session=demo")
		saveText(t, "rex-do-task", out)
		if err != nil || stage() != "done" {
			t.Errorf("ASSERTION: the picked card is not done: %v %s\n%s", err, stage(), out)
		}
	})

	t.Run("review", func(t *testing.T) {
		_, out, err := do("tuios_review", "session=demo", "window=nopane", "do=read")
		if err == nil || strings.Contains(r.rex.run("block", "ls"), "tuios review") {
			t.Errorf("ASSERTION: a review of no pane opened a layer: %v\n%s", err, out)
		}
		v, out, err := do("tuios_review", "session=demo", "window="+r.window, "do=read")
		saveText(t, "rex-do-review", out)
		blocks, _ := v["block_ids"].([]any)
		if err != nil || len(blocks) != 1 {
			t.Fatalf("ASSERTION: tuios_review did not open a layer: %v\n%s", err, out)
		}
		block, _ := blocks[0].(string)
		waitTextOf(t, "the diff in the review layer", uiTimeout*3, func() string {
			out, _ := r.rex.try("block", "capture", "-b", block)
			return out
		}, func(s string) bool {
			return strings.Contains(s, "retry.go") && strings.Contains(s, "const attempts = 3")
		})
		r.rex.saveRexFrame("rex-review-layer", block)
		if _, out, err := do("tuios_review", "session=demo", "window="+r.window, "do=note", "note=retry.go:3 make it a setting"); err != nil {
			t.Fatalf("ASSERTION: the note was not left: %v\n%s", err, out)
		}
		notes, _ := tuiosCLI(t, r.base, "review", "notes", "-s", "demo", "-w", r.window)
		if !strings.Contains(notes, "make it a setting") {
			t.Errorf("ASSERTION: the review notes lack the note:\n%s", notes)
		}
	})
}
