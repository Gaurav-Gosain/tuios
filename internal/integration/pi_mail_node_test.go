package integration

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

const mailDriverScript = `import { writeFileSync } from "node:fs";
import { once } from "node:events";
import { connect } from "node:net";
const [extPath, scenario, outPath] = process.argv.slice(2);
const sleep = ms => new Promise(r => setTimeout(r, ms));
const LEASE = 600; // longer than the stand-in daemon's lease
const handlers = new Map();
const delivered = [];
let refuse = 0;
let session = "s1";
let idle = false;
const ctx = {
  mode: "tui",
  isIdle: () => idle,
  sessionManager: { getSessionId: () => session, getSessionFile: () => "", getLeafId: () => null },
};
const pi = {
  on(name, fn) { (handlers.get(name) ?? handlers.set(name, []).get(name)).push(fn); },
  sendMessage(message, options) {
    if (refuse-- > 0) throw new Error("refused");
    delivered.push({ session, content: message.content, deliverAs: options?.deliverAs });
  },
};
const fire = name => handlers.get(name)?.forEach(fn => fn({}, ctx));
const tool = async () => { fire("tool_result"); await sleep(250); };

(await import(extPath)).default(pi);
fire("session_start");
await sleep(100);

if (scenario === "failed send") {
  refuse = 1;
  await tool();
  await sleep(LEASE);
} else if (scenario === "session change") {
  fire("tool_result");
  await sleep(30); // the call is out, its answer is not in
  session = "s2";
  fire("session_start");
  await sleep(LEASE);
} else if (scenario === "turn ended") {
  fire("tool_result");
  await sleep(30);
  idle = true;
  await sleep(LEASE);
  idle = false;
} else if (scenario === "overlapping tool calls") {
  fire("tool_result");
  fire("tool_result");
  await sleep(30);
  fire("tool_result");
  await sleep(LEASE);
  const checkpoint = connect(process.env.TUIOS_SOCKET);
  checkpoint.write('{"verb":"before-retry"}\n');
  await once(checkpoint, "data");
  checkpoint.destroy();
} else if (scenario === "before the next model call") {
  // Pi awaits these handlers, then calls the model with what is queued.
  await Promise.all(handlers.get("tool_result").map(fn => fn({}, ctx)));
} else if (scenario === "lost commit" || scenario === "commit error") {
  await tool();
  await sleep(LEASE);
}
const before = delivered.length;
// The retry, and then calls that must stay quiet, also after a lease's time.
await tool();
await tool();
await sleep(LEASE);
await tool();
writeFileSync(outPath, JSON.stringify({ before, delivered }));
process.exit(0);
`

type leaseDaemon struct {
	mu              sync.Mutex
	token           int
	until           time.Time
	announced       bool
	asks            int
	asksBeforeRetry int
	commits         int
	dropped         int
	reject          bool
}

func (d *leaseDaemon) answer(call map[string]any) string {
	if call["verb"] == "before-retry" {
		d.mu.Lock()
		d.asksBeforeRetry = d.asks
		d.mu.Unlock()
		return `{"result":{}}`
	}
	params, _ := call["params"].(map[string]any)
	payload, _ := params["payload"].(string)
	hook := call["verb"] == "agent-hook-event" && strings.Contains(payload, `"tool_result"`)
	if !hook && call["verb"] != "agent-mail-notice" {
		return `{"id":1,"result":{"stdout":""}}`
	}
	if token, ok := params["commit"].(float64); ok {
		d.mu.Lock()
		defer d.mu.Unlock()
		if d.dropped > 0 {
			d.dropped--
			return ""
		}
		if d.reject {
			d.reject = false
			return `{"id":1,"error":{"code":"internal","message":"Try again."}}`
		}
		ok := int(token) == d.token && token != 0
		if ok {
			d.commits++
			d.announced, d.token = true, 0
		}
		return fmt.Sprintf(`{"id":1,"result":{"committed":%v}}`, ok)
	}
	d.mu.Lock()
	d.asks++
	d.mu.Unlock()
	time.Sleep(80 * time.Millisecond)
	d.mu.Lock()
	defer d.mu.Unlock()
	fresh := !d.announced && (d.token == 0 || time.Now().After(d.until))
	switch {
	case hook && fresh:
		d.announced = true
		return `{"id":1,"result":{"stdout":"MAIL\n"}}`
	case hook:
		return `{"id":1,"result":{"stdout":""}}`
	case !fresh:
		return `{"id":1,"result":{"notice":"","unread":1}}`
	}
	d.token = d.asks
	d.until = time.Now().Add(400 * time.Millisecond)
	return fmt.Sprintf(`{"id":1,"result":{"notice":"MAIL","unread":1,"lease":%d,"session":"work","window_id":"w1"}}`, d.token)
}

// TestPiExtensionCommitsMailOnlyOnceDelivered runs the managed pi extension
// against a daemon that leases its mail notice. Pi hears of the message once
// in every case: a notice that did not reach the conversation comes again,
// and one that did never does.
//
// leaseDaemon has one unread message and keeps the rules of
// agentBus.takeNotice and commitNotice, with a shorter lease. It leaves its
// first dropped commits unanswered and undone. An agent-hook-event takes the
// notice and commits it as it answers, as the daemon does.
//
// NEGATIVE CONTROL: with the extension that asked through agent-hook-event
// (TUIOS_TEST_PI_EXTENSION_SOURCE), the failed send and the session change
// lose the notice, and the ended turn gets it with no turn to read it.
func TestPiExtensionCommitsMailOnlyOnceDelivered(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in daemon listens on a unix socket")
	}
	node, flags := nodeForTypeScript(t)
	source := assets()[piExtensionTemplate]
	if path := os.Getenv("TUIOS_TEST_PI_EXTENSION_SOURCE"); path != "" {
		source = []byte(readOrFatal(t, path))
	}
	for _, tc := range []struct {
		scenario string
		before   int
		session  string
		dropped  int
	}{
		{scenario: "failed send", before: 0, session: "s1"},
		{scenario: "session change", before: 0, session: "s2"},
		{scenario: "turn ended", before: 0, session: "s1"},
		{scenario: "overlapping tool calls", before: 1, session: "s1"},
		{scenario: "lost commit", before: 1, session: "s1", dropped: 1},
		{scenario: "commit error", before: 1, session: "s1"},
		{scenario: "before the next model call", before: 1, session: "s1"},
	} {
		t.Run(tc.scenario, func(t *testing.T) {
			t.Parallel()
			d := &leaseDaemon{dropped: tc.dropped, reject: tc.scenario == "commit error"}
			_, socket := startFakeHookDaemon(t, d.answer)
			dir := t.TempDir()
			ext := filepath.Join(dir, "tuios-agent-state.ts")
			driver := filepath.Join(dir, "driver.mjs")
			result := filepath.Join(dir, "result.json")
			for path, body := range map[string][]byte{
				ext:    []byte(renderSource(source, piTargetOf(), filepath.Join(dir, "no-tuios"))),
				driver: []byte(mailDriverScript),
			} {
				if err := os.WriteFile(path, body, 0o644); err != nil {
					t.Fatal(err)
				}
			}
			args := append(append([]string{}, flags...), driver, ext, tc.scenario, result)
			cmd := exec.Command(node, args...)
			cmd.Env = append(os.Environ(), "TUIOS_ENV=1", "TUIOS_SOCKET="+socket,
				"TUIOS_PANE_ID=w1", "TUIOS_SESSION=work", "PI_CODING_AGENT_DIR="+dir)
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("node: %v\n%s", err, out)
			}
			var got struct {
				Before    int `json:"before"`
				Delivered []struct{ Session, Content, DeliverAs string }
			}
			if err := json.Unmarshal([]byte(readOrFatal(t, result)), &got); err != nil {
				t.Fatal(err)
			}
			if got.Before != tc.before {
				t.Errorf("%d notices before the retry, want %d", got.Before, tc.before)
			}
			if len(got.Delivered) != 1 {
				t.Fatalf("pi got %d notices, want 1: %+v", len(got.Delivered), got.Delivered)
			}
			if n := got.Delivered[0]; n.Content != "MAIL" || n.DeliverAs != "steer" || n.Session != tc.session {
				t.Errorf("notice %+v, want MAIL steered into %s", n, tc.session)
			}
			d.mu.Lock()
			defer d.mu.Unlock()
			if tc.scenario == "overlapping tool calls" && d.asksBeforeRetry != 1 {
				t.Errorf("%d notice requests before the retry, want 1", d.asksBeforeRetry)
			}
			if d.commits != 1 {
				t.Errorf("%d leases committed, want 1", d.commits)
			}
		})
	}
}
