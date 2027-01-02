package session

import (
	"encoding/json"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"tuios.dev/progstatus"
	"tuios.dev/vt"
)

var handoffFields = []struct {
	live    any
	carried string
	left    map[string]string
}{
	{PTY{}, `ID windowID pty proc procStart terminal width height output outputSeq resizeMarks exited exitCode exitedAt exitSignal
		keepOpen closeOnExit askedW askedH spawnW spawnH vtSeq vtResizes line offered humanKeyAt humanDraftAt
		ownText ownTextAt keptDraft lastOutput progStatus resume title iconName place marks shell kittyReplay`, map[string]string{
		"a lock, a channel, a timer or a callback, made new": `largeSlot largeSlotOnce inputMu reap gate readMu resumed respMu termCloseMu vtQueueMu vtQueueCond vtDone ctx cancel
			terminalMu outputMu subscribersMu paceWake exitedMu exitedCh resumeMu vtWriteChan hasFocus streamMu
			leaseTimer winsizeMu winsizeTimer vtChanged onExit exitedAlone emit draftWatch screenSettleMu screenSettle
			screenLook outputFlushMu outputFlushTimer outputFlush progStatusOriginMu progStatusApplyMu signInTimer rawLog`,
		"belongs to a client, which attaches again": `outputTaps subscribers subscriberCount hiddenStreams resizeSeq pictures paneMarks leases noClients zoomed leadOwner leaseAt
			cellWidth cellHeight graphicsAt gfx`,
		"counts or paces the output of this process": `largeSince unbroadcast reads framesSkipped streamsCut framed framedLogAt framesSent framesPaced
			framesUnpaced holding holdSpent holds holdsRanOut heldNanos terminalTook spentAt framesRead spentFrames
			pacingReportAt pacingReported outputTick textClock lastAgentProbe lastScreenScan lastDetectScan detectSkips
			spawnedAt winsizeWritten winsizeKeep faultNotices chunkGroup progStatusDirty portHint cwdCheck probeTail
			probeJoin lastOutputEmit pendingOutputBytes outputFlushArmed screenLookSet settleArmed settleAt
			respRunning respPending`,
		"settled by the upgrade before it writes": `deliveryHold quiesced termClosed frozen frozenW frozenH frozenCellW frozenCellH winsizeHeld heldWidth
			heldHeight winsizeClosed vtClosed closedLive replaced screenStopped termClosePending vtPending vtDraining vtCloseDone`,
		"read again from the pane, the config or the session":       "vtSize sessionID home host cmd debug ownShell expectsMarks statusSeen focusReporting sshOffer recording logging",
		"lost, and back with the next report of the program":        "answered boxSeen agentProgress lastProgress agentNotify progStatusOutside runClaim dnd result",
		"local fault history and the stopped state of the emulator": "vtFaults vtFrozen",
		"only names the cause of an end in the minute after it":     "limitHit",
		"a draft check for the old pane":                            "priorDraft stalledHint typedSeq stoppingTurn keepingDraft",
	}},
	{Session{}, `ID name startDir startDirs ptys reportBgHex reportFgHex reportBg reportFg reportPalHex reportPal state
		workspaceTrail returnTo strips crew tabKeys width height Created lastActive lastUsed agentClaims agentHarnessPIDs
		agentSharedGuards agentTurns completionSeen protocolPanes transcripts`, map[string]string{
		"a lock, a channel, a timer or a callback, made new": `agentPlacementMu listingLook worktreeLook fileClipMu agentDirsMu replacedPTYsMu attachMu optionApplyMu reportApplyMu persistMu ptysMu spawning zoomSyncMu
			cwdCacheMu stopResurrection stateMu afterUnlock exitedAloneMu recountMu wakes stateWake stateWakeMu
			eventSink eventSinkMu paneMarkSink stateSink stateSinkMu pushMu sizeMu activeMu config harnessNamedMu
			agentHoldTimer agentHoldMu idle jobEndMu jobEnds agentMetaPrune subagentPrune subagentFlush graphicsMu fed
			onRemotePane hostShown taskAuto taskOutcome exitWork`,
		"belongs to a client, which attaches again": `exclusiveSeq optionsWaiting reportsHeld reportHeld tuiClients viewers pushSeen refusedOrigin
			focusMovedVersion clientFocusMoved askedFocusMoved tabListed treeOps zoomOpAt stackOpAt focusIntent
			focusNeutral focusAskedBy movingWindow reserve layoutGen rectGen sizePolicy sizedBy kittyGraphics sixelGraphics
			graphicsKnown linkedViewer kittyAnimation sixelAdvertised kittyAdvertised broadcastFP broadcastFPSet
			deliveredSeq changeSeq snapSeq paneWaits signalHold`,
		"counts or paces the saves of this process": `savedVersion saveFailed noSync syncOwed again history discardHistory transientSave mustSave didSave
			savedWindows stateDirty saveStale saverWakes usedMarked liveFactsPushQueued liveFactsPushedAt`,
		"worked out again from the state and the panes": `warmNext places cwdCache cwdReadAt stopped renumberedAt existed hadPanes panesAt selfEmptied gaps
			closeUpPending exitedAlone offerProbe harnessNamed restoring`,
		"lost, and back with the next report of the agent": "agentDirs talked askShows agentSubagents subagentShownAt agentHolds completionAt",
		"lost": "preselect layoutCycle fileClip startingWindows replacedPTYs",
	}},
	{Daemon{}, `manager listener linkListener linkHumanListener herdrListener prev keeper lastHandoff events remoteHolds
		plugins agents attention holds log buffers queue queueDedup mailWake protocolPanes reviewNotes startLock paneCreators
		programOffers ends childWaits protoTurns leadMail replyHistory`, map[string]string{
		"a lock, a channel, a timer or a callback, made new": `slowCmds sigCh x11HoldsMu acceptWG handoffArgs handoffMu requests sessionOrderMu prevMu keeperMu ctx cancel
			clientsMu hostFocusMu readBudgetOnce peerConnsMu layoutMu pendingRequestsMu hooks agentHooks hostDial
			hostDialStreams hostSwitchesMu federationMu hostsWatcher configMu setLinkAllow pluginAsksMu notify
			hostedPanesMu approvalPeer hostedPeer hookStarts hookProc execGroupsMu toolBin dialFiles buffersOnce
			uploadsMu leadMailMu fanVerifyStageMu shipMu wg wgMu wgClosed shutdownOnce wakes agentsSwitchMu
			clock transcriptWatcher birthMu births settleWaits scopeOfPeer`,
		"read again from the config, the flags or the environment": `warmShells instance handoffRefusalWhy windowSize singleClient worktreePath sshAgent display agentAlerts
			hooksWaiting federation fleet federationProblems configPath pluginsWaiting dirEnv approvalsWaiting
			hostsWaiting limitsWaiting configUnread grantsWidenedAtStart linkPolicies linkTableNames awake rex rexDir respondFromShell approvals
			recapTests selfPID sharedProcess acpVersion checkpoints agentPresets replyMarkers mailCommands
			promptStallOverride pasteWaitOverride version disableAutoRestore foreground logFile agentStallTimeout cleanupEvery prPollEvery
			dispatchReady execTimeout askWait dropKeepAge dropKeepBytes hostHeartbeat hostHeartbeatTimeout
			hostCallTimeout silent agentDetectInterval agentMatcher agentsOff machineOfferOff taskAutoOff lifecycleOff
			agentMaxDepth machineCap attachLimit openedKeep newsRank resumeAgents rig`,
		"read again from its file": "dispatch outbox transfers conversations trustedRepos access olderRan stash linkKeys closedFile closedData asleep",
		"belongs to a connection, which ends": `x11Holds acceptPaused herdrConns clients hostRelays openConns openLinkConns openHerdrConns openPeerConns
			peerConns refusalsTold connRefusals connRefusedLog latest viewerLead attachCount pendingRequests hostedPanes
			hostedPanesShut askTurns linkFiles uploads bundles personBudget peerBudget slowLine prompts tml`,
		"a job that the upgrade waits for, refuses or ends": `execRunning adopting pipes recordings panePipes fanReserved fanVerifies setups execGroups paneJob verifies
			verifyPeers`,
		"worked out again": `auto pluginAsks reviewEngines turnMarks reviewEditCache prs attachSweep prLinks ports portWatch usage
			goneHooks oom pool crewMeter pendingResumes resumes delegates mailAsks standings`,
		"lost": `artifacts herdrSeqs herdrWorkspaceMeta herdrEvents activityReports pluginConfirm responds
			activity pastes reviewReverts shipAsks linkCuts cuts`,
	}},
	{agentEndTable{}, "deferred changed reports", map[string]string{
		"a lock, a timer or a callback, made new": "mu sending nextAlarm tell",
		"a batch that the upgrade flushes":        "leads batch batchAt closed",
		"lost":                                    "starting at reads closers limits",
	}},
	{childWaitTable{}, "waits count", map[string]string{
		"a lock, or the clock of the daemon": "mu clock",
	}},
	{childWait{}, "childWaitRecord", map[string]string{
		"a timer, made new for a wait that is paused": "pause",
	}},
	{replyHistory{}, "targets order", map[string]string{
		"a lock":                   "mu",
		"counted from the entries": "bytes",
	}},
	{protocolTurns{}, "panes", map[string]string{
		"active readers of this daemon": "changed",
		"a lock":                        "mu",
	}},
	{kittyReplayLog{}, "kittyReplayRecord kept bytes sixels", map[string]string{
		"set when the pane closes":          "closed",
		"a lock":                            "mu",
		"set again from the pane":           "elsewhere",
		"belongs to a client":               "pics",
		"counts the output of this process": "reads inflate",
	}},
	{kittyReplayEntry{}, "Body Image Place Cover Act Placeholder Sixel Alt Row Col", map[string]string{
		"given again in the order of the list": "seq",
	}},
	{shellTrack{}, "shellRecord", map[string]string{
		"a lock":                       "mu",
		"belongs to a run, which ends": "dropped implicit",
	}},
	{eventHub{}, "eventCounters ring ringStart", map[string]string{
		"a lock": "mu",
		"belongs to a client, which subscribes again": "subs outputSubs",
		"the size of this build":                      "ringCap",
	}},
	{placeRecord{}, "cwd branch announced elsewhere", map[string]string{
		"a callback":                         "onChange",
		"counts the changes of this process": "gen",
	}},
	{paneLine{}, "touched ended openAt escape", map[string]string{
		"a lock or a callback": "mu watch",
	}},
	{paneResume{}, "token rec last", map[string]string{
		"a lock or a timer": "mu gone",
	}},
	{resumeRecord{}, "pid start argv cwd dir uid", map[string]string{
		"a record with it is not written": "goneAt",
	}},
	{harnessProc{}, "pid start exe timed gone", nil},
	{agentQueues{}, "panes seq bytes typed total sent mailing", map[string]string{
		"a lock, a channel or a callback":         "mu beforeType beforeSend beforeWait idle log",
		"read again from the config":              "max rest quiet",
		"settled by the upgrade before it writes": "closed typing",
		"worked out again":                        "stamped questions",
	}},
	{queueOrigin{}, "kind window session hosted outside peer keyed conn", nil},
	{noticeMark{}, "id sid lease leaseTo leaseUntil whole", map[string]string{
		"a pending claim that the mail wake resolves": "claim",
	}},
	{queueEntry{}, "id text by from origin at state parts size typed asks restored conv sender expect submitted submissionUnknown", map[string]string{
		"made again by resumeQueues":              "recheck done unwatch client box checkDrop",
		"settled by the upgrade before it writes": "typing taken disabled",
		"carried with the mail, as a wake":        "mailWake claim",
		"proof of the draft in the old pane":      "retry",
		"rebuilt from the saved prompt position":  "delivery",
		"worked out again":                        "heldAt told waits waitAt asked smallN question marked skipped",
	}},
	{paneQueue{}, "session sid entries bytes", map[string]string{
		"made again by resumeQueues": "delivering timer surface watched",
		"worked out again":           "draftSince draftCount ownTries",
	}},
	{agentClaim{}, "source harness auto sawProcess heardAt workAt quietAt turnAt command", map[string]string{
		"lost, and back with the next report of the agent": `identity misses blocker leftPrompt prior event herdrAt herdrAnchors screenWins followScreen promptHold holdFg finishSince subagent`,
	}},
	{transcriptJoin{}, "windowID harness session format leaf reader exact owner", map[string]string{
		"a lock or a timer":                "activityMu docTimer debounce",
		"worked out again":                 "doc watched docSize docMod",
		"paces the events of this process": "activityCursor docEventAt missing announced",
	}},
	{conversationFile{}, "path harness format", nil},
	{agentTranscriptState{}, "joins past", map[string]string{
		"a lock":           "mu",
		"made new":         "watcher",
		"worked out again": "nextTry viewTry",
	}},
	{sharedGuard{}, "harness owner history", map[string]string{
		"lost, and back with the next report of the agent": "armedAt",
	}},
	{agentMailbox{}, "closed sid name msgs bytes evicted evictedUnread evictedUnreadGone evictedThread evictedOrder", map[string]string{
		"counts the sends of this process": "buckets",
	}},
	{agentBus{}, "deliveries boxes nextID noticed leaseSeq", map[string]string{
		"settled before the snapshot":   "pendingCloses closesDone",
		"a lock":                        "mu",
		"read again from its file":      "log archive",
		"a call that waits, which ends": "asks",
	}},
}

// TestEveryDaemonFieldIsCarriedOrNamed fails for a field that nobody decided
// about. A field left out of a live upgrade is empty after it, with no error.
// Carry the new field in its handoff record, or name it with the reason.
func TestEveryDaemonFieldIsCarriedOrNamed(t *testing.T) {
	for _, s := range handoffFields {
		typ := reflect.TypeOf(s.live)
		named := map[string]int{}
		for _, f := range strings.Fields(s.carried) {
			named[f]++
		}
		for _, fields := range s.left {
			for _, f := range strings.Fields(fields) {
				named[f]++
			}
		}
		for i := range typ.NumField() {
			name := typ.Field(i).Name
			if named[name] != 1 {
				t.Errorf("%s.%s is named %d times in handoffFields, want once: a live upgrade carries it, or it is left for a reason", typ.Name(), name, named[name])
			}
			delete(named, name)
		}
		for name := range named {
			t.Errorf("handoffFields names %s.%s, which is gone", typ.Name(), name)
		}
	}
	ev := reflect.TypeFor[streamEvent]()
	for i := range ev.NumField() {
		if f := ev.Field(i); !f.IsExported() && f.Name != "relayed" && f.Name != "encoded" && f.Name != "sameTitle" {
			t.Errorf("streamEvent.%s is unexported, so the ring's JSON drops it in a live upgrade; carry it in handoffEvents", f.Name)
		}
	}
	for _, v := range []any{shellRecord{}, shellCommandRecord{}, eventCounters{}, resizeMark{}, childWaitRecord{}, protocolHistory{}, protocolControls{}, sentPrompt{}, promptPosition{}, kittyReplayRecord{}} {
		typ := reflect.TypeOf(v)
		for i := range typ.NumField() {
			if f := typ.Field(i); !f.IsExported() {
				t.Errorf("%s.%s is unexported, so a live upgrade drops it", typ.Name(), f.Name)
			}
		}
	}
}

// TestHandoffRecordsComeBackWhole gives every field of a record a value,
// restores it and captures it again. A field that one side forgets differs.
func TestHandoffRecordsComeBackWhole(t *testing.T) {
	n := 0
	t.Run("pane", func(t *testing.T) {
		var in handoffLive
		fillRecord(reflect.ValueOf(&in).Elem(), &n)
		in.Line.Known = true
		in.Resume.Token = strings.Repeat("0a", 16)
		in.ProgStatus = []progstatus.Record{}
		in.Shell.LastExitZero, in.Shell.History[0].ExitZero = false, false
		p := &PTY{marks: vt.NewSemanticMarkerList(4)}
		defer p.kittyReplay.close()
		p.restoreLive(in)
		_, out := p.handoffCapture()
		sameRecord(t, in, out)
	})
	t.Run("events", func(t *testing.T) {
		var in handoffEvents
		fillRecord(reflect.ValueOf(&in).Elem(), &n)
		in.RelayedSeqs = []uint64{in.Ring[0].Seq}
		h := newEventHubSize(4)
		h.restore(in)
		sameRecord(t, in, h.handoffState())
	})
	t.Run("queue", func(t *testing.T) {
		var in handoffQueue
		fillRecord(reflect.ValueOf(&in).Elem(), &n)
		e := &in.Panes[0].Entries[0]
		e.SubmissionUnknown = false
		q := &agentQueues{}
		q.restore(in)
		sameRecord(t, in, q.handoffState())
		e.Submitted, e.SubmissionUnknown = nil, true
		q = &agentQueues{}
		q.restore(in)
		sameRecord(t, in, q.handoffState())
	})
	t.Run("buffers", func(t *testing.T) {
		var in handoffBuffers
		fillRecord(reflect.ValueOf(&in).Elem(), &n)
		d := &Daemon{}
		d.restoreBuffers(in)
		sameRecord(t, in, d.handoffBuffers())
	})
	t.Run("child waits", func(t *testing.T) {
		var in map[string]childWaitRecord
		fillRecord(reflect.ValueOf(&in).Elem(), &n)
		var waits childWaitTable
		waits.restore(in, func(string, *childPause) {})
		sameRecord(t, in, waits.handoffState())
	})
	t.Run("protocol turns", func(t *testing.T) {
		var in map[string]protocolHistory
		fillRecord(reflect.ValueOf(&in).Elem(), &n)
		var turns protocolTurns
		turns.restore(in)
		sameRecord(t, in, turns.handoffState())
	})
	t.Run("notices", func(t *testing.T) {
		var in handoffNotice
		fillRecord(reflect.ValueOf(&in).Elem(), &n)
		in.Session = ""
		b := newAgentBus()
		b.restore(handoffMail{Noticed: map[string]handoffNotice{"pane": in}}, nil)
		sameRecord(t, in, b.handoffState().Noticed["pane"])
	})
}

func sameRecord(t *testing.T, in, out any) {
	t.Helper()
	a, err := json.MarshalIndent(in, "", " ")
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.MarshalIndent(out, "", " ")
	if err != nil {
		t.Fatal(err)
	}
	want, got := strings.Split(string(a), "\n"), strings.Split(string(b), "\n")
	for _, l := range want {
		if !slices.Contains(got, l) {
			t.Errorf("went in and did not come back: %s", strings.TrimSpace(l))
		}
	}
	for _, l := range got {
		if !slices.Contains(want, l) {
			t.Errorf("came back and did not go in: %s", strings.TrimSpace(l))
		}
	}
}

func fillRecord(v reflect.Value, n *int) {
	*n++
	if v.Type() == reflect.TypeFor[json.RawMessage]() {
		v.SetBytes([]byte(strconv.Itoa(*n)))
		return
	}
	switch v.Kind() {
	case reflect.Bool:
		v.SetBool(true)
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		v.SetInt(int64(*n))
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		v.SetUint(uint64(*n % 200))
	case reflect.Float32, reflect.Float64:
		v.SetFloat(float64(*n))
	case reflect.String:
		v.SetString("text " + time.Duration(*n).String())
	case reflect.Pointer:
		v.Set(reflect.New(v.Type().Elem()))
		fillRecord(v.Elem(), n)
	case reflect.Slice:
		v.Set(reflect.MakeSlice(v.Type(), 1, 1))
		fillRecord(v.Index(0), n)
	case reflect.Array:
		for i := range v.Len() {
			fillRecord(v.Index(i), n)
		}
	case reflect.Map:
		key, val := reflect.New(v.Type().Key()).Elem(), reflect.New(v.Type().Elem()).Elem()
		fillRecord(key, n)
		fillRecord(val, n)
		v.Set(reflect.MakeMap(v.Type()))
		v.SetMapIndex(key, val)
	case reflect.Struct:
		if v.Type() == reflect.TypeFor[time.Time]() {
			v.Set(reflect.ValueOf(time.Unix(int64(*n), 0).UTC()))
			return
		}
		for i := range v.NumField() {
			if f := v.Field(i); f.CanSet() || v.Type().Field(i).Anonymous {
				fillRecord(f, n)
			}
		}
	}
}
