package app

import (
	"fmt"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/harness"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

var approvalCommands = map[string]string{
	"long":  "echo " + strings.Repeat("x", 137) + "END",
	"lines": "cat <<EOF\n    print(42)\nEOF",
	"emoji": "echo \U0001f600 END",
}

func approvalView(t *testing.T, view, cmd string, w, h int) *OS {
	t.Helper()
	it := heldApproval("1", "r1", session.ApprovalOnce, session.ApprovalDeny)
	it.Summary = "approve Bash: " + cmd
	if view == "peek" {
		it.RequestID = ""
	}
	m, _ := approvalsOS(t, it)
	m.Width, m.Height = w, h
	if view == "list" {
		m.Inbox.ck.listMode = "list"
		m.Inbox.ck.zoom = true
		m.Inbox.ck.region = ckRegionList
	} else if w < ckOneColumn {
		m.Inbox.threads.open = true
	}
	if view == "peek" {
		pk := &session.PromptPeek{Found: true, Blocked: true, Answerable: true, PromptID: "p1", Kind: harness.PromptKindApproval, Lines: strings.Split(cmd, "\n"), Actions: []string{harness.ActionApprove, harness.ActionDeny}}
		m.Inbox.Peek = &inboxPeek{Item: it, Peek: pk}
	}
	m.cockpitTouch()
	return m
}

func TestApprovalOnScreen(t *testing.T) {
	var sizes [][2]int
	for _, w := range []int{40, 60, 80, 120, 200} {
		for _, h := range []int{10, 11, 12, 13, 14, 15, 16, 18, 20, 24, 50} {
			sizes = append(sizes, [2]int{w, h})
		}
	}
	for _, view := range []string{"card", "list", "peek"} {
		for _, size := range sizes {
			w, h := size[0], size[1]
			for name, cmd := range approvalCommands {
				t.Run(fmt.Sprintf("%s/%dx%d/%s", view, w, h, name), func(t *testing.T) {
					m := approvalView(t, view, cmd, w, h)
					screen := drawn(m)
					settleShown(m)
					flat := strings.NewReplacer(" ", "", "\n", "", "▌", "", "│", "", "┃", "").Replace(screen)
					full := strings.Contains(flat, strings.Join(strings.Fields(cmd), ""))
					if name == "lines" && full && !strings.Contains(screen, "    print(42)") {
						t.Error("lost the indentation")
					}
					if name == "emoji" && w >= 80 && (h >= 24 || view == "peek" && h >= 14) && !full {
						t.Errorf("missing emoji command")
					}
					offered := strings.Contains(screen, "a allow")
					if view == "card" {
						offered = offered || strings.Contains(screen, "Allow once")
					}
					if view == "peek" {
						offered = strings.Contains(strings.Join(strings.Fields(screen), " "), "a approve")
						m.InboxPeekKey(harness.ActionApprove, "")
					} else {
						m.InboxNumber(1)
					}
					open := m.InboxConfirmOpen() || m.InboxPeekAskOpen()
					if offered != full || open != full {
						t.Errorf("full %v, offered %v, confirmation %v", full, offered, open)
					}
					if open {
						confirm := drawn(m)
						if !strings.Contains(confirm, "cancel") {
							t.Error("missing confirmation hint")
						}
						if view == "peek" {
							if m.InboxPeekAskKey("enter") == nil {
								t.Error("lost the command on confirmation")
							}
						} else if m.InboxConfirmKey("enter") == nil {
							t.Error("lost the command on confirmation")
						}
					}
				})
			}
		}
	}
}

func TestApprovalResize(t *testing.T) {
	for _, size := range [][2]int{{40, 24}, {60, 12}, {80, 24}, {200, 50}} {
		m := approvalView(t, "card", approvalCommands["long"], 80, 24)
		drawn(m)
		settleShown(m)
		m.InboxNumber(1)
		if !m.InboxConfirmOpen() {
			t.Fatal("no confirmation on the full card")
		}
		m.Width, m.Height = size[0], size[1]
		if size[0] == 80 {
			m.Inbox.ck.listMode = "list"
			m.Inbox.ck.zoom = true
		}
		m.cockpitTouch()
		screen := drawn(m)
		open := m.InboxConfirmOpen()
		if m.InboxConfirmKey("enter") != nil || open {
			t.Errorf("stale confirmation at %v", size)
		}
		if strings.Contains(screen, "Press enter to allow") {
			t.Errorf("stale confirmation text at %v", size)
		}
		if size[0] < 80 && strings.Contains(screen, "a allow") {
			t.Errorf("stale hint at %v", size)
		}
		m.InboxNumber(1)
		if m.InboxConfirmOpen() {
			t.Errorf("used the previous frame at %v", size)
		}
	}
}

func TestApprovalHidden(t *testing.T) {
	for _, r := range []rune{'\u200b', '\u202e', '\r', '\u2066'} {
		m := approvalView(t, "card", "echo "+string(r)+"END", 80, 24)
		screen := drawn(m)
		settleShown(m)
		m.InboxNumber(1)
		if strings.Contains(screen, "Allow once") || strings.Contains(screen, "a allow") || m.InboxConfirmOpen() {
			t.Errorf("offered approval with %U", r)
		}
	}
}

func TestApprovalResizeBeforeRedraw(t *testing.T) {
	for _, view := range []string{"card", "list", "peek"} {
		m := approvalView(t, view, approvalCommands["emoji"], 80, 24)
		drawn(m)
		settleShown(m)
		if view == "peek" {
			m.InboxPeekKey(harness.ActionApprove, "")
		} else {
			m.InboxNumber(1)
		}
		if !m.InboxConfirmOpen() && !m.InboxPeekAskOpen() {
			t.Fatalf("%s did not offer the visible command", view)
		}
		m.Height = 8
		if m.InboxConfirmKey("enter") != nil || m.InboxPeekAskKey("enter") != nil {
			t.Errorf("%s answered after a resize", view)
		}
	}
}

func TestApprovalHiddenPeek(t *testing.T) {
	m := approvalView(t, "peek", "echo text", 80, 24)
	pk := m.Inbox.Peek.Peek
	pk.Partial = true
	pk.Actions = append(pk.Actions, harness.ActionChoose)
	pk.Options = []harness.Option{{N: 1, Label: "Yes"}}
	screen := drawn(m)
	m.InboxPeekKey(harness.ActionChoose, "1")
	if strings.Contains(screen, "choose") || m.InboxPeekAskOpen() || m.InboxAnswer(harness.ActionApprove, "") != nil {
		t.Fatal("the peek offered an incomplete command")
	}
}

func TestApprovalOnScreenDirectMenu(t *testing.T) {
	for _, cmd := range []string{approvalCommands["emoji"], "echo \u200bEND"} {
		it := heldApproval("1", "")
		it.Summary = "approve Bash: " + cmd
		m, _ := approvalsOS(t, it)
		pk := &session.PromptPeek{Found: true, Answerable: true, PromptID: "p", Harness: "antigravity", Kind: harness.PromptKindApproval,
			Actions: []string{harness.ActionApprove, harness.ActionDeny}, Detail: []string{cmd}}
		m.Inbox.approvals.question = inboxQuestionView{itemID: it.ID, summary: it.Summary, peek: pk}
		m.cockpitTouch()
		screen := drawn(m)
		action, _ := m.CockpitAnswerLetter("a")
		want := cmd == approvalCommands["emoji"]
		if strings.Contains(screen, cmd) != want || strings.Contains(screen, "Allow once") != want || (action != nil) != want {
			t.Errorf("incorrect actions for %q:\n%s", cmd, screen)
		}
	}
}
