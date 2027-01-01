package webpreview

import (
	"io"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"
)

const peersPage = `<!doctype html><body><script>
const found = [], servers = [{urls: 'stun:127.0.0.1:PORT(stun)'}];
const rtc = async (name, get) => {
  try {
    const w = get();
    const c = new w.RTCPeerConnection({iceServers: servers});
    c.createDataChannel('x');
    await c.setLocalDescription(await c.createOffer());
    found.push(name);
  } catch (e) {}
};
const frame = (set) => { const f = document.createElement('iframe'); Object.assign(f, set); document.body.append(f); return f; };
const inside = '<script>(async () => { try { const c = new RTCPeerConnection({iceServers: ' + JSON.stringify(servers) + '}); c.createDataChannel("x"); await c.setLocalDescription(await c.createOffer()); } catch (e) {} })()<' + '/script>';
(async () => {
  await rtc('page', () => window);
  const define = Object.defineProperty;
  Object.defineProperty = () => { throw 1; };
  await rtc('define-frame', () => frame({}).contentWindow);
  await rtc('define-open', () => open('about:blank'));
  Object.defineProperty = define;
  const each = Array.prototype[Symbol.iterator];
  Array.prototype[Symbol.iterator] = function* () {};
  const f = frame({});
  await rtc('iterator-frame', () => f.contentWindow);
  Array.prototype[Symbol.iterator] = each;
  const apply = Function.prototype.apply;
  let taken = null;
  Function.prototype.apply = function (to, args) { taken = apply.call(this, to, args); throw 1; };
  try { taken = open('about:blank') || taken; } catch (e) {}
  Function.prototype.apply = apply;
  await rtc('apply-open', () => taken);
  await rtc('named-frame', () => { frame({name: 'named'}); return window.named; });
  await rtc('index-frame', () => { const n = self.length; frame({}); return self[n]; });
  frame({src: 'data:text/html,' + encodeURIComponent(inside)});
  frame({sandbox: 'allow-scripts', srcdoc: inside});
  frame({srcdoc: inside});
  frame({src: URL.createObjectURL(new Blob([inside], {type: 'text/html'}))});
  const late = async (path) => {
    const f = frame({src: path});
    await new Promise((r) => { f.onload = r; setTimeout(r, 1500); });
    await rtc(path.slice(0, 24), () => f.contentWindow);
  };
  await Promise.all(['` + entryPath + `badtoken', '` + reportPath + `', '/cut', '/away', '/%zz', '/' + 'a'.repeat(80000)].map(late));
  setTimeout(() => fetch('/done', {method: 'POST', body: found.join(' ')}), 3000);
})();
</script>`

// TestAPageSendsNoWebRTC: in a real browser, a page with scripts that undo
// what a script of the app's could do asks for WebRTC in itself, its frames
// and its windows. No packet leaves through the preview. The same page
// without the preview sends them, so the tries are real ones.
func TestAPageSendsNoWebRTC(t *testing.T) {
	p := startProbes(t, []string{"stun"})
	done := make(chan string, 1)
	r := start(t, func(w http.ResponseWriter, req *http.Request) {
		if req.URL.Path == "/done" {
			b, _ := io.ReadAll(req.Body)
			done <- string(b)
			return
		}
		w.Header().Set("Content-Type", "text/html")
		switch req.URL.Path {
		case "/":
			_, _ = io.WriteString(w, p.fill(peersPage))
		case "/cut":
			if strings.HasPrefix(req.Host, "localhost:") {
				panic(http.ErrAbortHandler)
			}
		case "/away":
			if strings.HasPrefix(req.Host, "localhost:") {
				http.Redirect(w, req, "https://evil.example/", http.StatusFound)
			}
		}
	})
	packets := func() int {
		time.Sleep(200 * time.Millisecond)
		p.mu.Lock()
		defer p.mu.Unlock()
		n := p.hits["stun"]
		clear(p.hits)
		return n
	}
	made := r.browse(t, r.g.Open("/"), done, append(held(r.g), "--disable-popup-blocking")...)
	if n := packets(); n != 0 {
		t.Errorf("%d packets left the page, which made %q", n, made)
	}
	made = r.browse(t, "http://127.0.0.1:"+strconv.Itoa(r.port)+"/", done, "--disable-popup-blocking")
	n := packets()
	t.Logf("without the preview: %d packets, made by %q", n, made)
	if n < 10 || !strings.HasPrefix(made, "page define-frame define-open iterator-frame apply-open named-frame index-frame") || strings.Count(made, "/") < 5 {
		t.Error("the page without the preview has too little WebRTC, so the tries prove little")
	}
}
