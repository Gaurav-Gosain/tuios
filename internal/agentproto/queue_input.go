package agentproto

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"strings"
	"time"
	"unicode/utf8"
)

// QueueTicketsFlag marks a Codex adapter that understands private queue frames.
// A retained older adapter can interpret the frame header as keyboard input.
const QueueTicketsFlag = "queue-tickets"

const queueDraftLifetime = 5 * time.Second

type queueDraft struct {
	ticket, text, thread string
	until                time.Time
}

func queueTicket(nonce, text string) string {
	sum := sha256.Sum256([]byte(nonce + "\n" + text))
	return "qs." + base64.RawURLEncoding.EncodeToString(sum[:])
}

func QueueInput(text string) (string, []byte) {
	nonce := rand.Text()
	header := "queue/" + nonce
	if len(header)+1+len(text) > maxPaste || strings.TrimSpace(text) == "" || !utf8.ValidString(text) || strings.ContainsAny(text, "\r\x1b") {
		return "", nil
	}
	return queueTicket(nonce, text), TurnInput(header, text)
}

func QueueSubmit(ticket string, check bool) []byte {
	if check {
		return TurnInput("check/"+ticket, "")
	}
	return TurnInput("submit/"+ticket, "")
}

func (s *Session) queueKey(ctx context.Context, k key, turns chan turnResult) bool {
	if k.kind != keySteer && k.kind != keyStop {
		return false
	}
	header, text, ok := strings.Cut(k.text, "\n")
	op, id, _ := strings.Cut(header, "/")
	if !ok || op != "queue" && op != "check" && op != "submit" {
		return false
	}
	s.drain()
	d := s.draft
	s.draft = nil
	if _, ok := s.Agent.(*Codex); !ok || !s.ready || s.conversation == "" || s.work != workNone || s.waiting || len(s.perms) > 0 || len(s.buf) > 0 || s.queued != "" || ctx.Err() != nil {
		return true
	}
	if op == "queue" {
		if k.kind != keySteer || id == "" || strings.TrimSpace(text) == "" {
			return true
		}
		d = &queueDraft{ticket: queueTicket(id, text), text: text, thread: s.conversation, until: time.Now().Add(queueDraftLifetime)}
	} else {
		if k.kind != keyStop || text != "" || d == nil || d.ticket != id || d.thread != s.conversation || !time.Now().Before(d.until) {
			return true
		}
		if op == "submit" {
			s.draft = d
			s.report("working", "", "", "")
			s.recordConversation()
			s.drain()
			intact := s.draft == d
			s.draft = nil
			if !intact || s.waiting || len(s.perms) != 0 || s.work != workNone {
				return true
			}
			if !time.Now().Before(d.until) {
				s.report("idle", "", "", "working")
				return true
			}
			s.launchTurn(ctx, d.text, turns, d.ticket)
			return true
		}
	}
	s.draft = d
	s.activity(Activity{Event: ActivityPrompt, State: "idle", Turn: &TurnRecord{Key: d.ticket, Conversation: d.thread, QueueDraft: op}})
	return true
}

func (p *keyParser) filterQueue(c byte, out *[]key) bool {
	if p.discard > 0 {
		if c == pasteEnd[p.discard-1] {
			p.discard++
			if p.discard > len(pasteEnd) {
				p.discard = 0
			}
		} else if c == '\x1b' {
			p.discard = 2
		} else {
			p.discard = 1
		}
		return true
	}
	if len(p.prefix) > 0 {
		test := append(p.prefix, c)
		for _, marker := range []string{steerStart + "queue/", stopTurn + "submit/", stopTurn + "check/"} {
			if strings.HasPrefix(marker, string(test)) {
				p.prefix = test
				if len(test) == len(marker) {
					p.prefix = p.prefix[:0]
					p.discard = 1
				}
				return true
			}
		}
		*out = p.decode(p.prefix, *out, false)
		p.prefix = p.prefix[:0]
	}
	if c == '\x1b' && (p.state != stGround || len(p.pending) > 0) {
		p.prefix = append(p.prefix, c)
		return true
	}
	return false
}
