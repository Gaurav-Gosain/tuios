package main

import (
	"bufio"
	"fmt"
	"log"
	"net"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/livecard"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

func demoCards() {
	begun := time.Now()
	type a struct {
		name, state, step string
		min               int
		kind              livecard.StepKind
		word, text        string
	}
	work := []a{{"billing-split", dc.AgentWorking, "", 12, livecard.Edit, "Edit", "split.go"}, {"docs-site", dc.AgentWorking, "", 4, livecard.Run, "Run", "make links"}, {"flaky-login", dc.AgentWorking, "", 1, livecard.Read, "Read", "session_test.go"},
		{"api-limits", dc.AgentWorking, "", 3, livecard.Search, "Search", "retry"}, {"ui-dark", dc.AgentWorking, "", 6, livecard.Edit, "Edit", "theme.css"}, {"db-index", dc.AgentWorking, "", 9, livecard.Run, "Run", "go test ./store"}, {"release", dc.AgentWorking, "", 2, livecard.Read, "Read", "CHANGELOG.md"}}
	with := func(n int, states ...string) []a {
		out := append([]a(nil), work[:n]...)
		for i, s := range states {
			out[i].state = s
		}
		return out
	}
	cases := []struct {
		name      string
		look      livecard.Look
		agents    []a
		ask, down bool
		rule      phone.LockRule
	}{
		{"task-work", livecard.Task, with(1), false, false, phone.LockRule{Show: phone.LockFull}},
		{"list-work", livecard.List, with(3), false, false, phone.LockRule{Show: phone.LockFull}},
		{"tilly-work", livecard.Tilly, with(1), false, false, phone.LockRule{Show: phone.LockFull}},
		{"task-asks", livecard.Task, with(3, dc.AgentNeedsInput), true, false, phone.LockRule{Show: phone.LockFull}},
		{"task-three", livecard.Task, with(3, dc.AgentNeedsInput), true, false, phone.LockRule{Show: phone.LockFull}},
		{"task-long", livecard.Task, with(3, dc.AgentNeedsInput), true, false, phone.LockRule{Show: phone.LockFull}},
		{"list-asks", livecard.List, with(3, dc.AgentNeedsInput), true, false, phone.LockRule{Show: phone.LockFull}},
		{"tilly-asks", livecard.Tilly, with(1, dc.AgentNeedsInput), true, false, phone.LockRule{Show: phone.LockFull}},
		{"task-done", livecard.Task, with(1, dc.AgentIdle), false, false, phone.LockRule{Show: phone.LockFull}},
		{"list-done", livecard.List, with(3, dc.AgentIdle, dc.AgentIdle), false, false, phone.LockRule{Show: phone.LockFull}},
		{"tilly-done", livecard.Tilly, with(1, dc.AgentIdle), false, false, phone.LockRule{Show: phone.LockFull}},
		{"task-lost", livecard.Task, with(1), false, true, phone.LockRule{Show: phone.LockFull}},
		{"list-seven", livecard.List, with(7), false, false, phone.LockRule{Show: phone.LockFull}},
		{"task-seven", livecard.Task, with(7), false, false, phone.LockRule{Show: phone.LockFull}},
		{"who-asks", livecard.Task, with(3, dc.AgentNeedsInput), true, false, phone.LockRule{}},
	}
	started := false
	l, err := net.Listen("tcp", "127.0.0.1:7391")
	if err != nil {
		log.Printf("CARD demo: %v", err)
		return
	}
	for {
		conn, err := l.Accept()
		if err != nil {
			return
		}
		want, _ := bufio.NewReader(conn).ReadString('\n')
		want = strings.TrimSpace(want)
		for _, c := range cases {
			if c.name != want {
				continue
			}
			var ags []dc.Agent
			var keys []phone.AgentKey
			facts := map[string]a{}
			for _, x := range c.agents {
				ags = append(ags, dc.Agent{Session: "web", Window: x.name, Name: x.name, State: x.state, Message: x.word + " " + x.text, StateAt: begun.Add(-time.Duration(x.min) * time.Minute).UnixNano()})
				keys = append(keys, phone.AgentKey{Machine: "devbox", Session: "web", Window: x.name})
				facts[x.name] = x
			}
			f := phone.CardFacts{Work: func(k phone.AgentKey) phone.Work {
				w := phone.Work{Known: true, Start: begun.Add(-30 * time.Minute).UnixMilli(), Say: "Rounding happens twice. I move it to one place and test old invoices.",
					Plan: &livecard.Plan{Done: 4, At: 5, Total: 7, Now: "write the tests"}, Changes: &livecard.Changes{Files: 6, Added: 128, Removed: 34}}
				if facts[k.Window].state == dc.AgentIdle {
					w.Say, w.Plan, w.Changes = "Split invoices now round one time only. All 214 tests pass.", &livecard.Plan{Done: 7, Total: 7}, &livecard.Changes{Files: 6, Added: 164, Removed: 51}
				}
				return w
			}}
			if c.ask {
				f.Ask = func(r phone.Row) *livecard.Ask {
					if r.State != dc.AgentNeedsInput {
						return nil
					}
					command := "git push origin billing-split"
					switch c.name {
					case "task-three":
						command = "go test ./internal/billing/... -run 'TestSplit|TestRound' -count=1 -timeout 10m -tags integration"
					case "task-long":
						command = "psql billing -c \"update invoices set total = round(total, 2) where split and month = '2026-11'\" && curl -X POST https://billing.example.com/refresh?all=true && rm -rf ./cache/invoices ./cache/totals ./cache/splits"
					}
					return &livecard.Ask{ID: "demo", Kind: "approval", Short: "asks to run a command", Words: "Run this command?", Command: command, Shell: true, May: []string{livecard.Allow, livecard.Deny}}
				}
			}
			card := phone.LiveCardOf([]phone.Machine{{Name: "devbox", State: appui.State{Up: !c.down, Agents: ags}}}, keys, livecard.Lines(), time.Local, f).Card(c.look, c.rule, false)
			card.Urgent = true
			if c.ask {
				card.Alert = &livecard.Alert{Title: card.Title, Body: card.Body}
			}
			var err error
			if !started {
				err = livecard.Start(card)
				started = err == nil
			} else {
				err = livecard.Update(card)
			}
			log.Printf("CARD %s %v", c.name, err)
			fmt.Fprintf(conn, "%s %v\n", c.name, err)
		}
		_ = conn.Close()
	}
}
