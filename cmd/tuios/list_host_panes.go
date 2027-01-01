package main

import (
	"context"
	"encoding/json"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/federation"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

const hostsLastRows = 200 * time.Millisecond

type hostPanes struct {
	at    int
	host  string
	panes []listedPane
	errs  []listError
	late  bool
}

type hostListing struct {
	hosts []string
	done  chan hostPanes
	by    time.Time
}

func askHostPanes(conn *daemonclient.Redialer, foreground bool, text int, by time.Time) (*hostListing, []listError) {
	l := &hostListing{by: by}
	raw, err := callHosts(conn, "list-host-sessions", map[string]any{}, min(time.Until(by), hostsKnownLimit))
	if err != nil {
		return l, []listError{{Error: explainVerbError("list-host-sessions", err).Error()}}
	}
	var errs []listError
	rows := rowsOf(raw)
	l.done = make(chan hostPanes, len(rows))
	for _, row := range rows {
		a := hostAnswerOf(row)
		if a.Host == federation.LocalHostName {
			continue
		}
		if !a.NoAnswer && (a.Error != "" || a.Stale) {
			errs = append(errs, a.listError())
			continue
		}
		at := len(l.hosts)
		l.hosts = append(l.hosts, a.Host)
		go func() {
			ctx, cancel := context.WithDeadline(context.Background(), by)
			defer cancel()
			h := panesOfHost(ctx, a.Host, row, foreground, text, by)
			h.at = at
			l.done <- h
		}()
	}
	return l, errs
}

func (a hostAnswer) listError() listError {
	if a.NoAnswer {
		return listError{Host: a.Host, Error: noAnswerYet, NoAnswer: true}
	}
	return listError{Host: a.Host, Error: hostTrouble(a.Status, a.Reason)}
}

func panesOfHost(ctx context.Context, host string, row json.RawMessage, foreground bool, text int, by time.Time) hostPanes {
	h := hostPanes{host: host}
	a := hostAnswerOf(row)
	if a.NoAnswer {
		row = askHostAgain("list-host-sessions", nil, host, row, by)
		a = hostAnswerOf(row)
	}
	if a.NoAnswer {
		h.late = true
		return h
	}
	var entry hostSessionsEntry
	if a.Error != "" || a.Stale || jsonx.Unmarshal(row, &entry) != nil {
		h.errs = []listError{a.listError()}
		return h
	}
	conn := &daemonclient.Redialer{Dial: func() (*session.VerbClient, error) {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		c, _, err := session.DialVerbClientThroughHost(host, version)
		if err != nil {
			return nil, err
		}
		context.AfterFunc(ctx, func() { _ = c.Close() })
		return c, nil
	}}
	defer conn.Close()
	names := make([]string, len(entry.Sessions))
	for i, s := range entry.Sessions {
		names[i] = s.Name
	}
	h.panes, h.errs = listSessionPanes(ctx, conn, host, names, foreground, text)
	h.late = ctx.Err() != nil
	return h
}

func (l *hostListing) each(inOrder bool, show func(hostPanes)) {
	got := make([]*hostPanes, len(l.hosts))
	stop := time.NewTimer(time.Until(l.by) + hostsLastRows)
	defer stop.Stop()
wait:
	for range l.hosts {
		select {
		case h := <-l.done:
			got[h.at] = &h
			if !inOrder {
				show(h)
			}
		case <-stop.C:
			break wait
		}
	}
	for i, host := range l.hosts {
		switch {
		case got[i] == nil:
			show(hostPanes{host: host, late: true})
		case inOrder:
			show(*got[i])
		}
	}
}
