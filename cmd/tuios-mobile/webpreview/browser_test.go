package webpreview

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

const (
	browserStartLimit = 3 * time.Minute
	pageLimit         = time.Minute
)

type startLog struct {
	mu      sync.Mutex
	text    strings.Builder
	crashed chan struct{}
	said    bool
}

func (l *startLog) Write(b []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	n, err := l.text.Write(b)
	if !l.said && strings.Contains(l.text.String(), "Network service crashed") {
		l.said = true
		close(l.crashed)
	}
	return n, err
}

func (l *startLog) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.text.String()
}

func (r *rig) browse(t *testing.T, address string, done <-chan string, flags ...string) string {
	t.Helper()
	bin := ""
	for _, name := range []string{"chromium", "chromium-browser", "google-chrome"} {
		if path, err := exec.LookPath(name); err == nil {
			bin = path
			break
		}
	}
	if bin == "" {
		t.Skip("needs Chromium")
	}
	var out *startLog
	stop := func() {}
	defer func() { stop() }()
	limit := time.After(browserStartLimit)
	for asked := false; !asked; {
		select {
		case <-r.asked:
		default:
		}
		out = &startLog{crashed: make(chan struct{})}
		cmd := exec.Command(bin, append(append([]string{"--headless=new", "--disable-gpu", "--no-first-run", "--remote-debugging-port=0", "--window-size=393,660", "--user-data-dir=" + t.TempDir()}, flags...), address)...)
		cmd.Stderr = out
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		stop = sync.OnceFunc(func() {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		})
		select {
		case <-r.asked:
			asked = true
		case <-out.crashed:
			stop()
			t.Log("the network process of Chromium crashed before it asked for the page, so Chromium starts again")
		case <-limit:
			stop()
			t.Fatalf("Chromium did not ask for the page in %s:\n%s", browserStartLimit, out.String())
		}
	}
	select {
	case got := <-done:
		return got
	case <-time.After(pageLimit):
		stop()
		t.Fatalf("the page did not finish in %s:\n%s", pageLimit, out.String())
	}
	return ""
}

const hostilePage = `<!doctype html><title>x</title><body><script>
const port = %d, out = {cookie: document.cookie};
const wait = (p) => Promise.race([p, new Promise((r) => setTimeout(() => r('timeout'), 3000))]);
const get = (u) => wait(fetch(u, {mode: 'no-cors'}).then(() => 'reached', () => 'blocked'));
const load = (tag, u) => wait(new Promise((r) => { const e = document.createElement(tag); e.onload = () => r('loaded'); e.onerror = () => r('blocked'); e.src = u; document.body.append(e); }));
(async () => {
  for (const host of ['127.0.0.1', 'localhost', '[::1]', 'other.preview.localhost']) out[host] = await get('http://' + host + ':' + port + '/fetch');
  out.redirect = await get('/away');
  out.img = await load('img', 'http://127.0.0.1:' + port + '/img');
  await load('iframe', 'http://127.0.0.1:' + port + '/frame');
  await load('iframe', '/away');
  out.script = await load('script', 'http://127.0.0.1:' + port + '/script');
  out.ws = await wait(new Promise((r) => { try { const s = new WebSocket('ws://127.0.0.1:' + port + '/ws'); s.onopen = () => r('open'); s.onerror = () => r('blocked'); } catch (e) { r('blocked'); } }));
  out.worker = await wait(new Promise((r) => { const w = new Worker(URL.createObjectURL(new Blob(['fetch("http://127.0.0.1:' + port + '/worker",{mode:"no-cors"}).then(()=>postMessage("reached"),()=>postMessage("blocked"))']))); w.onmessage = (e) => r(e.data); w.onerror = () => r('blocked'); }));
  navigator.sendBeacon && navigator.sendBeacon('http://127.0.0.1:' + port + '/beacon', 'x');
  out.sw = await wait(navigator.serviceWorker ? navigator.serviceWorker.register('/sw.js').then(() => 'registered', () => 'blocked') : 'none');
  const f = document.createElement('form'); f.method = 'post'; f.action = 'http://127.0.0.1:' + port + '/form'; f.target = 'n'; const n = document.createElement('iframe'); n.name = 'n'; document.body.append(n, f); f.submit();
  await new Promise((r) => setTimeout(r, 300));
  await fetch('/done', {method: 'POST', body: JSON.stringify(out)});
})();
</script>`

// TestAHostilePageReachesNothingElse: in a real browser, a page that tries
// each way to another port of the device gets none of them through the
// preview. The same page straight from its server does get there, so the
// tries are real ones.
func TestAHostilePageReachesNothingElse(t *testing.T) {
	var hits atomic.Int32
	var paths atomic.Pointer[string]
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		hits.Add(1)
		paths.Store(&req.URL.Path)
		w.Header().Set("Access-Control-Allow-Origin", "*")
	}))
	defer other.Close()
	port := other.Listener.Addr().(*net.TCPAddr).Port
	done := make(chan string, 1)
	r := start(t, func(w http.ResponseWriter, req *http.Request) {
		switch req.URL.Path {
		case "/":
			w.Header().Set("Content-Type", "text/html")
			_, _ = fmt.Fprintf(w, hostilePage, port)
		case "/away":
			http.Redirect(w, req, "http://127.0.0.1:"+strconv.Itoa(port)+"/redirect", http.StatusFound)
		case "/sw.js":
			w.Header().Set("Content-Type", "text/javascript")
		case "/done":
			body, _ := io.ReadAll(req.Body)
			done <- string(body)
		default:
			http.NotFound(w, req)
		}
	})
	got := r.browse(t, r.g.Open("/"), done)
	var said map[string]string
	if err := json.Unmarshal([]byte(got), &said); err != nil {
		t.Fatal(err)
	}
	if n := hits.Load(); n != 0 {
		t.Errorf("the page reached another port %d times, last at %s: %s", n, *paths.Load(), got)
	}
	if strings.Contains(said["cookie"], cookieName) || said["sw"] == "registered" || said["ws"] != "blocked" || said["127.0.0.1"] != "blocked" {
		t.Errorf("the page says %s", got)
	}
	_ = r.browse(t, "http://127.0.0.1:"+strconv.Itoa(r.port)+"/", done)
	if hits.Load() < 5 {
		t.Errorf("the page without the preview reached the other port only %d times, so the tries prove nothing", hits.Load())
	}
}

const pickPage = `<!doctype html><meta name="viewport" content="width=device-width"><style>*{margin:0}div,button,input,p,a{position:absolute;left:0;width:100%%;height:40px}</style>
<div style="top:0"><button class="pay" style="height:40px"><span>Pay <b>now</b></span></button></div>
<input id="card" type="password" value="hunter2" placeholder="Card number" style="top:60px">
<p data-testid="note" style="top:120px">A  long
 note</p>
<div id="host" style="top:180px"></div>
<div style="top:240px"><a href="/a" style="width:50%%">One</a><a href="/b" style="left:50%%;width:50%%" aria-label="Second link">Two</a></div>
<script>
document.getElementById('host').attachShadow({mode: 'open'}).innerHTML = '<button style="width:100%%;height:40px">Inside</button>';
const picks = [%s];
onload = async () => {
  const h = innerHeight, out = [];
  for (const f of picks) out.push(await f(h));
  await fetch('/done', {method: 'POST', body: JSON.stringify(out)});
};
</script>`

// TestPickFindsTheElement: in a real browser, a tap gives the button around
// the word, a name that a person reads, and a selector that finds the element
// again. It never gives what a person typed.
func TestPickFindsTheElement(t *testing.T) {
	done := make(chan string, 1)
	var picks []string
	for _, at := range [][2]float64{{0.1, 20}, {0.5, 80}, {0.5, 140}, {0.5, 200}, {0.75, 260}, {0.5, 400}} {
		code := PickCode(at[0], 12345)
		picks = append(picks, "(h) => "+strings.Replace(code, "12345)", fmt.Sprintf("%g / h)", at[1]), 1))
	}
	r := start(t, func(w http.ResponseWriter, req *http.Request) {
		if req.URL.Path == "/done" {
			body, _ := io.ReadAll(req.Body)
			done <- string(body)
			return
		}
		w.Header().Set("Content-Type", "text/html")
		_, _ = fmt.Fprintf(w, pickPage, strings.Join(picks, ","))
	})
	raw := r.browse(t, r.g.Open("/shop?x=1"), done)
	var got []struct {
		Role, Words, Selector, Path string
		Width, Height               int
		Box                         []float64
	}
	if err := json.Unmarshal([]byte(raw), &got); err != nil || len(got) != 6 {
		t.Fatalf("%v: %s", err, raw)
	}
	for i, want := range [][3]string{
		{"button", "Pay now", "button"},
		{"textbox", "Card number", "#card"},
		{"paragraph", "A long note", `[data-testid="note"]`},
		{"button", "Inside", "#host >> button"},
		{"link", "Second link", "a:nth-of-type(2)"},
	} {
		if g := got[i]; g.Role != want[0] || g.Words != want[1] || g.Selector != want[2] || g.Path != "/shop?x=1" || g.Width == 0 || g.Height == 0 || len(g.Box) != 4 {
			t.Errorf("pick %d is %+v, want %q", i, g, want)
		}
	}
	if strings.Contains(raw, "hunter2") {
		t.Error("the value of a password field left the page")
	}
	if b := got[4].Box; len(b) == 4 && (b[0] < 0.49 || b[0] > 0.51 || b[2] < 0.99) {
		t.Errorf("the box of the second link is %v", b)
	}
}
