package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"net"
	"reflect"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

type listFleet struct {
	sessions map[string][]map[string]any
	refuse   map[string]string
	cut      string
	waits    atomic.Int64
	wg       sync.WaitGroup
}

func (f *listFleet) answer(verb string, p map[string]any) any {
	name, _ := p["session"].(string)
	switch verb {
	case "list-windows":
		return map[string]any{"session_name": name, "focused_window_id": name + "-1", "windows": f.sessions[name]}
	case "session-info":
		return map[string]any{"session_name": name, "workspace_names": map[string]string{"1": "ws " + name}}
	}
	return map[string]any{"content": fmt.Sprintf("%v of %v\n%v %v\n\n", p["window"], name, p["source"], p["lines"])}
}

func (f *listFleet) dial() (*session.VerbClient, error) {
	near, far := net.Pipe()
	f.wg.Go(func() {
		defer func() { _ = far.Close() }()
		br := bufio.NewReader(far)
		for {
			if br.Buffered() == 0 {
				f.waits.Add(1)
			}
			line, err := br.ReadBytes('\n')
			if err != nil {
				return
			}
			var req struct {
				ID     int
				Verb   string
				Params map[string]any
			}
			if json.Unmarshal(line, &req) != nil {
				return
			}
			key := fmt.Sprint(req.Verb, " ", req.Params["session"], " ", req.Params["window"])
			if key == f.cut {
				f.cut = ""
				return
			}
			out := map[string]any{"id": req.ID, "result": f.answer(req.Verb, req.Params)}
			if code := f.refuse[key]; code != "" {
				out = map[string]any{"id": req.ID, "error": map[string]any{"code": code, "message": "no " + key}}
			}
			raw, _ := json.Marshal(out)
			if _, err := far.Write(append(raw, '\n')); err != nil {
				return
			}
		}
	})
	return daemonclient.New(near, nil), nil
}

func (f *listFleet) list(names []string, text int) ([]listedPane, []listError) {
	conn := &daemonclient.Redialer{Dial: f.dial}
	panes, errs := listSessionPanes(context.Background(), conn, "far", names, true, text)
	conn.Close()
	f.wg.Wait()
	return panes, errs
}

func (f *listFleet) listOneByOne(names []string, text int) ([]listedPane, []listError) {
	conn := &daemonclient.Redialer{Dial: f.dial}
	var panes []listedPane
	var errs []listError
	for _, name := range names {
		raw, err := conn.CallWithTimeout("list-windows", map[string]any{"session": name, "foreground": true}, listCallTimeout)
		if err != nil {
			errs = append(errs, listError{Host: "far", Session: name, Error: explainVerbError("list-windows", err).Error()})
			continue
		}
		var list listedSession
		_ = json.Unmarshal(raw, &list)
		ws := map[int]string{}
		if raw, err := conn.CallWithTimeout("session-info", map[string]any{"session": name}, listCallTimeout); err == nil {
			ws, _ = listWorkspaceNames(raw)
		}
		for _, p := range list.panes("far", name, ws) {
			if text > 0 {
				raw, err := conn.CallWithTimeout("capture-pane", map[string]any{"session": name, "window": p.WindowID, "source": "recent", "lines": text}, listCallTimeout)
				p.Text, p.TextError = listPaneText(raw, err, text)
			}
			panes = append(panes, p)
		}
	}
	conn.Close()
	f.wg.Wait()
	return panes, errs
}

func fleetOf(rng *rand.Rand, sessions, windows int) (*listFleet, []string) {
	f := &listFleet{sessions: map[string][]map[string]any{}, refuse: map[string]string{}}
	var names, keys []string
	for i := range sessions {
		name := fmt.Sprint("s", i)
		names = append(names, name)
		keys = append(keys, "list-windows "+name+" <nil>", "session-info "+name+" <nil>")
		for j := range rng.IntN(windows + 1) {
			id := fmt.Sprint(name, "-", j)
			f.sessions[name] = append(f.sessions[name], map[string]any{
				"window_id": id, "display_name": "w" + id, "workspace": 1 + rng.IntN(2), "scratch": rng.IntN(6) == 0,
				"agent_state": []string{"none", "working"}[rng.IntN(2)], "cwd": "/src/" + id,
			})
			keys = append(keys, "capture-pane "+name+" "+id)
		}
	}
	for range rng.IntN(4) {
		f.refuse[keys[rng.IntN(len(keys))]] = "session_not_found"
	}
	if rng.IntN(3) == 0 {
		f.cut = keys[rng.IntN(len(keys))]
	}
	return f, names
}

// TestListTogetherListsLikeOneByOne compares the listing with one that waits
// for each answer, with calls that are refused and a connection that is cut.
//
// The ways this can fail, written down first:
//   - an answer goes to another pane or session
//   - a refused call loses the calls after it
//   - a cut connection loses more than the call it cut
func TestListTogetherListsLikeOneByOne(t *testing.T) {
	for seed := range uint64(300) {
		text := int(seed % 3)
		f, names := fleetOf(rand.New(rand.NewPCG(seed, 5)), 1+int(seed%9), 20)
		wantPanes, wantErrs := f.listOneByOne(names, text)
		f, names = fleetOf(rand.New(rand.NewPCG(seed, 5)), 1+int(seed%9), 20)
		panes, errs := f.list(names, text)
		if len(panes) != len(wantPanes) || len(panes) > 0 && !reflect.DeepEqual(panes, wantPanes) || !reflect.DeepEqual(errs, wantErrs) {
			t.Fatalf("seed %d: got %v, %v, want %v, %v", seed, panes, errs, wantPanes, wantErrs)
		}
	}
}

// TestListTogetherWaitsLittle counts the times that the daemon waits for the
// next request. A call for each pane waits once for each.
func TestListTogetherWaitsLittle(t *testing.T) {
	f := &listFleet{sessions: map[string][]map[string]any{}}
	var names []string
	for i := range 10 {
		names = append(names, fmt.Sprint("s", i))
		for j := range 12 {
			f.sessions[names[i]] = append(f.sessions[names[i]], map[string]any{"window_id": fmt.Sprint(names[i], "-", j)})
		}
	}
	panes, errs := f.list(names, 5)
	if len(panes) != 120 || len(errs) != 0 {
		t.Fatalf("%d panes, errors %v", len(panes), errs)
	}
	if n := f.waits.Load(); n > 20 {
		t.Errorf("ASSERTION: the daemon waited %d times for the calls of 120 panes", n)
	}
}

// TestListTogetherGoesOnAfterAnUpgrade answers a call as a daemon does that a
// live upgrade replaces, and lists from the next daemon.
func TestListTogetherGoesOnAfterAnUpgrade(t *testing.T) {
	old := &listFleet{refuse: map[string]string{"list-windows b <nil>": session.ErrVerbUpgradeTryAgain}, cut: "list-windows c <nil>"}
	next := &listFleet{}
	conn := &daemonclient.Redialer{Dial: old.dial}
	if _, err := conn.CallWithTimeout("list-windows", map[string]any{"session": "x"}, listCallTimeout); err != nil {
		t.Fatal(err)
	}
	conn.Dial = next.dial
	got := map[int]error{}
	conn.CallEach("list-windows", []map[string]any{{"session": "a"}, {"session": "b"}, {"session": "c"}}, listCallTimeout, func(i int, _ json.RawMessage, err error) { got[i] = err })
	conn.Close()
	if len(got) != 3 || errors.Join(got[0], got[1], got[2]) != nil || next.waits.Load() == 0 {
		t.Fatalf("ASSERTION: the listing stopped at the upgrade: %v", got)
	}
}
