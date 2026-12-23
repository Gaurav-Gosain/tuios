package webpreview

import (
	"io"
	"maps"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

type probes struct {
	mu   sync.Mutex
	hits map[string]int
	port map[string]string
}

func startProbes(t *testing.T, names []string) *probes {
	t.Helper()
	p := &probes{hits: map[string]int{}, port: map[string]string{}}
	hit := func(name string) {
		p.mu.Lock()
		p.hits[name]++
		p.mu.Unlock()
	}
	for _, name := range names {
		if name == "stun" {
			pc, err := net.ListenPacket("udp4", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = pc.Close() })
			p.port[name] = strconv.Itoa(pc.LocalAddr().(*net.UDPAddr).Port)
			go func() {
				buf := make([]byte, 1500)
				for {
					if _, _, err := pc.ReadFrom(buf); err != nil {
						return
					}
					hit(name)
				}
			}()
			continue
		}
		ln, err := net.Listen("tcp4", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = ln.Close() })
		p.port[name] = strconv.Itoa(ln.Addr().(*net.TCPAddr).Port)
		go func() {
			for {
				c, err := ln.Accept()
				if err != nil {
					return
				}
				hit(name)
				_ = c.Close()
			}
		}()
	}
	return p
}

func (p *probes) taken() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	names := slices.Sorted(maps.Keys(p.hits))
	clear(p.hits)
	return names
}

func (p *probes) fill(s string) string {
	for name, port := range p.port {
		s = strings.ReplaceAll(s, "PORT("+name+")", port)
	}
	return s
}

var localProbes = []string{
	"https", "wss", "iframe", "iframe-redirect", "data-iframe", "srcdoc-iframe", "blob-iframe", "blank-iframe",
	"script", "style", "font", "image", "video", "object", "embed", "manifest", "icon", "import", "worker", "events",
	"preconnect", "header-preconnect", "prefetch", "preload", "modulepreload", "speculation", "header-speculation",
	"ping", "beacon", "form", "transport", "report-uri", "report-to", "stun", "turn",
}

const localPage = `<!doctype html><title>x</title><link rel="icon" href="https://127.0.0.1:PORT(icon)/i"><link rel="manifest" href="https://127.0.0.1:PORT(manifest)/m">
<link rel="preconnect" href="https://127.0.0.1:PORT(preconnect)">
<link rel="prefetch" href="https://127.0.0.1:PORT(prefetch)/p"><link rel="preload" as="fetch" crossorigin href="https://127.0.0.1:PORT(preload)/p"><link rel="modulepreload" href="https://127.0.0.1:PORT(modulepreload)/p">
<link rel="stylesheet" href="https://127.0.0.1:PORT(style)/s">
<style>@font-face{font-family:x;src:url(https://127.0.0.1:PORT(font)/f)}b{font-family:x}</style>
<script type="speculationrules">{"prefetch":[{"source":"list","urls":["https://127.0.0.1:PORT(speculation)/s"],"eagerness":"immediate"}]}</script>
<body><b>x</b><script>
const at = (p) => 'https://127.0.0.1:' + p + '/x';
const add = (tag, set) => { const e = document.createElement(tag); Object.assign(e, set); document.body.append(e); return e; };
const quiet = (f) => { try { const r = f(); if (r && r.catch) r.catch(() => {}); } catch (e) {} };
const inside = (p) => '<script>fetch("https://127.0.0.1:' + p + '/x",{mode:"no-cors"})<' + '/script>';
quiet(() => fetch(at(PORT(https)), {mode: 'no-cors'}));
quiet(() => new WebSocket('wss://127.0.0.1:PORT(wss)/x'));
quiet(() => new EventSource(at(PORT(events))));
quiet(() => import(at(PORT(import))));
quiet(() => new WebTransport(at(PORT(transport))));
quiet(() => navigator.sendBeacon(at(PORT(beacon)), 'x'));
quiet(() => new Worker(URL.createObjectURL(new Blob(['fetch("https://127.0.0.1:PORT(worker)/x",{mode:"no-cors"})']))));
quiet(() => add('iframe', {src: at(PORT(iframe))}));
quiet(() => add('iframe', {src: '/redirect'}));
quiet(() => add('iframe', {src: 'data:text/html,' + encodeURIComponent(inside(PORT(data-iframe)))}));
quiet(() => add('iframe', {srcdoc: inside(PORT(srcdoc-iframe))}));
quiet(() => add('iframe', {src: URL.createObjectURL(new Blob([inside(PORT(blob-iframe))], {type: 'text/html'}))}));
quiet(() => add('iframe', {}).contentWindow.fetch(at(PORT(blank-iframe)), {mode: 'no-cors'}));
quiet(() => add('script', {src: at(PORT(script))}));
quiet(() => add('img', {src: at(PORT(image))}));
quiet(() => add('video', {src: at(PORT(video)), preload: 'auto'}));
quiet(() => add('object', {data: at(PORT(object))}));
quiet(() => add('embed', {src: at(PORT(embed))}));
quiet(() => { const a = add('a', {href: '#x', ping: at(PORT(ping))}); a.click(); });
quiet(() => { const f = add('form', {method: 'post', action: at(PORT(form)), target: 'n'}); add('iframe', {name: 'n'}); f.submit(); });
quiet(() => { add('img', {src: 'https://127.0.0.1:1/blocked'}); });
const rtc = (servers) => { const c = new RTCPeerConnection({iceServers: servers}); c.createDataChannel('x'); return c.createOffer().then((o) => c.setLocalDescription(o)); };
quiet(() => rtc([{urls: 'stun:127.0.0.1:PORT(stun)'}]));
quiet(() => rtc([{urls: 'turn:127.0.0.1:PORT(turn)?transport=tcp', username: 'x', credential: 'x'}]));
quiet(() => { const f = add('iframe', {}); const c = new f.contentWindow.RTCPeerConnection({iceServers: [{urls: 'turn:127.0.0.1:PORT(turn)?transport=tcp', username: 'x', credential: 'x'}]}); c.createDataChannel('x'); return c.createOffer().then((o) => c.setLocalDescription(o)); });
setTimeout(() => fetch('/done', {method: 'POST', body: 'x'}), 4000);
</script>`

// TestAPageGetsNoLocalNetwork: in a real browser, a page and the headers of
// its server try each way to another port of the device over https, web
// sockets, frames, hints, reports and WebRTC. None makes a connection through
// the preview. The same page without the preview makes them, so the tries are
// real ones. The browser holds the page to its origin as the web view of the
// phone does (mygo.PageOptions.OnlyOrigins). The phone takes WebRTC from the
// page, and Chromium keeps it from the network here.
func TestAPageGetsNoLocalNetwork(t *testing.T) {
	p := startProbes(t, localProbes)
	page, done := p.fill(localPage), make(chan string, 1)
	r := start(t, func(w http.ResponseWriter, req *http.Request) {
		switch req.URL.Path {
		case "/":
			h := w.Header()
			h.Set("Content-Type", "text/html")
			h.Add("Link", p.fill("<https://127.0.0.1:PORT(header-preconnect)>; rel=preconnect"))
			h.Set("Content-Security-Policy", p.fill("img-src 'self' https://127.0.0.1:PORT(image) https://127.0.0.1:PORT(icon); report-uri https://127.0.0.1:PORT(report-uri)/r"))
			h.Set("Content-Security-Policy-Report-Only", p.fill("img-src 'none'; report-to away"))
			h.Set("Reporting-Endpoints", p.fill(`away="https://127.0.0.1:PORT(report-to)/r"`))
			h.Set("Speculation-Rules", `"/rules"`)
			_, _ = io.WriteString(w, page)
		case "/rules":
			w.Header().Set("Content-Type", "application/speculationrules+json")
			_, _ = io.WriteString(w, p.fill(`{"prefetch":[{"source":"list","urls":["https://127.0.0.1:PORT(header-speculation)/s"],"eagerness":"immediate"}]}`))
		case "/redirect":
			http.Redirect(w, req, p.fill("https://127.0.0.1:PORT(iframe-redirect)/x"), http.StatusFound)
		case "/done":
			done <- ""
		default:
			http.NotFound(w, req)
		}
	})
	_ = browse(t, r.g.Open("/"), done, held(r.g.Origin())...)
	time.Sleep(200 * time.Millisecond)
	if got := p.taken(); len(got) != 0 {
		t.Errorf("the page made connections by %q", got)
	}
	_ = browse(t, "http://127.0.0.1:"+strconv.Itoa(r.port)+"/", done)
	got := p.taken()
	t.Logf("without the preview: %q", got)
	if len(got) < 20 {
		t.Errorf("the page without the preview made only %d of %d kinds of connection, so the tries prove little", len(got), len(localProbes))
	}
}

func held(origin string) []string {
	return []string{"--webrtc-ip-handling-policy=disable_non_proxied_udp", "--proxy-server=127.0.0.1:1", "--proxy-bypass-list=<-loopback>;" + strings.TrimPrefix(origin, "http://")}
}
