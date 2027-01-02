package main

import (
	"bufio"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/rexclient"
	"tuios.dev/cell"
	"tuios.dev/ui"
	"tuios.dev/ui/hit"
	"tuios.dev/ui/token"
)

type rexCaller struct {
	Client    string `json:"client_id"`
	Principal struct{ Kind string }
}

type rexMessage struct {
	Type, Method, Token, Dir, Action, Flavor string
	Options                                  rexFileOptions
	Args                                     struct{ Receipt string }
	ID, Seq                                  int
	Revision                                 int    `json:"api_revision"`
	Min                                      int    `json:"api_min_revision"`
	Endpoint                                 string `json:"data_endpoint"`
	Block                                    string `json:"block_id"`
	Stream                                   int    `json:"stream_id"`
	Size                                     rexclient.Size
	Caller                                   rexCaller
	Event                                    struct {
		Type    string
		Payload struct {
			ID     int
			Result struct {
				Text, Reason string
				IDs          []string
			}
		}
	}
}

type rexPlugin struct {
	out                    *os.File
	socket                 string
	views                  map[string]*rexBlockView
	feed                   chan func()
	rexItems, panes, items []*rexQuestion
	sources                *rexSources
	agents                 []*rexQuestion
	waiting                int
	problem                string
}

type rexBlockView struct {
	doc                       *rexDocument
	bold, dim, accent, active uint16
	*rexPlugin
	theme                                                          *token.Fitted
	colors                                                         [3]token.RGB
	line, panel, muted, selectedRow, good, bad, key, code, literal uint16
	receipt                                                        *rexQuestion
	sent                                                           string
	page                                                           int
	id, selected, note                                             string
	stream                                                         net.Conn
	streamID                                                       int
	sending                                                        bool
	frame                                                          *ui.Frame
	encoder                                                        *cell.Encoder
	output                                                         []byte
	index, choice, scroll, seq                                     int
	pending                                                        *rexQuestion
	answer                                                         rexAnswer
}

type rexMove struct{ method, title, keys string }

var rexMoves = []rexMove{
	{"next", "Next question", "j down"}, {"previous", "Previous question", "k up"},
	{"forward", "Next answer", "right tab"}, {"back", "Previous answer", "left shift+tab"},
	{"answer", "Send answer", "enter"}, {"refresh", "Refresh Inbox", "r"},
	{"more", "Scroll down", "pagedown"}, {"less", "Scroll up", "pageup"},
	{"comment", "Comment on this line", "c"}, {"notes", "Go to the next note", "n"}, {"author", "Choose the plan author", "a"},
}

func init() {
	for i := 1; i <= 9; i++ {
		n := strconv.Itoa(i)
		rexMoves = append(rexMoves, rexMove{"answer_" + n, "Choose answer " + n, n})
	}
}

func (p *rexPlugin) send(m map[string]any) error {
	data, err := jsonx.Marshal(m)
	if err == nil {
		_, err = p.out.Write(append(data, '\n'))
	}
	return err
}

func (p *rexPlugin) welcome() error {
	methods := map[string]any{}
	var keys []map[string]any
	for _, m := range rexMoves {
		methods[m.method] = map[string]any{"actions": []map[string]any{{"name": m.method, "title": m.title}}}
		for _, k := range strings.Fields(m.keys) {
			keys = append(keys, map[string]any{"key": k, "action": m.method})
		}
	}
	flavor := map[string]any{"name": "inbox", "title": "tuios Inbox", "description": "Read and answer questions from agents.", "ui": []string{"terminal"}, "bound_actions": true}
	methods["read_note"] = map[string]any{"description": "Acknowledge a review note."}
	plan := rexFileFlavor("plan", "Plan", "Read a plan and comment on a line.")
	tml := rexFileFlavor("tml", "TML", "Run a TML file.")
	flavors := []map[string]any{flavor, plan, tml}
	for _, panel := range rexPanels {
		flavors = append(flavors, panel.flavor())
	}
	creator := map[string]any{"name": "dev.tuios", "title": "tuios", "description": "tuios blocks", "flavors": flavors, "api": map[string]any{"methods": methods, "keys": keys}}
	return p.send(map[string]any{"type": "welcome", "api_revision": 77, "version": version, "creators": []map[string]any{creator}})
}

var (
	rexOutside = "Rex starts this command for its blocks. Open a tuios block in Rex."
	rexTooOld  = "This version of Rex cannot show tuios blocks. Update Rex."
)

func runRexBlocks() error {
	a, b, _ := strings.Cut(os.Getenv("REX_PLUGIN_PIPES"), ",")
	i, _ := strconv.Atoi(a)
	o, _ := strconv.Atoi(b)
	if i < 3 || o < 3 || i == o {
		return errors.New(rexOutside)
	}
	protectRexPipes(i, o)
	input := bufio.NewReader(os.NewFile(uintptr(i), "Rex input"))
	p := &rexPlugin{out: os.NewFile(uintptr(o), "Rex output"), views: map[string]*rexBlockView{}, feed: make(chan func())}
	messages := make(chan rexMessage)
	go func() {
		defer close(messages)
		for {
			line, err := input.ReadBytes('\n')
			var m rexMessage
			if err != nil || jsonx.Unmarshal(line, &m) != nil {
				return
			}
			messages <- m
		}
	}()
	defer func() {
		for _, v := range p.views {
			if v.doc != nil {
				v.closeDocument()
			}
		}
	}()
	for {
		select {
		case fn := <-p.feed:
			fn()
		case m, ok := <-messages:
			if !ok {
				return io.EOF
			}
			if m.Type == "shutdown" {
				return p.send(map[string]any{"type": "bye", "reason": "shutdown"})
			}
			if err := p.handle(m); err != nil {
				return err
			}
		}
	}
}

func (p *rexPlugin) handle(m rexMessage) error {
	v := p.views[m.Block]
	switch m.Type {
	case "hello":
		if m.Revision < 77 || m.Min > 77 {
			return errors.New(rexTooOld)
		}
		p.socket = m.Endpoint
		return p.welcome()
	case "block.restore", "block.create":
		v = &rexBlockView{rexPlugin: p, id: m.Block}
		p.views[m.Block] = v
		if m.Flavor != "inbox" {
			v.openDocument(m)
		}
		if m.Type == "block.restore" {
			s, _ := os.ReadFile(filepath.Join(m.Dir, "selection"))
			v.selected = string(s)
		}
		v.reconcile()
		if p.sources == nil && p.needsAgents() {
			p.refresh()
		}
	case "block.event":
		if err := p.send(map[string]any{"type": "ack", "block_id": m.Block, "seq": m.Seq}); err != nil {
			return err
		}
		if v != nil && m.Event.Type == "api_response" {
			v.confirm(m)
		}
		return nil
	case "ack":
		return nil
	case "block.snapshot":
		if v != nil && v.doc != nil {
			return v.snapshot(m)
		}
		if v != nil {
			if err := os.WriteFile(filepath.Join(m.Dir, "selection"), []byte(v.selected), 0600); err != nil {
				return err
			}
		}
	case "terminal.open":
		if v != nil {
			if err := v.open(m); err != nil {
				return err
			}
		}
	case "block.call":
		if m.Method == "read_note" && v != nil && v.doc != nil {
			v.ackNote(m.Args.Receipt)
		}
		if m.Method != "read_note" && v != nil && (m.Action == m.Method || v.doc == nil && !strings.HasPrefix(m.Method, "answer")) {
			v.move(m.Method, m.Caller)
		}
	case "block.close":
		if v != nil && v.doc != nil {
			v.closeDocument()
		}
		if v != nil && v.stream != nil {
			_ = v.stream.Close()
			v.stream = nil
		}
		delete(p.views, m.Block)
		if p.sources != nil && !p.needsAgents() {
			close(p.sources.stop)
			p.sources = nil
			p.rexItems, p.panes, p.items, p.agents = nil, nil, nil, nil
		}
	case "data.cancel":
		if v != nil && v.stream != nil && m.Stream == v.streamID {
			_ = v.stream.Close()
			v.stream = nil
		}
	}
	if m.ID != 0 {
		return p.send(map[string]any{"type": "reply", "id": m.ID})
	}
	return nil
}

func (v *rexBlockView) open(m rexMessage) error {
	tokenBytes, err := base64.RawURLEncoding.DecodeString(m.Token)
	if err != nil {
		return err
	}
	c, err := net.Dial("unix", v.socket)
	if err != nil {
		return err
	}
	if v.stream != nil {
		_ = v.stream.Close()
	}
	v.stream = c
	v.streamID = m.Stream
	if _, err = c.Write(append([]byte{1}, tokenBytes...)); err != nil {
		return err
	}
	v.output = append(v.output[:0], "\x1b[?1049;2004;1000;1006;2031h\x1b[?25;7l\x1b[?996n"...)
	v.resize(m.Size.Columns, m.Size.Rows)
	go v.read(c, m.Stream)
	return nil
}

func (v *rexBlockView) resize(w, h int) {
	if v.colors[2] == (token.RGB{}) {
		v.colors = [3]token.RGB{token.Hex("#e1e4ed"), token.Hex("#191c25"), token.Hex("#93baff")}
		v.fit()
	}
	v.encoder = cell.NewEncoder(cell.CapSync | cell.CapBCE)
	v.frame = ui.NewFrame(w, h, v.theme)
	v.draw()
}

func (v *rexBlockView) read(c net.Conn, id int) {
	r := bufio.NewReader(c)
	var caller rexCaller
	var head [5]byte
	for {
		if _, err := io.ReadFull(r, head[:]); err != nil {
			break
		}
		data := make([]byte, binary.BigEndian.Uint32(head[1:]))
		if _, err := io.ReadFull(r, data); err != nil {
			break
		}
		switch head[0] {
		case 4:
			caller = rexCaller{}
			if len(data) > 1 && data[0] == 1 {
				_ = jsonx.Unmarshal(data[1:], &caller)
			}
		case 1, 2, 5:
			kind, from := head[0], caller
			v.feed <- func() {
				if v.stream == c {
					v.input(kind, data, from)
				}
			}
		}
	}
	_ = c.Close()
	v.feed <- func() {
		if v.stream == c {
			v.stream = nil
			v.frame = nil
			v.encoder = nil
		}
		_ = v.send(map[string]any{"type": "data.closed", "block_id": v.id, "stream_id": id, "code": 0})
	}
}

func (v *rexBlockView) input(kind byte, data []byte, from rexCaller) {
	switch kind {
	case 2:
		if len(data) == 16 {
			v.resize(int(binary.BigEndian.Uint32(data)), int(binary.BigEndian.Uint32(data[4:])))
		}
	case 5:
		if v.isTML() {
			return
		}
		var a struct{ Actions []struct{ Method string } }
		if jsonx.Unmarshal(data, &a) == nil && len(a.Actions) > 0 {
			v.move(a.Actions[0].Method, from)
		}
	case 1:
		if v.colorReply(data) {
			return
		}
		if v.isTML() {
			if from.Client != "" {
				v.tmlInput(data)
			}
			return
		}
		if len(data) < 9 || data[0] != 27 || data[len(data)-1] != 'M' {
			return
		}
		var btn, x, y int
		if n, _ := fmt.Sscanf(string(data), "\x1b[<%d;%d;%d", &btn, &x, &y); n != 3 || string(data) != "\x1b[<"+strconv.Itoa(btn)+";"+strconv.Itoa(x)+";"+strconv.Itoa(y)+"M" {
			return
		}
		switch btn {
		case 64:
			v.move("previous", from)
		case 65:
			v.move("next", from)
		case 0:
			r, ok := v.frame.Hits.At(x-1, y-1)
			if !ok {
				return
			}
			switch r.Kind {
			case hit.Row:
				if v.doc != nil {
					if v.doc.asking != "" || v.sending {
						return
					}
					v.note = ""
					v.doc.Line = r.Index
					if t, ok := v.doc.panel.(*rexTurns); ok {
						t.diff = nil
						v.doc.request()
					}
					v.scroll = 0
				} else {
					v.selectItem(r.Index)
				}
				v.draw()
			case hit.Button:
				v.choice = r.Index
				v.move("answer", from)
			case hit.Area:
				if r.ID == 0 && r.Index >= 0 && r.Index < len(rexMoves) {
					v.move(rexMoves[r.Index].method, from)
				}
			}
		}
	}
}

func (v *rexBlockView) showReceipt(q *rexQuestion, a rexAnswer) {
	v.receipt = q
	v.sent = a.label
	if a.action == "text" {
		v.sent = a.value
	}
	time.AfterFunc(1600*time.Millisecond, func() {
		v.feed <- func() {
			if v.receipt == q {
				v.receipt = nil
				v.reconcile()
				v.draw()
			}
		}
	})
}

func (v *rexBlockView) selectItem(i int) {
	v.index = i
	v.selected = v.items[i].id
	v.choice = 0
	v.scroll = 0
	v.note = ""
}

func (v *rexBlockView) move(method string, from rexCaller) {
	if v.isTML() {
		return
	}
	if v.doc != nil {
		if v.doc.panel != nil {
			if !v.sending && v.doc.asking == "" {
				v.note = ""
				v.doc.panel.move(v, method, from)
				v.draw()
			}
			return
		}
		v.documentMove(method, from)
		return
	}
	if method == "refresh" {
		v.refresh()
		return
	}
	n := len(v.items)
	if n == 0 {
		return
	}
	v.note = ""
	if v.receipt != nil {
		v.receipt = nil
		v.reconcile()
		v.draw()
		return
	}
	if num, ok := strings.CutPrefix(method, "answer_"); ok {
		i, _ := strconv.Atoi(num)
		if i < 1 || i > len(v.items[v.index].answers) {
			return
		}
		v.choice = i - 1
		method = "answer"
	}
	switch method {
	case "previous":
		v.selectItem((v.index + n - 1) % n)
	case "next":
		v.selectItem((v.index + 1) % n)
	case "forward", "back":
		count := max(1, len(v.items[v.index].answers))
		delta := 1
		if method == "back" {
			delta = -1
		}
		v.choice = (v.choice + count + delta) % count
	case "answer":
		v.ask(from)
	case "more":
		v.scroll += v.page
	case "less":
		v.scroll = max(0, v.scroll-v.page)
	}
	v.draw()
}
