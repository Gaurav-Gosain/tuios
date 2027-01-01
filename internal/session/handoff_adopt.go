package session

import (
	"cmp"
	"context"
	"errors"
	"io"
	"maps"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"runtime/metrics"
	"slices"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/memtrim"
	"github.com/Gaurav-Gosain/tuios/internal/panescope"
	"github.com/Gaurav-Gosain/tuios/internal/procprio"
	"github.com/Gaurav-Gosain/tuios/internal/scrollclear"
	"github.com/Gaurav-Gosain/tuios/internal/units"
	"tuios.dev/vt"
)

// RunAdopted runs the daemon from the panes its previous image handed over on
// the descriptor fd, and blocks until shutdown.
//
// An adoption that fails, panics or hangs re-execs the binary the previous
// image ran, which adopts the panes as it wrote them. See adoptFallback.
func (d *Daemon) RunAdopted(fd int) error {
	InstallDaemonLogging(d.foreground, d.logFile)
	defer flushDaemonLog()
	LogBasic("Daemon %s adopting its predecessor's panes (pid %d)", d.version, os.Getpid())
	protectDaemon()
	handoffTestCrash(crashAtStart)
	kept, err := keptDescriptors()
	if err == nil {
		fd, err = keptAt(kept, fd)
	}
	if err != nil {
		LogError("Live upgrade: %v", err)
		return errfmt.Errorf("live upgrade: %w", err)
	}
	fb := &adoptFallback{manifestFD: fd}
	stopWatch := fb.watch(adoptWatchdogTimeout())
	err = d.adoptGuarded(fd, fb, kept)
	stopWatch()
	if err != nil {
		LogError("Live upgrade: adopting the panes failed: %v", err)
		if !fb.reexec(err) {
			select {}
		}
		return errfmt.Errorf("live upgrade: adopting the panes: %w", err)
	}
	<-d.ctx.Done()
	return d.shutdown()
}

func (d *Daemon) adoptGuarded(fd int, fb *adoptFallback, kept map[int]int) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = errfmt.Errorf("panic: %v\n%s", r, debug.Stack())
		}
	}()
	return d.adopt(fd, fb, kept)
}

func (d *Daemon) adopt(fd int, fb *adoptFallback, kept map[int]int) error {
	mf := adoptedFile(fd, "tuios-handoff")
	if mf == nil {
		return ErrHandoffUnsupported
	}
	fb.keep(mf)
	if _, err := mf.Seek(0, io.SeekStart); err != nil {
		return errfmt.Errorf("rewinding the manifest: %w", err)
	}
	m, err := readHandoffManifest(mf)
	if err != nil {
		return err
	}
	if err := m.remapKept(kept); err != nil {
		return err
	}
	fb.prepare(m)
	d.adoptKeeper(m.Daemon.Keeper, fb)
	if err := checkAdoptable(m); err != nil {
		return err
	}
	if err := handoffTestFailure(); err != nil {
		return err
	}

	socketPath := m.Daemon.SocketPath
	d.manager.SetSocketPath(socketPath)
	if len(m.Daemon.PaneTokenKey) > 0 {
		d.manager.paneTokenKey = m.Daemon.PaneTokenKey
		d.manager.paneProofs = m.Daemon.PaneProofs
	}
	d.events.restore(m.Daemon.Events)
	ids := make(map[string]string, len(m.Sessions))
	for _, s := range m.Sessions {
		ids[s.State.Name] = s.ID
	}
	d.agents.restore(m.Daemon.Mail, ids)
	d.restoreHolds(m.Daemon.Holds)
	queueNotices := m.Daemon.prepareLegacyQueue()
	d.restoreQueues(&m.Daemon)
	d.restoreBuffers(m.Daemon.Buffers)
	d.restoreWindowRecords(m.Daemon)
	listeners := map[string]net.Listener{}
	var inherited []*os.File
	for name, lfd := range m.Daemon.Listeners {
		f := adoptedFile(lfd, name)
		fb.keep(f)
		l, err := net.FileListener(f)
		if err != nil {
			return errfmt.Errorf("the %s socket: %w", name, err)
		}
		inherited = append(inherited, f)
		if ul, ok := l.(*net.UnixListener); ok {
			ul.SetUnlinkOnClose(false)
		}
		listeners[name] = l
	}
	if m.Daemon.FallbackFD >= 0 {
		f := adoptedFile(m.Daemon.FallbackFD, "tuios-prev")
		fb.keep(f)
		inherited = append(inherited, f)
	}
	if m.Daemon.LockFD >= 0 {
		lock := adoptedFile(m.Daemon.LockFD, startLockPath(socketPath))
		fb.keep(lock)
		d.startLock = lock
		d.writeStartOwner(socketPath)
	}

	d.listener = listeners["main"]
	d.linkListener = listeners["link"]
	d.linkHumanListener = listeners["link-human"]
	if err := claimListener(d.listener); err != nil {
		LogError("Live upgrade: claiming the socket: %v", err)
	}
	if err := d.writePidFile(); err != nil {
		LogError("Live upgrade: writing the pid file: %v", err)
	}
	if l := listeners["herdr"]; l != nil {
		d.serveHerdrOn(l, socketPath)
	}
	d.installAskpassLink(socketPath)
	d.initSSHAgent()
	d.initDisplayFollow()

	stats := m.Daemon.Stats
	stats.ManifestBytes = m.Size + stats.HistoryBytes
	lines := d.manager.scrollbackLines
	if lines <= 0 {
		lines = vt.DefaultScrollbackSize
	}
	colors := make(map[string]handoffReportColors, len(m.Sessions))
	for _, s := range m.Sessions {
		colors[s.ID] = s.ReportColors
	}
	terms, err := applyHandoffPanes(m.Panes, colors, lines, &stats, mf)
	if err != nil {
		return err
	}
	bySession := map[string][]adoptedPane{}
	for i, p := range m.Panes {
		bySession[p.Session] = append(bySession[p.Session], adoptedPane{rec: p, terminal: terms[i]})
	}
	d.adopting.Store(true)
	var (
		started []*PTY
		closes  []func()
	)
	for _, rec := range m.Sessions {
		ptys, exited, err := d.adoptSession(rec, bySession[rec.ID], fb)
		if err != nil {
			d.adopting.Store(false)
			return errfmt.Errorf("session %q: %w", rec.State.Name, err)
		}
		started = append(started, ptys...)
		closes = append(closes, exited...)
	}
	d.adopting.Store(false)
	handoffTestCrash(crashWhileAdopting)

	if !fb.disarm() {
		select {}
	}
	setProcessName(filepath.Base(os.Args[0]))
	d.readAccess(true)
	leaders := make([]int, 0, len(started))
	for _, p := range started {
		p.startPTY()
		if pid := p.ShellPID(); pid > 0 && !p.IsExited() {
			panescope.Place(pid, LogBasic)
			leaders = append(leaders, pid)
			if s := p.owner(); s != nil {
				if w, ok := findWindowStatePtr(s.GetState(), p.windowID); ok && w.PTYID == p.ID {
					s.limitChild(w)
				}
			}
		}
	}
	go procprio.Raise(leaders...)
	for _, closeWindow := range closes {
		closeWindow()
	}
	if stats.StoppedAt > 0 {
		stats.PausedMS = float64(time.Now().UnixNano()-stats.StoppedAt) / 1e6
	}
	stats.Fallback = os.Getenv(handoffFallbackEnv) != ""
	stats.Recovered = kept != nil
	_ = os.Unsetenv(handoffFallbackEnv)
	_ = os.Unsetenv(handoffKeptEnv)
	d.lastHandoff.Store(&stats)

	for _, h := range m.Daemon.FarHolds {
		d.remoteHolds.note(h.Window, remoteHold{host: h.Host, session: h.Session, id: h.ID}, true)
	}
	d.checkRestoredHolds()
	d.loadStores(&m.Daemon)
	d.syncInheritedSaves()
	for window, notice := range queueNotices {
		if sess := d.sessionHolding(window); sess != nil {
			if w, ok := findWindowStatePtr(sess.GetState(), window); ok {
				d.attention.openNotice(sess.Name(), w, notice)
			}
		}
	}
	d.prevMu.Lock()
	defer d.prevMu.Unlock()
	d.serve()
	d.plugins.refreshDock()
	go d.followRestoredTranscripts()
	d.resumeDelegations()
	d.resumeQueues()
	d.resumeKeptDrafts()
	d.continueResumes()
	for i, w := range m.Daemon.MailWakes {
		m.Daemon.MailWakes[i].SID = cmp.Or(w.SID, ids[w.Session])
	}
	d.restoreMailWakes(m.Daemon.MailWakes)
	d.resumeFinishes()
	state := "upgraded"
	if stats.Fallback {
		state = "fallback"
	}
	if stats.Recovered {
		state = "recovered"
	}
	d.events.publish(streamEvent{Type: EventDaemonUpgraded, Title: stats.From, Body: d.version, State: state})
	handoffTestCrash(crashServing)
	d.releaseKeeper()
	_ = mf.Close()
	for _, f := range inherited {
		_ = f.Close()
	}
	d.keepPrevBinaryLocked()
	removeOldCopies()
	LogBasic("Live upgrade: adopted %d sessions and %d panes from %s (paused %.0f ms, apply %.0f ms, peak heap in use %s)",
		len(m.Sessions), len(m.Panes), stats.From, stats.PausedMS, stats.ApplyMS, units.Bytes(int64(stats.ApplyPeakHeapInuse)))
	return nil
}

type adoptedPane struct {
	rec      handoffPane
	terminal vt.Terminal
}

const handoffGCPercent = 25

func applyHandoffPanes(panes []handoffPane, colors map[string]handoffReportColors, lines int, stats *HandoffStats, manifest io.ReaderAt) ([]vt.Terminal, error) {
	t0 := time.Now()
	stats.ApplyHeapStart = heapInuse()
	prevGC := debug.SetGCPercent(handoffGCPercent)
	stopSampling := sampleHeapInuse(&stats.ApplyPeakHeapInuse)
	terms := make([]vt.Terminal, len(panes))
	omitted := make([]int, len(panes))
	deadline := t0.Add(adoptWatchdogTimeout() / 2)
	err := forEachBounded(len(panes), min(runtime.GOMAXPROCS(0), 4), func(i int) error {
		t := vt.NewWithScrollback(panes[i].Width, panes[i].Height, lines)
		scrollclear.Apply(t)
		colors[panes[i].Session].applyTo(t)
		if st := panes[i].State; st != nil {
			if panes[i].History != nil && historyBudget() > 0 {
				panes[i].restoreHistory(manifest, t, lines, deadline)
			}
			panes[i].applyState(t)
			omitted[i] = max(0, st.ScrollbackLen-t.ScrollbackLen())
			panes[i].Live.vtSeq = st.Seq
			panes[i].State = nil
		}
		terms[i] = t
		return nil
	})
	stopSampling()
	for _, n := range omitted {
		stats.HistoryOmitted += int64(n)
	}
	if stats.HistoryOmitted > 0 {
		LogBasic("The live upgrade left out %d older history rows.", stats.HistoryOmitted)
	}
	stats.ApplyHeapEnd = heapInuse()
	debug.SetGCPercent(prevGC)
	stats.ApplyMS = msSince(t0)
	memtrim.Request()
	return terms, err
}

var heapInuseSamples = []string{"/memory/classes/heap/objects:bytes", "/memory/classes/heap/unused:bytes"}

func heapInuse() uint64 {
	samples := make([]metrics.Sample, len(heapInuseSamples))
	for i, name := range heapInuseSamples {
		samples[i].Name = name
	}
	metrics.Read(samples)
	return samples[0].Value.Uint64() + samples[1].Value.Uint64()
}

func sampleHeapInuse(peak *uint64) (stop func()) {
	read := func() {
		if n := heapInuse(); n > *peak {
			*peak = n
		}
	}
	done := make(chan struct{})
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		tick := time.NewTicker(2 * time.Millisecond)
		defer tick.Stop()
		for {
			read()
			select {
			case <-done:
				return
			case <-tick.C:
			}
		}
	}()
	return func() {
		close(done)
		<-finished
		read()
	}
}

func checkAdoptable(m *handoffManifest) error {
	if _, ok := m.Daemon.Listeners["main"]; !ok {
		return errors.New("the manifest names no main socket")
	}
	sessions := map[string]bool{}
	for _, s := range m.Sessions {
		if s.State.Name == "" {
			return errors.New("a session in the manifest has no name")
		}
		sessions[s.ID] = true
	}
	for _, p := range m.Panes {
		if !sessions[p.Session] {
			return errfmt.Errorf("pane %s names a session the manifest does not hold", shortID(p.ID))
		}
		if p.FD < 0 || p.Width <= 0 || p.Height <= 0 {
			return errfmt.Errorf("pane %s has no descriptor or size", shortID(p.ID))
		}
	}
	return nil
}

func (d *Daemon) adoptSession(rec handoffSession, panes []adoptedPane, fb *adoptFallback) ([]*PTY, []func(), error) {
	st := rec.State
	cleanResumeState(st)
	st.keepOldGrants()
	width, height := st.Width, st.Height
	if width <= 0 {
		width = 80
	}
	if height <= 0 {
		height = 24
	}
	cfg := &SessionConfig{restoreID: rec.ID, Space: st.Space, Rank: st.Rank}
	if rec.Created > 0 {
		cfg.restoreCreated = time.Unix(0, rec.Created)
	}
	if rec.LastActive > 0 {
		cfg.restoreActive = time.Unix(0, rec.LastActive)
	}
	sess, err := d.manager.CreateSession(st.Name, cfg, width, height)
	if err != nil {
		return nil, nil, err
	}
	sess.SetStartDir(rec.StartDir)
	for id, dir := range rec.WindowStartDirs {
		sess.noteStartDir(id, dir)
	}
	if rec.LastUsed > 0 {
		sess.setLastUsed(time.Unix(0, rec.LastUsed))
	}

	windows := make(map[string]WindowState, len(st.Windows))
	for i := range st.Windows {
		w := &st.Windows[i]
		w.AgentHarness = d.harnessNamed(w.AgentHarness)
		w.AgentSessionHarness = d.harnessNamed(w.AgentSessionHarness)
		if a := rec.Agents[w.ID]; a.SharedHarness != "" {
			a.SharedHarness = d.harnessNamed(a.SharedHarness)
			rec.Agents[w.ID] = a
		}
		windows[w.ID] = *w
	}
	sess.applyReportColors(rec.ReportColors.Bg, rec.ReportColors.Fg, rec.ReportColors.Palette)
	sessionID := sess.ID
	var (
		out    []*PTY
		closes []func()
	)
	for _, ap := range panes {
		p := ap.rec
		w := windows[p.Window]
		onExit := func(ptyID string) { d.notifyPTYClosed(sessionID, ptyID) }
		var closeWindow func(ptyID string)
		switch {
		case p.Agent != nil || p.KeepOpen:
		case p.CloseOnExit:
			closeWindow = func(ptyID string) { d.closeWindowOfPTY(sess, ptyID, false) }
		case w.Popup && !w.Scratch:
			closeWindow = func(ptyID string) { d.closeWindowOfPTY(sess, ptyID, true) }
		}
		if closeWindow != nil {
			onExit = func(ptyID string) {
				if d.notifyPTYClosed(sessionID, ptyID) {
					closeWindow(ptyID)
				}
			}
		}
		if d.paneProtocol(w.ID) != "" {
			exit, window := onExit, w.ID
			onExit = func(ptyID string) {
				d.protocolPTYExited(sess, window, ptyID)
				if exit != nil {
					exit(ptyID)
				}
			}
		}
		pty, err := sess.adoptPTY(p, w, onExit, ap.terminal)
		if err != nil {
			return nil, nil, errfmt.Errorf("pane %s: %w", shortID(p.ID), err)
		}
		fb.keep(pty.pty)
		out = append(out, pty)
		if sp := pty.offered.Load(); sp != nil {
			d.programOffers.put(p.Window, sp)
		}
		if p.Exited && (p.ExitSignal > 0 && w.AgentSessionID != "" || pty.staysOpen() && p.Agent != nil) {
			closes = append(closes, func() { d.keepEndedAgent(sess, pty, false) })
		} else if p.Exited && closeWindow != nil {
			closes = append(closes, func() { closeWindow(p.ID) })
		}
	}
	sess.adoptState(st, rec)
	for _, w := range st.Windows {
		if w.AgentState == AgentStateUnknown && w.AgentHarness == "antigravity" {
			if sum, ok := ProgramStatusSummary(w.ProgramStatus); ok && sum.Kind == "auth" {
				sess.applyProgramStatus(w.ID, w.PTYID, !d.agentsOff.Load(), d.agentMatcher.isHarnessID)
			}
		}
	}
	return out, closes, nil
}

func (s *Session) adoptPTY(rec handoffPane, w WindowState, onExit func(string), terminal vt.Terminal) (*PTY, error) {
	master, err := adoptMaster(rec.FD, rec.TTY)
	if err != nil {
		return nil, err
	}
	rawLog := newPTYLogger(rec.ID)
	s.ptysMu.Lock()
	defer s.ptysMu.Unlock()

	if s.config != nil && s.config.grants != nil && w.ID != "" {
		table := s.config.grants
		table.add(w.ID, rec.ID, s.Name(), table.rules().rights(birthAsk{asked: savedGrants(w.Grants)}))
		table.setLead(w.ID, savedLeadKinds(w.LeadAnswers))
		exit := onExit
		onExit = func(ptyID string) {
			table.remove(w.ID, ptyID)
			if exit != nil {
				exit(ptyID)
			}
		}
	}

	ctx, cancel := context.WithCancel(context.Background())
	sp := ptySpawn{windowID: w.ID, onExit: onExit, workspace: w.Workspace, keepOpen: rec.KeepOpen && !rec.Exited, direct: rec.Agent, closeOnExit: rec.CloseOnExit}
	pty := s.installPTY(ctx, cancel, rec.ID, master, nil, rec.Width, rec.Height, sp, terminal)
	pty.rawLog = rawLog
	pty.spawnW, pty.spawnH = rec.SpawnW, rec.SpawnH
	pty.streamMu.Lock()
	pty.askedW, pty.askedH = rec.AskedW, rec.AskedH
	pty.streamMu.Unlock()
	pty.restoreLive(rec.Live)
	if rec.Exited {
		if n := pty.keepOpen; n != nil {
			n.once.Do(func() { close(n.shown) })
			n.exitOnce.Do(func() { close(n.exit) })
		}
		pty.exitedMu.Lock()
		pty.exited, pty.exitCode, pty.exitedAt = true, rec.ExitCode, rec.ExitedAt
		pty.exitedMu.Unlock()
		pty.exitSignal.Store(int32(rec.ExitSignal)) //nolint:gosec // a signal number
	} else if rec.PID > 0 {
		pty.proc, _ = os.FindProcess(rec.PID)
		pty.procStart = processStart(pty.proc)
	}
	return pty, nil
}

func (s *Session) adoptState(st *SessionState, rec handoffSession) {
	s.transcripts.restore(rec.Transcripts, rec.PastTranscripts)
	s.stateMu.Lock()
	st.Name = s.Name()
	s.state = st
	s.publishTabKeys(st.WorkspaceTabKeys)
	now := quietTick(time.Now())
	for i, w := range st.Windows {
		a, ok := rec.Agents[w.ID]
		if !ok {
			continue
		}
		if t := a.Turn; t != nil {
			s.setTurnLocked(w.ID, agentTurn{since: t.Since, workEnd: t.WorkEnd, overJob: t.OverJob, counted: t.Counted, byJob: t.ByJob, none: t.None})
		}
		if a.Source != "" {
			claim := agentClaim{source: a.Source, harness: w.AgentHarness, auto: a.Auto, sawProcess: a.SawProcess}
			if clocks := a.Working; clocks != nil {
				st.Windows[i].AgentStateAt = clocks.StateAt
				claim.heardAt, claim.workAt = clocks.HeardAt, clocks.WorkAt
				claim.quietAt, claim.turnAt = min(now, clocks.QuietAt), min(now, clocks.TurnAt)
				if w.AgentState == AgentStateWorking && a.Source == AgentSourceReport {
					claim.command = clocks.Command.restore(claim.turnAt, now)
				}
			} else if w.AgentState == AgentStateWorking && w.AgentReason == "" && a.Source == AgentSourceReport {
				claim.quietAt = now
			}
			s.setAgentClaim(w.ID, claim)
		}
		if a.PID > 1 || a.Gone {
			if s.agentHarnessPIDs == nil {
				s.agentHarnessPIDs = make(map[string]harnessProc)
			}
			s.agentHarnessPIDs[w.ID] = a.restore()
		}
		if a.SharedOwner != "" {
			if s.agentSharedGuards == nil {
				s.agentSharedGuards = make(map[string]sharedGuard)
			}
			s.agentSharedGuards[w.ID] = sharedGuard{harness: a.SharedHarness, owner: a.SharedOwner, history: a.History}
		}
	}
	s.crew.adopt(rec.Crew, rec.CrewBegan, rec.CrewMarks)
	for id := range s.crew.starts() {
		if !hasWindow(st.Windows, id) {
			s.crew.takePane(id)
		}
	}
	s.completionSeen = maps.Clone(rec.CompletionSeen)
	s.returnTo = maps.Clone(rec.ReturnTo)
	s.strips = maps.Clone(rec.Strips)
	s.workspaceTrail = slices.Clone(rec.WorkspaceTrail)
	s.noteStateChangeLocked()
	s.stateMu.Unlock()
}

func (c handoffReportColors) applyTo(t vt.Terminal) {
	fg, bg := parseReportColor(c.Fg), parseReportColor(c.Bg)
	if fg != nil || bg != nil || c.Palette != "" {
		t.SetReportColors(fg, bg, parseReportPalette(c.Palette))
	}
}
