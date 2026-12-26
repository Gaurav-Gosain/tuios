package session

import (
	"fmt"
	"strings"
	"time"
)

func (d *Daemon) mailFarNews(lead newsLead, lines []newsLine, relay *newsRelay, last bool) {
	ordered := make([]newsLine, 0, len(lines))
	facts := make([]newsFact, 0, len(lines))
	for _, finished := range []bool{false, true} {
		for i, line := range lines {
			if line.finished == finished {
				ordered = append(ordered, line)
				facts = append(facts, relay.Facts[i])
			}
		}
	}
	now := time.Now()
	for len(ordered) > 0 {
		n, subject, body := remoteNewsPart(ordered, now)
		part := *relay
		part.Facts = facts[:n:n]
		if len(body) > agentMsgMaxText {
			body = compactNews(ordered[:n], part.Facts, now)
		}
		d.mailFarLead(lead, subject, body, &part, last)
		ordered, facts = ordered[n:], facts[n:]
	}
}

func remoteNewsPart(lines []newsLine, now time.Time) (int, string, string) {
	const statusBudget = newsWordsMax + 96
	for n := min(len(lines), newsLinesMax); ; n-- {
		subject, body := formatNews(lines[:n], nil, now)
		size := len(body)
		for _, l := range lines[:n] {
			size += max(0, statusBudget-len(l.text))
		}
		if n == 1 || size <= agentMsgMaxText {
			return n, subject, body
		}
	}
}

func (r *newsRelay) formatRemote(lines []newsLine, unsent bool, now time.Time) (string, string) {
	if len(lines) > newsLinesMax+1 && !unsent {
		return "", ""
	}
	n := len(lines)
	var subject, body string
	if unsent {
		n, subject, body = remoteNewsPart(lines, now)
		ready := 0
		for i := range r.Facts {
			if !r.Facts[i].Deferred {
				ready++
				r.Facts[i].Deferred = ready > n
			}
		}
	} else {
		subject, body = formatNews(lines, nil, now)
	}
	if len(body) > agentMsgMaxText {
		r.compact = true
		body = compactNews(lines[:n], r.Facts, now)
	}
	return subject, body
}

func compactNews(lines []newsLine, facts []newsFact, now time.Time) string {
	var b strings.Builder
	writeNewsHeader(&b, now)
	for _, f := range facts {
		if f.Deferred {
			continue
		}
		fmt.Fprintf(&b, "\n- Window %s %s", f.Window, lines[0].text)
		lines = lines[1:]
	}
	b.WriteString("\nFind active agents with tuios list-agents --all-hosts.]")
	return b.String()
}
