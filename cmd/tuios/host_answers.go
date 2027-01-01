package main

import (
	"encoding/json"
	"errors"
	"maps"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/federation"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/plural"
	"github.com/spf13/cobra"
)

const (
	noAnswerStatus  = 4
	noAnswerYet     = "no answer yet"
	hostsWaitLimit  = 3 * time.Second
	hostLinksLimit  = 2 * time.Second
	hostsKnownLimit = 100 * time.Millisecond
	hostsReplySlack = 2 * time.Second
)

var errNoAnswerYet = errors.New(noAnswerYet)

func (h hostReport) connecting() bool { return h.Status == string(federation.StatusConnecting) }

func askHostLinks(params map[string]any, wait time.Duration, jsonOutput bool) (json.RawMessage, error) {
	raw, _, err := askHostsOnce("list-hosts", params, wait, jsonOutput)
	return raw, err
}

type hostAnswer struct {
	Host      string `json:"host"`
	Status    string `json:"status"`
	Reason    string `json:"reason"`
	Error     string `json:"error"`
	Stale     bool   `json:"stale"`
	FetchedAt int64  `json:"fetched_at"`
	NoAnswer  bool   `json:"no_answer"`
}

func (a hostAnswer) trouble() string {
	if a.NoAnswer {
		return a.Host + ": " + noAnswerYet
	}
	return a.Host + ": " + hostTrouble(a.Status, a.Reason)
}

func addHostsWaitFlag(cmd *cobra.Command, wait *time.Duration) {
	cmd.Flags().DurationVar(wait, "timeout", 0, "With --all-hosts, wait this long for all the other machines together (default: 3s)")
}

func hostsWait(host string, asked time.Duration) time.Duration {
	if asked <= 0 && host == "" {
		return hostsWaitLimit
	}
	return asked
}

func hostRows(raw json.RawMessage) ([]json.RawMessage, error) {
	var res struct {
		Hosts []json.RawMessage `json:"hosts"`
	}
	if err := jsonx.Unmarshal(raw, &res); err != nil {
		return nil, errfmt.Errorf("failed to parse response: %w", err)
	}
	return res.Hosts, nil
}

func hostAnswerOf(row json.RawMessage) hostAnswer {
	var a hostAnswer
	_ = jsonx.Unmarshal(row, &a)
	return a
}

func askHostsOnce(verb string, params map[string]any, wait time.Duration, jsonOutput bool) (json.RawMessage, int, error) {
	if wait <= 0 {
		raw, err := localVerb(verb, params, 0, jsonOutput)
		return raw, lateHosts(raw), err
	}
	client, err := dialVerb()
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = client.Close() }()
	raw, err := callHosts(client, verb, params, wait)
	if err != nil {
		return nil, 0, reportVerbError(explainVerbError(verb, err), jsonOutput)
	}
	return raw, lateHosts(raw), nil
}

func callHosts(c daemonclient.Caller, verb string, params map[string]any, wait time.Duration) (json.RawMessage, error) {
	return daemonclient.CallWithin(c, verb, params, wait, listCallTimeout)
}

func askEveryHost(verb string, params map[string]any, wait time.Duration, show func(json.RawMessage) error) (late int, err error) {
	by := time.Now().Add(wait)
	_, one := params["host"]
	first := wait
	if !one {
		first = min(wait, hostsKnownLimit)
	}
	raw, _, err := askHostsOnce(verb, params, first, false)
	if err != nil {
		return 0, err
	}
	rows, err := hostRows(raw)
	if err != nil {
		return 0, err
	}
	answers, asked := make(chan json.RawMessage, len(rows)), 0
	for _, row := range rows {
		a := hostAnswerOf(row)
		if a.NoAnswer && !one {
			asked++
			go func() { answers <- askHostAgain(verb, params, a.Host, row, by) }()
			continue
		}
		if a.NoAnswer {
			late++
		}
		if err := show(row); err != nil {
			return late, err
		}
	}
	for range asked {
		row := <-answers
		if hostAnswerOf(row).NoAnswer {
			late++
		}
		if err := show(row); err != nil {
			return late, err
		}
	}
	return late, nil
}

func askHostAgain(verb string, params map[string]any, host string, known json.RawMessage, by time.Time) json.RawMessage {
	client, err := dialVerb()
	if err != nil {
		return known
	}
	defer func() { _ = client.Close() }()
	left := time.Until(by)
	ask := map[string]any{"host": host}
	maps.Copy(ask, params)
	raw, err := daemonclient.CallWithin(client, verb, ask, left, hostsReplySlack)
	if err != nil {
		return known
	}
	for _, row := range rowsOf(raw) {
		if hostAnswerOf(row).Host == host {
			return row
		}
	}
	return known
}

func rowsOf(raw json.RawMessage) []json.RawMessage {
	rows, _ := hostRows(raw)
	return rows
}

func lateHosts(raw json.RawMessage) int {
	late := 0
	for _, row := range rowsOf(raw) {
		if hostAnswerOf(row).NoAnswer {
			late++
		}
	}
	return late
}

func lateStatus(late int) error {
	if late == 0 {
		return nil
	}
	return &statusError{code: noAnswerStatus}
}

func lateNote(late int) string {
	if late == 0 {
		return ""
	}
	return " " + plural.Count(late, "host") + " " + plural.Word(late, "has", "have") + " not answered yet. Use --timeout to wait longer."
}
