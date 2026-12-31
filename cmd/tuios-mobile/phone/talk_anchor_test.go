package phone

import (
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

func TestConversationHeightWaitsForMessages(t *testing.T) {
	r := newTalk(t, 0, 1376, 1032, Hooks{})
	if h := r.a.ChatHeight(); h != 0 {
		t.Fatalf("height before opening the conversation is %g", h)
	}
	r.a.start(TabHome, readerAt)
	r.until("empty conversation", func() bool { return r.HasText("No messages yet.") })
	if h := r.a.ChatHeight(); h != 0 {
		t.Fatalf("height without a message list is %g", h)
	}
}

func TestConversationHeaderStaysInPlace(t *testing.T) {
	for _, reduce := range []bool{false, true} {
		r := openTalk(t, 90, 393, 852)
		r.SetPreferences(ui.Preferences{TextScale: 1, ReduceMotion: reduce})
		r.settle()
		frame := func() [4]ui.Rect {
			var at [4]ui.Rect
			for i, name := range []string{"reader", "Back", "Terminal", "Conversation menu"} {
				item, ok := r.AccessNamed(name)
				if !ok || item.Bounds.W == 0 {
					t.Fatalf("missing %s", name)
				}
				at[i] = item.Bounds
			}
			return at
		}
		start := frame()
		for _, delta := range []float32{-240, 100, -180, 600} {
			r.Scroll(ui.Point{X: 160, Y: 400}, 0, delta)
			for range 5 {
				r.Advance(16 * time.Millisecond)
				if got := frame(); got != start {
					t.Fatalf("header moved from %v to %v, reduced motion %v", start, got, reduce)
				}
			}
		}
	}
}

func TestJumpPreviewFitsTheConversation(t *testing.T) {
	for _, scale := range []float32{1, 2} {
		r := marked(t, 12)
		r.SetPreferences(ui.Preferences{TextScale: scale})
		r.settle()
		prev, ok := r.AccessNamed("Previous message of mine")
		if !ok {
			t.Fatal("missing marks")
		}
		r.FingerDown(ui.Point{X: prev.Bounds.X + 20, Y: prev.Bounds.Y + 4})
		r.settle()
		words, ok := r.Find("Message 1 of 12")
		if !ok || words.X < 0 || words.W < 100 || words.X+words.W > prev.Bounds.X {
			t.Errorf("preview at scale %g is %v", scale, words)
		}
		r.FingerCancel()
	}
}

func TestHelpersAndOutputKeepTheReadingPosition(t *testing.T) {
	r := openTalk(t, 90, 393, 852)
	r.scroll(-780)
	first, y := r.top()
	line, at := r.near()
	for i, n := range []int{9, 10, 15} {
		r.b.set(func(m *Machine) {
			m.State.Agents = slices.Clone(m.State.Agents)
			helpers := make([]dc.SubagentInfo, n)
			for j := range helpers {
				helpers[j] = dc.SubagentInfo{ID: strconv.Itoa(j), State: "running"}
			}
			m.State.Agents[0].SubagentList = helpers
		})
		r.b.grow(1)
		r.b.mark(uint64(i + 10))
		r.until("helpers and new output", func() bool {
			return len(r.a.helpersOf(readerAt)) == n && len(r.talk().conv.Entries) == 91+i
		})
		r.settle()
		r.wantAt("first line after new work", first, y)
		r.wantAt("line under the finger", line, at)
		if _, ok := r.AccessNamed("Jump to the latest message"); !ok {
			t.Fatal("new work took the reader to the end")
		}
	}
	r.tap("Jump to the latest message")
	r.until("the last reply", func() bool { return r.HasText(lineOf(93)) })
}

func TestReturnToAgentKeepsPlace(t *testing.T) {
	for _, size := range [][2]float32{{393, 852}, {1024, 768}} {
		r := openTalk(t, 90, size[0], size[1])
		r.x = size[0] / 2
		r.scroll(-967)
		line, y := r.near()
		r.a.OpenAlert(Row{Machine: "devbox", Agent: &r.b.m.State.Agents[1], State: "done"})
		r.settle()
		if r.a.talkHere() == r.talk() {
			t.Fatal("the other agent did not open")
		}
		r.a.OpenAlert(Row{Machine: "devbox", Agent: &r.b.m.State.Agents[0], State: dc.AgentIdle})
		r.settle()
		r.wantAt("after returning to the agent", line, y)
		if _, ok := r.AccessNamed("Jump to the latest message"); !ok {
			t.Fatal("Latest is missing after returning")
		}
		r.tap("Jump to the latest message")
		r.settle()
		if !r.talk().list.AtEnd() {
			t.Fatal("Latest did not return to the end")
		}
	}
}

func TestLatestCountKeepsItsCenter(t *testing.T) {
	for _, size := range [][2]float32{{393, 852}, {1024, 768}} {
		r := openTalk(t, 90, size[0], size[1])
		r.x = size[0] / 2
		r.scroll(-967)
		line, y := r.near()
		center := func() ui.Point {
			button, ok := r.AccessNamed("Jump to the latest message")
			if !ok {
				t.Fatal("missing Latest")
			}
			return button.Bounds.Center()
		}
		at := center()
		for i, n := range []int{9, 1} {
			r.b.grow(n)
			r.b.mark(uint64(9 + i))
			label := strconv.Itoa(9+i) + " new"
			r.until(label, func() bool { return r.HasText(label) })
			r.settle()
			r.wantAt(label, line, y)
			if got := center(); abs(got.X-at.X) > 0.5 || abs(got.Y-at.Y) > 0.5 {
				t.Fatalf("%s moved Latest from %v to %v", label, at, got)
			}
		}
	}
}
