package session

import (
	"context"
	"encoding/json"
	"log"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

type awakeKeeper struct {
	mode      atomic.Value
	kick      chan struct{}
	settleReq chan chan struct{}
	count     func() int
	busy      func() int
	publish   func(streamEvent)
	push      func(awakeStatus)
	power     chan string
	probed    atomic.Bool

	mu      sync.Mutex
	hold    awakeHolder
	held    bool
	working int
	busyN   int
	source  string
	since   time.Time
	failure string
	cancel  context.CancelFunc
	done    chan struct{}
	lost    chan error

	busySince time.Time
	idleSince time.Time
	timer     *time.Timer
}

var (
	awakeTakeDelay    = 3 * time.Second
	awakeReleaseGrace = 15 * time.Second
)

func newAwakeKeeper(count, busy func() int, publish func(streamEvent)) *awakeKeeper {
	k := &awakeKeeper{
		kick: make(chan struct{}, 1), settleReq: make(chan chan struct{}),
		count: count, busy: busy, publish: publish,
		lost: make(chan error, 1), power: make(chan string, 1),
	}
	k.mode.Store(config.KeepAwakeOff)
	return k
}

func (k *awakeKeeper) Mode() string {
	m, _ := k.mode.Load().(string)
	return m
}

func (k *awakeKeeper) setMode(mode string) bool {
	mode = config.ResolveKeepAwake(mode)
	if k.Mode() == mode {
		return false
	}
	k.mode.Store(mode)
	k.mu.Lock()
	k.failure = ""
	k.mu.Unlock()
	k.probed.Store(false)
	k.poke()
	return true
}

func (k *awakeKeeper) agentEvent() {
	if k == nil {
		return
	}
	if m := k.Mode(); m != config.KeepAwakeAgents && m != config.KeepAwakeBusy {
		return
	}
	k.poke()
}

func (k *awakeKeeper) commandEvent() {
	if k == nil || k.Mode() != config.KeepAwakeBusy {
		return
	}
	k.poke()
}

func (k *awakeKeeper) poke() {
	select {
	case k.kick <- struct{}{}:
	default:
	}
}

func (k *awakeKeeper) start(ctx context.Context) {
	k.mu.Lock()
	if k.cancel != nil {
		k.mu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(ctx)
	k.cancel = cancel
	done := make(chan struct{})
	k.done = done
	k.mu.Unlock()
	k.poke()
	go func() {
		defer close(done)
		for {
			select {
			case <-ctx.Done():
				if k.timer != nil {
					k.timer.Stop()
				}
				k.apply(false, 0, 0)
				return
			case <-k.kick:
				k.sync()
			case reply := <-k.settleReq:
				k.sync()
				close(reply)
			case err := <-k.lost:
				k.holderLost(err)
			case src := <-k.power:
				k.powerChanged(src)
			}
		}
	}()
}

func (k *awakeKeeper) stop() {
	if k == nil {
		return
	}
	k.mu.Lock()
	cancel, done := k.cancel, k.done
	k.cancel, k.done = nil, nil
	k.mu.Unlock()
	if cancel == nil {
		return
	}
	cancel()
	<-done
}

func (k *awakeKeeper) settle() {
	k.mu.Lock()
	running := k.cancel != nil
	k.mu.Unlock()
	if !running {
		return
	}
	reply := make(chan struct{})
	select {
	case k.settleReq <- reply:
		<-reply
	case <-time.After(5 * time.Second):
	}
}

func (k *awakeKeeper) checkHolder() {
	if k.Mode() == config.KeepAwakeOff || k.probed.Swap(true) {
		return
	}
	err := k.hold.probe()
	if err == nil {
		return
	}
	k.mu.Lock()
	k.failure = err.Error()
	k.mu.Unlock()
	log.Printf("Keep awake: the machine cannot be kept awake: %v", err)
	k.announce()
}

func (k *awakeKeeper) sync() {
	k.checkHolder()
	working, busy := 0, 0
	want := false
	switch k.Mode() {
	case config.KeepAwakeOn:
		want = true
	case config.KeepAwakeAgents:
		working = k.count()
		want = working > 0
	case config.KeepAwakeBusy:
		working = k.count()
		if k.busy != nil {
			busy = k.busy()
		}
		want = k.settleBusy(busy > 0 || working > 0, time.Now())
	}
	if k.Mode() != config.KeepAwakeBusy {
		k.busySince, k.idleSince = time.Time{}, time.Time{}
	}
	k.apply(want, working, busy)
}

func (k *awakeKeeper) settleBusy(busy bool, now time.Time) bool {
	k.mu.Lock()
	held := k.held
	k.mu.Unlock()
	if busy {
		k.idleSince = time.Time{}
		if held {
			return true
		}
		if k.busySince.IsZero() {
			k.busySince = now
		}
		if wait := awakeTakeDelay - now.Sub(k.busySince); wait > 0 {
			k.after(wait)
			return false
		}
		return true
	}
	k.busySince = time.Time{}
	if !held {
		return false
	}
	if k.idleSince.IsZero() {
		k.idleSince = now
	}
	if wait := awakeReleaseGrace - now.Sub(k.idleSince); wait > 0 {
		k.after(wait)
		return true
	}
	return false
}

func (k *awakeKeeper) after(d time.Duration) {
	if k.timer != nil {
		k.timer.Stop()
	}
	k.timer = time.AfterFunc(d, k.poke)
}

func (k *awakeKeeper) apply(want bool, working, busy int) {
	k.mu.Lock()
	changed := working != k.working || busy != k.busyN
	k.working, k.busyN = working, busy
	if want == k.held || (want && k.failure != "") {
		k.mu.Unlock()
		if changed {
			k.announce()
		}
		return
	}
	if want {
		if err := k.hold.take(k.why(), k.lost, k.power); err != nil {
			k.failure = err.Error()
			k.mu.Unlock()
			log.Printf("Keep awake: the machine cannot be kept awake: %v", err)
			k.announce()
			return
		}
		k.held = true
		k.since = time.Now()
		k.source = awakePowerSource()
		k.mu.Unlock()
		LogBasic("Keep awake: holding the machine awake (%s)", k.Mode())
	} else {
		k.hold.release()
		k.held = false
		k.since = time.Time{}
		k.mu.Unlock()
		LogBasic("Keep awake: the machine can sleep again")
	}
	k.announce()
}

func (k *awakeKeeper) holderLost(err error) {
	k.mu.Lock()
	if !k.held {
		k.mu.Unlock()
		return
	}
	k.hold.release()
	k.held = false
	k.since = time.Time{}
	msg := "the hold ended on its own"
	if err != nil {
		msg = err.Error()
	}
	k.failure = msg
	k.mu.Unlock()
	log.Printf("Keep awake: %s. Set daemon.keep_awake again to try again", msg)
	k.announce()
}

func (k *awakeKeeper) powerChanged(src string) {
	k.mu.Lock()
	if !k.held || src == k.source {
		k.mu.Unlock()
		return
	}
	k.source = src
	k.mu.Unlock()
	LogBasic("Keep awake: the machine now runs on %s power", src)
	k.announce()
}

func (k *awakeKeeper) refreshPower() {
	k.mu.Lock()
	held := k.held
	k.mu.Unlock()
	if !held {
		return
	}
	src := awakePowerSource()
	k.mu.Lock()
	if k.held {
		k.source = src
	}
	k.mu.Unlock()
}

func (k *awakeKeeper) why() string {
	switch k.Mode() {
	case config.KeepAwakeOn:
		return "daemon.keep_awake is on"
	case config.KeepAwakeBusy:
		return "A pane is busy"
	}
	return "An agent works"
}

type awakeStatus struct {
	Mode    string    `json:"mode"`
	Held    bool      `json:"held"`
	Working int       `json:"working"`
	Busy    int       `json:"busy"`
	Method  string    `json:"method"`
	Error   string    `json:"error,omitempty"`
	Power   string    `json:"power,omitempty"`
	Since   time.Time `json:"since,omitzero"`
}

func (k *awakeKeeper) status() awakeStatus {
	k.mu.Lock()
	defer k.mu.Unlock()
	working, busy := k.working, k.busyN
	mode := k.Mode()
	if mode != config.KeepAwakeAgents && mode != config.KeepAwakeBusy {
		working = k.count()
	}
	return awakeStatus{
		Mode: mode, Held: k.held, Working: working, Busy: busy,
		Method: awakeMethod(), Error: k.failure, Power: k.source, Since: k.since,
	}
}

func (k *awakeKeeper) announce() {
	st := k.status()
	if k.push != nil {
		k.push(st)
	}
	if k.publish == nil {
		return
	}
	state := "released"
	if st.Held {
		state = "held"
	}
	ev := streamEvent{Type: EventKeepAwake, Mode: st.Mode, State: state, Working: &st.Working}
	if st.Error != "" {
		ev.Reason = st.Error
	}
	k.publish(ev)
}

func (d *Daemon) workingAgents() int {
	if d.agentsOff.Load() {
		return 0
	}
	n := 0
	for _, s := range d.manager.AllSessions() {
		n += s.workingLocalAgents()
	}
	return n
}

func (d *Daemon) busyPanes() int {
	n := 0
	agentsOn := !d.agentsOff.Load()
	for _, s := range d.manager.AllSessions() {
		n += s.busyLocalPanes(agentsOn)
	}
	return n
}

func (s *Session) busyLocalPanes(agentsOn bool) int {
	s.stateMu.RLock()
	ids := make([]string, 0, len(s.state.Windows))
	n := 0
	for i := range s.state.Windows {
		w := &s.state.Windows[i]
		if w.Host != "" {
			continue
		}
		if agentsOn && w.AgentState == AgentStateWorking {
			n++
			continue
		}
		ids = append(ids, w.PTYID)
	}
	s.stateMu.RUnlock()
	for _, id := range ids {
		if p := s.GetPTY(id); p != nil && !p.IsExited() && p.shell.running() {
			n++
		}
	}
	return n
}

func (s *Session) workingLocalAgents() int {
	s.stateMu.RLock()
	defer s.stateMu.RUnlock()
	n := 0
	for i := range s.state.Windows {
		w := &s.state.Windows[i]
		if w.AgentState == AgentStateWorking && w.Host == "" {
			n++
		}
	}
	return n
}

// SetKeepAwake applies [daemon] keep_awake. It only keeps the machine awake
// and widens nothing a pane may do, so a file change applies it in both
// directions.
func (d *Daemon) SetKeepAwake(mode string) {
	if d.awake.setMode(mode) {
		LogBasic("Keep awake is %s", d.awake.Mode())
		d.awake.announce()
	}
}

func (d *Daemon) verbGetKeepAwake(_ *connState, _ json.RawMessage) (any, *verbError) {
	d.awake.settle()
	d.awake.refreshPower()
	return keepAwakeResult(d.awake.status()), nil
}

func (d *Daemon) verbSetKeepAwake(_ *connState, params json.RawMessage) (any, *verbError) {
	var p struct {
		Mode string `json:"mode"`
	}
	if verr := decodeParams(params, &p); verr != nil {
		return nil, verr
	}
	mode := strings.TrimSpace(p.Mode)
	if !slices.Contains(config.KeepAwakeModes, mode) {
		return nil, hintedVerbError(ErrVerbInvalidParams, "mode must be off, busy, agents or on, not "+echoName(p.Mode), &VerbHint{
			Param:    "mode",
			Accepted: config.KeepAwakeModes,
		})
	}
	d.SetKeepAwake(mode)
	d.awake.settle()
	out := keepAwakeResult(d.awake.status())
	if err := saveKeepAwake(mode); err != nil {
		out["saved"] = false
		out["save_error"] = err.Error()
		log.Printf("Keep awake: config.toml was not written: %v", err)
	} else {
		out["saved"] = true
	}
	return out, nil
}

func saveKeepAwake(mode string) error {
	cfg, err := config.LoadUserConfig()
	if err != nil {
		return err
	}
	if cfg.Daemon.KeepAwake == mode {
		return nil
	}
	cfg.Daemon.KeepAwake = mode
	_, err = config.SaveUserConfig(cfg)
	return err
}

func keepAwakeResult(st awakeStatus) map[string]any {
	out := map[string]any{
		"type":    "keep_awake",
		"mode":    st.Mode,
		"held":    st.Held,
		"working": st.Working,
		"busy":    st.Busy,
		"method":  st.Method,
	}
	if st.Error != "" {
		out["error"] = st.Error
	}
	if st.Power != "" {
		out["power"] = st.Power
	}
	if !st.Since.IsZero() {
		out["since"] = st.Since.UTC().Format(time.RFC3339)
	}
	return out
}
