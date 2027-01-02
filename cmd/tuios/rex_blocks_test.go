package main

import (
	"net"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/harness"
	"github.com/Gaurav-Gosain/tuios/internal/session"
	"tuios.dev/ui/hit"
)

type rexScreen struct{ net.Conn }

func (rexScreen) Write(p []byte) (int, error) { return len(p), nil }

func testInbox(w, h int) *rexBlockView {
	a := &rexQuestion{id: "one", name: "Index", message: "Rebuild the index?", source: "Rex / Books"}
	a.options([]string{"approve", "deny"}, nil, nil)
	b := &rexQuestion{id: "two", name: "Proof", message: "Which cover?", source: "Rex / Books"}
	b.options([]string{"text"}, nil, nil)
	a.state, b.state = "blocked", "blocked"
	p := &rexPlugin{waiting: 2, items: []*rexQuestion{a, b}}
	v := &rexBlockView{rexPlugin: p, stream: rexScreen{}}
	v.selectItem(0)
	v.resize(w, h)
	return v
}

func TestRexInboxLayout(t *testing.T) {
	for _, w := range []int{28, 40, 66, 83, 84, 160} {
		t.Run(strconv.Itoa(w), func(t *testing.T) {
			v := testInbox(w, 18)
			q := v.items[0]
			q.message = strings.Repeat("Wide 界  ", w)
			q.answers = nil
			q.options([]string{"choose", "text"}, []harness.Option{{N: 1, Label: strings.Repeat("Large ", 30)}, {N: 2, Label: "Small"}}, nil)
			for i := range q.answers {
				v.choice = i
				v.draw()
				if _, n := v.frame.Spills(); n != 0 {
					t.Fatalf("%d cells outside the frame", n)
				}
				found := false
				for _, r := range v.frame.Hits.Regions() {
					if r.Kind == hit.Button && r.Index == i {
						found = true
					}
				}
				if !found {
					t.Fatalf("Cannot click answer %d", i)
				}
			}
			v.input(1, []byte("\x1b[<0;6;17M"), rexCaller{})
			if v.selected != "two" {
				t.Fatal("The next button did not select the second question")
			}
			v.input(5, []byte(`{"actions":[{"method":"previous"}]}`), rexCaller{})
			if v.selected != "one" {
				t.Fatal("The previous key did not select the first question")
			}
			v.items[0], v.items[1] = v.items[1], v.items[0]
			v.reconcile()
			if v.index != 1 {
				t.Fatal("Selection changed when the questions moved")
			}
		})
	}
}

func TestRexInboxAuthority(t *testing.T) {
	v := testInbox(40, 18)
	from := rexCaller{Client: "app"}
	from.Principal.Kind = "peer"
	for _, s := range []string{"\r", "\x1b[200~\x1b[<0;6;17M\x1b[201~", "\x1b[<0;6;17m", "\x1b[<0;6;17M\r"} {
		v.input(1, []byte(s), from)
		if v.pending != nil || v.index != 0 {
			t.Fatalf("Unexpected action for %q", s)
		}
	}
	v.items[0].pane = &session.AttentionItem{}
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()
	v.out = w
	v.move("answer_2", from)
	if v.pending != v.items[0] || v.sending || v.answer.action != "deny" {
		t.Fatal("A tuios reply must wait for confirmation in the app")
	}
	v.seq = 2
	m := rexMessage{}
	m.Event.Payload.ID = 1
	v.confirm(m)
	if v.pending == nil {
		t.Fatal("A previous request canceled the new one")
	}
	m.Event.Payload.ID = 2
	m.Event.Payload.Result.Reason = "cancelled"
	v.confirm(m)
	if v.pending != nil || v.sending {
		t.Fatal("Cancel left an active answer")
	}
}

func TestRexInboxPlainText(t *testing.T) {
	q := (&rexQuestion{name: "\x1b[2J", message: "\u202ehello\n", answers: []rexAnswer{{label: "Y\r\n"}}}).clean()
	if strings.ContainsAny(q.name+q.message+q.answers[0].label, "\u202e\x1b\r\n") {
		t.Fatal("Unsafe text in Inbox")
	}
}

func BenchmarkRexInbox(b *testing.B) {
	for _, w := range []int{40, 80, 160} {
		b.Run(strconv.Itoa(w), func(b *testing.B) {
			v := testInbox(w, 24)
			b.ReportAllocs()
			for b.Loop() {
				v.move("next", rexCaller{})
			}
		})
	}
}

func BenchmarkRexInboxClear(b *testing.B) {
	for _, w := range []int{40, 80, 160} {
		b.Run(strconv.Itoa(w), func(b *testing.B) {
			buf := testInbox(w, 24).frame.Buf
			b.SetBytes(int64(len(buf.Cells) * 8))
			for b.Loop() {
				buf.Clear()
			}
		})
	}
}
