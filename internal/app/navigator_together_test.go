package app

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"net"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

type navFleet struct {
	windows map[string][]map[string]any
	refuse  map[string]bool
	cut     string
	gone    bool
	dials   int
	waits   atomic.Int64
	wg      sync.WaitGroup
}

func (f *navFleet) dial() (*session.VerbClient, error) {
	f.dials++
	if f.gone && f.dials > 1 {
		return nil, errNavUnreachable
	}
	near, far := net.Pipe()
	f.wg.Go(func() {
		defer func() { _ = far.Close() }()
		br := bufio.NewReader(far)
		for {
			if br.Buffered() == 0 {
				f.waits.Add(1)
			}
			line, err := br.ReadBytes('\n')
			var req struct {
				ID     int
				Verb   string
				Params map[string]any
			}
			if err != nil || json.Unmarshal(line, &req) != nil {
				return
			}
			name, _ := req.Params["session"].(string)
			key := fmt.Sprint(req.Verb, " ", name, " ", req.Params["window"])
			if key == f.cut {
				f.cut = ""
				return
			}
			var result any
			switch req.Verb {
			case "list-windows":
				result = map[string]any{"focused_window_id": name + "-1", "shell": "/bin/" + name, "windows": f.windows[name]}
			case "session-info":
				result = map[string]any{"session_id": "id-" + name, "workspace_names": map[string]string{"2": "ws " + name}, "num_workspaces": 4, "current_workspace": 2}
			default:
				result = map[string]any{"content": fmt.Sprintf("%v of %v\n\x1b[31m%v %v\x1b[m\n", req.Params["window"], name, req.Params["source"], req.Params["lines"])}
			}
			out := map[string]any{"id": req.ID, "result": result}
			if f.refuse[key] {
				out = map[string]any{"id": req.ID, "error": map[string]any{"code": "session_not_found", "message": "no " + key}}
			}
			raw, _ := json.Marshal(out)
			if _, err := far.Write(append(raw, '\n')); err != nil {
				return
			}
		}
	})
	return daemonclient.New(near, nil), nil
}

func (f *navFleet) load(jobs []navSession, limit int) map[string]navSession {
	conn := &daemonclient.Redialer{Dial: f.dial}
	parser := newNavParser(navThemeInk())
	defer parser.Close()
	got := map[string]navSession{}
	navLoadMachine(context.Background(), conn, jobs, parser, func() bool { limit--; return limit >= 0 }, func(s navSession) {
		s.Panes = slices.Clone(s.Panes)
		got[s.key()] = s
	})
	conn.Close()
	f.wg.Wait()
	return got
}

func (f *navFleet) loadOneByOne(jobs []navSession, limit int) map[string]navSession {
	parser := newNavParser(navThemeInk())
	defer parser.Close()
	got := map[string]navSession{}
	c, _ := f.dial()
	call := func(verb string, params map[string]any) (raw json.RawMessage, err error) {
		raw, err = c.CallWithTimeout(verb, params, navCallTimeout)
		if err != nil && !strings.Contains(err.Error(), "session_not_found") {
			_ = c.Close()
			c, _ = f.dial()
		}
		return raw, err
	}
	for _, job := range jobs {
		s := navSession{Host: job.Host, Name: job.Name}
		if c == nil {
			s.Note = "Could not reach this machine"
			got[s.key()] = s
			continue
		}
		raw, err := call("list-windows", map[string]any{"session": s.Name})
		if err != nil || !s.readWindows(raw) {
			s.Note = "Could not read this session"
			got[s.key()] = s
			continue
		}
		if raw, err := call("session-info", map[string]any{"session": s.Name}); err == nil {
			s.readInfo(raw)
		}
		for i := range s.Panes {
			if limit--; limit < 0 {
				s.Panes[i].TextSkipped = true
				continue
			}
			raw, err := call("capture-pane", map[string]any{"session": s.Name, "window": s.Panes[i].ID, "source": "recent", "lines": navTextLines, "styled": true})
			if err != nil {
				continue
			}
			var res struct{ Content string }
			_ = json.Unmarshal(raw, &res)
			text, styled := parser.parse(res.Content, navTextLines)
			s.Panes[i].setText(text)
			s.Panes[i].Styled = styled
		}
		got[s.key()] = s
	}
	_ = c.Close()
	f.wg.Wait()
	return got
}

func navFleetOf(rng *rand.Rand, sessions, windows int) (*navFleet, []navSession) {
	f := &navFleet{windows: map[string][]map[string]any{}, refuse: map[string]bool{}}
	var jobs []navSession
	var keys []string
	for i := range sessions {
		name := fmt.Sprint("s", i)
		jobs = append(jobs, navSession{Host: []string{"", "far"}[rng.IntN(2)], Name: name})
		keys = append(keys, "list-windows "+name+" <nil>", "session-info "+name+" <nil>")
		for j := range rng.IntN(windows + 1) {
			id := fmt.Sprint(name, "-", j)
			f.windows[name] = append(f.windows[name], map[string]any{
				"window_id": id, "display_name": "w" + id, "workspace": 1 + rng.IntN(3), "scratch": rng.IntN(6) == 0,
				"agent_state": []string{"none", "working"}[rng.IntN(2)], "cwd": "/src/" + id,
			})
			keys = append(keys, "capture-pane "+name+" "+id)
		}
	}
	for range rng.IntN(4) {
		f.refuse[keys[rng.IntN(len(keys))]] = true
	}
	if rng.IntN(3) == 0 {
		f.cut = keys[rng.IntN(len(keys))]
	}
	return f, jobs
}

// TestNavigatorLoadsTogetherLikeOneByOne compares the session tree with one
// that waits for each answer, with calls that are refused, a connection that
// is cut, and a limit on the pane texts.
//
// The ways this can fail, written down first:
//   - an answer goes to another pane or session
//   - a refused call or a cut connection loses the sessions after it
//   - the limit skips other panes
func TestNavigatorLoadsTogetherLikeOneByOne(t *testing.T) {
	for seed := range uint64(200) {
		limit := 3 + int(seed%5)*30
		f, jobs := navFleetOf(rand.New(rand.NewPCG(seed, 7)), 1+int(seed%9), 14)
		want := f.loadOneByOne(jobs, limit)
		f, jobs = navFleetOf(rand.New(rand.NewPCG(seed, 7)), 1+int(seed%9), 14)
		if got := f.load(jobs, limit); !reflect.DeepEqual(got, want) {
			t.Fatalf("seed %d: got %+v\nwant %+v", seed, got, want)
		}
	}
}

// TestNavigatorLoadWaitsLittle counts the times that the machine waits for the
// next request, and checks the notes when the machine goes away.
func TestNavigatorLoadWaitsLittle(t *testing.T) {
	f := &navFleet{windows: map[string][]map[string]any{}}
	var jobs []navSession
	for i := range 10 {
		jobs = append(jobs, navSession{Host: "far", Name: fmt.Sprint("s", i)})
		for j := range 12 {
			f.windows[jobs[i].Name] = append(f.windows[jobs[i].Name], map[string]any{"window_id": fmt.Sprint(jobs[i].Name, "-", j)})
		}
	}
	got := f.load(jobs, 150)
	if len(got) != 10 || slices.ContainsFunc(jobs, func(j navSession) bool { s := got[j.key()]; return len(s.Panes) != 12 || len(s.Panes[11].Text) != 2 }) {
		t.Fatalf("got %+v", got)
	}
	if n := f.waits.Load(); n > 15 {
		t.Errorf("ASSERTION: the machine waited %d times for the calls of 120 panes", n)
	}
	f.gone, f.dials, f.cut = true, 0, "list-windows s4 <nil>"
	notes := map[string]int{}
	conn := &daemonclient.Redialer{Dial: f.dial}
	navLoadMachine(context.Background(), conn, jobs, nil, func() bool { return false }, func(s navSession) { notes[s.Note]++ })
	f.wg.Wait()
	if notes["Could not read this session"] != 1 || notes["Could not reach this machine"] != 5 || notes[""] != 4 {
		t.Errorf("ASSERTION: the notes are %v", notes)
	}
}
