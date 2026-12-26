# Live handoff: upgrading the daemon without killing pane processes

Status: implemented as PR 2 to PR 5 on the branch `feat/live-handoff-impl`; section 7 lists where the implementation departs from this spec. Local issue draft for discussion with the maintainer. Every architectural claim cites `path:line` at commit `b676cc47`. Every number marked measured comes from a probe in `docs/design/live-handoff-probes/` (Appendix A).

## TL;DR

- **Goal.** `tuios daemon upgrade` replaces the running daemon with a new binary. Every pane process (shells, editors, agents) keeps running, with the same PID (process identifier), the same TTY (teletype, the pane's terminal device) and the same screen. Today every upgrade path is `kill-server` plus restore from disk, and running programs die (`cmd/tuios/update.go:456-460`, `docs/SESSIONS.md:448-462`).
- **This is already the maintainer's plan.** PR (pull request) #628 is "PR 1 of the daemon live upgrade plan". It made the snapshot carry everything a program can see. It names "the handoff, the fd adoption and the `tuios daemon upgrade` command" as later PRs, and "PR 3 (the handoff format)" as the one that closes the open-cluster gap (commit `b228b387`, `docs/REHYDRATION.md:497-503`, `internal/session/snapshot_complete_wire_test.go:298-304`). This spec fills in PR 2 onward and stays inside that plan.
- **Mechanism: exec in place (settled, section 2.1).** The daemon quiesces, writes a handoff manifest to an inherited, unlinked file, clears close-on-exec on the PTY (pseudo-terminal) masters, the listening sockets and the start lock, then calls `execve` on the new binary. herdr instead spawns a second process and passes the fds (file descriptors) over SCM_RIGHTS (socket control message that carries fds). Exec in place keeps the daemon's PID, so:
  - it stays the **parent** of every pane, and exit detection keeps working through `wait4` with real exit codes;
  - the listening socket never closes, so CLI (command-line interface) and MCP (Model Context Protocol) calls made during the swap wait in the backlog instead of failing;
  - the old heap is freed at the exec, so two daemon heaps never coexist.
  The cost: there is no old process to roll back to after the exec. A preflight that runs the exact binary file, a hardlinked copy of the old binary to re-exec, a watchdog, and a keeper process that holds a copy of every pane's descriptor until the new image is up are the mitigation (section 7.1). Section 2.1 settles exec in place over a second process, with measured evidence.
- **Exit detection today** is `exec.Cmd.Wait` in a `monitorExit` goroutine per pane (`internal/session/session.go:4859-4875`). It only works for the process's own children. Exec in place preserves the parent relationship, so the adopted pane waits on `os.FindProcess(pid).Wait()`. Measured on macOS (Darwin 27) and Linux 6.8 with Go 1.26.9: same pid after `execve`, a pre-exec zombie reaped with status 7, a later exit with status 9 (Appendix A). One change is still required in the **old** image: a `Wait` that is already blocked reaps a child that exits mid-handoff, and its status is lost at exec (reproduced). So `monitorExit` becomes a two-step wait, a non-reaping peek followed by a reap behind a per-pane gate, and the handoff closes that gate (section 2.2). In a spawn-a-second-daemon design the new daemon is **not** the parent:
  - on Linux before 6.15 a non-child cannot get an exit status at all; only a subreaper that is an ancestor of every pane from daemon start can. From 6.15 a pidfd held before the exit gives it once the process is reaped (`PIDFD_INFO_EXIT`, section 7.1);
  - on macOS kqueue `EVFILT_PROC` with `NOTE_EXITSTATUS` delivers a non-child's real status, but registration fails with ESRCH on a pane that is already a zombie;
  - liveness alone comes from kqueue or a pidfd (Linux process file descriptor), plus master EOF (end of file)/EIO (I/O error).
- **Peak memory (measured, section 3).** A busy 60-pane daemon (full 198x48 screens, 1000 history rows each) holds about 100 MB live heap, an idle one about 17 MB. The manifest for 60 panes is 1.3–2.2 MB with screens only, 25–34 MB with 1000 rows. Exec in place frees the old heap at exec, and the new image peaks at about 2× its rebuilt heap while it applies history: +60–88 MB screens only, +195–342 MB with 1000 rows. So adoption bounds its workers and tunes the GC (garbage collector). A second process adds the old heap on top: about 300–450 MB transient for the busy case.
- **Pause and blackout (measured parts).**
  - 60 panes, screens only: capture 0.02–0.04 s, exec plus Go init 11–31 ms, apply about 0.02 s, so roughly 0.05–0.1 s serially. With 1000 rows: about 0.7–1.0 s serially, or about 0.13–0.17 s plus exec with capture and apply on 18 workers.
  - Measured end to end on the implementation (PR 4 artifact, section 4.1): 60 busy panes with 1000 rows each pause for 0.29–0.31 s from the first pane stopping to every pane reading again, and `daemon upgrade` takes 0.78–0.79 s, of which 0.44–0.46 s is the preflight's first exec of the new file. On Linux (a 3-CPU container, kernel 6.8) the pause is 0.52 s and the command 0.57–0.58 s, with a 4–5 ms preflight (section 7.2).
  - A chatty pane blocks in `write()` once the kernel buffer fills: about 1 KB on macOS, 12–20 KB on Linux. The pane loses nothing.
  - Clients see a disconnect. PR 5 asks them to reattach. The clients-follow step reattaches them automatically, with a full repaint from the snapshot.
- **Recommended first phase.** Follow the maintainer's PR numbering. The first shippable slice is **PR 2**: a quiesce primitive, a gated two-step exit wait and an adopted-pane constructor. It changes no user-visible behaviour, and an E2E (end-to-end) test drives it through a test-only re-exec. The user-visible feature is PR 2 to PR 5 together:
  - Unix only, opt-in `tuios daemon upgrade`, exec in place, exact manifest version match, local panes only.
  - A fixed history depth of 1000 rows.
  - Refused when hosted panes, an in-process daemon, a running verify-fan or a capturing popup are present.
  - Plugins and federation links stopped and restarted. Clients told to reattach.
  - Pane tokens, pane pids and stream positions carried, so agents keep talking to the daemon.
  - E2E tests prove the same PIDs, an agent that still answers, a real exit status and contiguous output, each with a negative control. Section 5 has the split.

## Context

### What exists today

- **One upgrade path: kill and restore.**
  - `tuios update` leaves the old daemon running and tells the user to `kill-server`: "Panes are restored, but programs running in them are not" (`cmd/tuios/update.go:456-460`).
  - `scripts/install.sh` asks whether to stop the daemon (`scripts/install.sh:216-246`). `just install` passes `--keep-server` (`justfile:96-97`). `just restart` is `kill-server` plus `start-server` (`justfile:131-134`).
  - `tuios hosts sync --restart` runs `kill-server`, `mv`, `start-server` on each host (`internal/hostsync/remote.go:192-218`).
- **A version mismatch between client and daemon is expected and warned about.**
  - The daemon outlives an upgrade by design (`internal/session/tuiclient.go:484-496`).
  - The TUI (terminal user interface) shows a toast that says to run `kill-server` (`internal/app/session.go:2320-2336`).
  - An out-of-range wire protocol is refused before attach (`internal/session/daemon_handlers.go:38-43`). The refusal text is at `internal/session/protocol_version.go:83-94`.
- **The snapshot is already handoff-grade.** `snapshot.Capture` carries:
  - the visible grid, plus the normal screen under an active alternate screen;
  - the cursor, the pen and DEC (Digital Equipment Corporation) private modes;
  - the kitty keyboard stack and the modifyOtherKeys level;
  - tab stops, titles and the title stack;
  - OSC (Operating System Command) 4/10/11/12 colours;
  - insert mode (IRM) and newline mode (LNM);
  - the parser's pending input, plus up to 1000 history rows.

  Sources: `docs/REHYDRATION.md:11-25`, `vt/snapshot/state.go:31-194`, `vt/snapshot/capture.go:9-11`. `Apply` is idempotent and works on a fresh emulator (`vt/snapshot/apply.go:12-33`).

### Prior art: herdr `update --handoff`

herdr's flow:

1. The old server pauses the PTY readers and waits for an ack.
2. It spawns the new binary in a hidden import mode.
3. It sends a manifest plus the PTY master fds over SCM_RIGHTS.
4. The new server validates the manifest, rebuilds panes, replays ANSI history for primary-screen panes only, binds the public sockets and reports ready.
5. The old server commits and exits without signalling the pane process groups.

Any failure before commit rolls back. Its limits: Unix only, clients disconnected, agent restore disabled, no cross-version internal-state guarantee. Source: https://herdr.dev/blog/live-updates-without-killing-your-terminal-processes/.

Where tuios can do better than herdr:

| Concern | herdr | tuios proposal | Why tuios can |
|---|---|---|---|
| Alternate-screen panes | Not replayed; best effort until the app redraws | Restored exactly, with the main screen under it | Snapshot carries `MainScreen` and `IsAltScreen` (`vt/snapshot/state.go:51`, `:102`) |
| Modes (bracketed paste, mouse, kitty keys) | Lost until the app re-sends them | Carried | `Modes` from `GetModes()` (`vt/emulator.go:1047-1072`); kitty stack (`vt/snapshot/state.go:69-80`) |
| Exit codes after handoff | n/a (separate process) | Kept | Exec in place keeps the parent (section 2.2) |
| Public socket during swap | Rebound by the new server | Never closed | Listener fd inherited across `execve` |
| Rollback after commit | Old server alive until commit | Weaker: re-exec of the preserved old binary | Inherent cost of exec in place (section 2.1) |

## 1. Design philosophy fit

### 1.1 Where handoff sits in the existing paradigms

| Paradigm | Today | What live handoff does with it |
|---|---|---|
| Daemon/client split | The daemon owns the panes. Clients hold a second emulator per pane and rehydrate from a snapshot plus the stream (`docs/REHYDRATION.md:1-46`) | Handoff is a third rehydration route: daemon to daemon. The new image builds its emulator with the same `Apply` a client uses. The contract (snapshot at `Seq`, then the stream from `Seq`, never overlapping) holds unchanged (`docs/REHYDRATION.md:44-46`, `:202-224`) |
| Snapshot vs stream | Ring of 64 KB plus `outputSeq` per PTY (`internal/session/session.go:2322`, `:4773-4776`) | Carry `outputSeq`, `vtSeq` and the ring bytes so `pane-view`/`stream-pane` resume from their seq without a gap (`internal/session/verb_stream_pane.go:46`, `:457`) |
| Wire version negotiation | Binary protocol 3, min 3 (`internal/session/protocol_version.go:29-34`). JSON verb protocol 1 (`internal/session/verb_protocol.go:44`, `:146`). Clients log as "identified as … (protocol N)" (`internal/session/verb_protocol.go:2804`) | The handoff manifest gets its **own** version range, `HandoffVersion` and `MinHandoffVersion`, independent of both. The old daemon asks the new binary which range it accepts (preflight) before pausing anything |
| "Older daemon" degradation | Capabilities via welcome flags and hello fields (`internal/session/daemon_handlers.go:72-90`, `internal/session/verb_compat.go:59-64`, `:165-167`) | `daemon-upgrade` is a new verb. An older daemon answers `unknown_verb`, and the CLI says "this daemon predates live upgrade; use kill-server" |
| Saved sessions | Session JSON written atomically every 2 s when dirty, and at stop (`internal/session/resurrection.go:20`, `:210-235`, `:339`) | Reuse this as the manifest's structural backbone: workspaces, windows, layout, grants and agent fields are already serialized. Add a `live` section per pane with what restore cannot rebuild |
| `persist_scrollback` | Disk persistence of history across a daemon death. Off means saved files are deleted at start (`internal/session/scrollback_persist.go:104-`, `:186-216`) | Orthogonal. Handoff is memory to memory while the processes live. A separate `handoff_scrollback` knob is in section 3.3 |
| `resume_agents` | `ask`/`auto`/`off` re-launch agents after a restore (`internal/session/agent_resume.go:28-60`, `:142-155`) | Must **not** run for adopted panes, because the agent is still alive. The adopt path is separate from `restoreAllSessions` (`internal/session/daemon_resurrect.go:43-86`) |
| Start lock | Non-blocking `LOCK_EX` flock on `<socket>.lock`, held for the daemon's life (`internal/session/daemon_startlock.go:22-48`, `internal/session/daemon_startlock_unix.go:14-21`, `internal/session/daemon.go:1268-1272`) | Inherited across exec: the flock belongs to the open file description, which survives `execve` when the fd is not CLOEXEC (close-on-exec). No window exists in which a second `start-server` can win the lock |
| `kill-server` is synchronous | SIGTERM, then poll until the socket is unlinked, 60 s limit (`cmd/tuios/session_commands.go:1204-1283`, `cmd/tuios/session_commands_unix.go:19-41`) | `daemon upgrade` is synchronous the same way: it returns when the new image answers hello with the new build id, or with an error after rollback |
| Federation | Links redial with backoff, 1 s to 60 s (`internal/federation/link.go:232-251`, `internal/federation/manager.go:88-93`). Transport is ssh child processes (`internal/federation/dial.go:84`, `:215`) | Stop the links before exec (`internal/session/daemon.go:1563-1575`) and start them after. Peers see a short drop and redial, the same as for a restart |
| Hooks | Daemon events map to hooks (`internal/session/daemon_hooks.go:45-52`). Drained at shutdown (`internal/session/daemon.go:1580-1587`) | Adopted windows must not fire `after-new-window`/`after-close-window`. Refuse while a hook runs, and make every hook fired from the shut of the pipe holds wait on them (section 7, "Hooks across the handoff") |
| tmux shim | Control mode re-reads with `refresh()` when the stream ends, exits if that fails, then polls every 2 s (`internal/tmuxcompat/control.go:389-398`, `:455-466`, `:59`) | With the listener inherited, `refresh()` blocks in the backlog instead of failing. The clients-follow step makes it resubscribe |
| herdr shim | The link may be a copy of the binary (`internal/shimlink/copylink.go:17-30`), set at start (`internal/session/daemon.go:1331-1338`) | Refresh the link after adoption, as a start does |
| MCP | Fresh restricted connection per tool call (`internal/mcp/server.go:513-545`) | Works unchanged. A call during the swap waits in the backlog |
| Plugins | Child processes in their own groups (`internal/herdrplugin/runner.go:154-166`), stopped at shutdown (`internal/session/plugin_host.go:159-162`) | Stop before exec, start after, the same as a restart |

### 1.2 Where the command belongs

- **`tuios daemon upgrade [--binary PATH]`**, the name the maintainer already chose in PR #628. Default binary: the `tuios` executable that ran the command. This is not `kill-server --handoff`: kill-server's contract is "the daemon ends", and an upgrade's is "the daemon continues as another binary".
- **Integration points, later phases:**
  - `scripts/install.sh` gains a third answer at its existing prompt, "upgrade live (experimental)", next to keep and kill (`scripts/install.sh:216-246`).
  - `tuios update` prints `tuios daemon upgrade` before the kill-server advice (`cmd/tuios/update.go:456-460`).
  - `just install-live`.
  - `tuios hosts sync --restart --live` runs `daemon upgrade` on the remote instead of kill/mv/start (`internal/hostsync/remote.go:192-218`).
- **Opt-in vs default.** Opt-in while it is experimental. It becomes the default answer in install.sh only after the cross-version E2E (versions-span step) has run green across at least two release boundaries.

### 1.3 How it reads to a user

```
$ tuios daemon upgrade
Checking /opt/homebrew/bin/tuios (v0.10.1) accepts this daemon's state (handoff v1)... ok
Pausing 58 panes, saving their screens (1.1 MB)...
Starting v0.10.1 in place (pid 41213 kept)...
Upgraded in 0.31 s. 58 panes and their programs kept. 2 attached clients were dropped; tuios clients on this machine reattach by themselves.
```

What an attached client sees:
- PR 5: "The daemon was upgraded to v0.10.1. Your programs are still running. Run `tuios attach work` to continue."
- Clients-follow step: the dock says "Waiting for the daemon. Keys are not sent." for the pause, then the same screen and "The daemon was upgraded. tuios reattached."

Refusal is explicit and changes nothing: "v0.11.0 cannot read this daemon's state (handoff v1, it needs v2+). Nothing was changed. Use `tuios kill-server` to restart, which ends running programs."

### 1.4 How an E2E proves it (testing rule)

AGENTS.md prefers E2E tests that produce a repeatable artifact, and requires each one to fail on a build with the fix removed (`e2e/tui/NEGATIVE_CONTROLS.md:26-53`). The harness already provides the pieces:
- isolated XDG (XDG Base Directory) roots per test (`e2e/tui/harness_test.go:262-322`);
- `tuiosCLI` (`e2e/tui/harness_test.go:835-848`);
- `pane-agent` returning `shell_pid` and `pid` (`internal/session/verb_pane.go:217-239`);
- `pid-$$` markers (`e2e/tui/move_window_session_test.go:96-102`);
- a baseline-binary pattern for mixed versions (`e2e/tui/verb_hello_term_test.go:282-300`).

The core test, `TestDaemonUpgradeKeepsPaneProcesses`:

1. Start a daemon. Open three panes:
   - (a) `sh -c 'echo pid-$$; i=0; while :; do i=$((i+1)); echo tick-$i; sleep 0.01; done'`, a contiguous counter;
   - (b) a fake agent loop, `while read l; do echo "got-$l"; tuios agent-state working; done`, which uses its `TUIOS_PANE_TOKEN`;
   - (c) an alternate-screen program that enables bracketed paste and SGR (Select Graphic Rendition) mouse mode and echoes its input through `cat -v`.
2. Record each pane's `shell_pid` via `pane-agent`.
3. Copy the binary to a second path, and run `tuios daemon upgrade --binary <copy>`.
4. Assert:
   - the daemon pid is unchanged, but `/proc/<pid>/exe` (Linux) or `ps -o comm` reports the copy's path;
   - the same `shell_pid` for every pane;
   - pane (a)'s ticks are contiguous across the upgrade, with no gap or duplicate in `daemonScrollback`;
   - pane (b) answers `got-x` to sent input, and its token-authenticated verb succeeds;
   - pane (c) still reports the alternate screen, and a paste arrives wrapped in `^[[200~ … ^[[201~`;
   - then `exit 7` in pane (b) gives a window-exit event with status 7.
5. Write an artifact: JSON with pids before and after, tick ranges, pause milliseconds and manifest bytes.

Negative controls, each cutting a call site:

| Control | Expected failure |
|---|---|
| Do not clear CLOEXEC on the masters | Pids differ, because panes hang up |
| Skip the reader quiesce | Tick gap or duplicate |
| Do not carry the pane-token key | A token-only caller is refused. The kernel's peer pid wins whenever it places the caller in a pane, and the token is checked only otherwise (`internal/session/conn_scope.go:426-445`). So this control needs a caller **outside** the pane's process tree: a `setsid` daemonized helper started from pane (b), or a `paneOnly` connection. Pane (b)'s own verb would pass without the key and catch nothing |
| Do not rebuild the pid-to-pane map from the carried pids | Pane (b)'s in-tree verb is not placed in its pane |
| Leave `monitorExit` as a plain `cmd.Wait` (no gate) | A pane that exits inside the quiesce window loses its status |
| Drop `Modes` from the applied state | No paste brackets |
| Adopted pane does not wait on its pid | Exit event never arrives |

## 2. Architectural changes and their implications

### 2.1 Mechanism: exec in place vs a second process

| | Exec in place (chosen) | Second process plus SCM_RIGHTS (herdr) |
|---|---|---|
| Parent of pane processes | Unchanged, because the PID is kept | Old daemon. After it exits, the panes reparent to launchd/init, or to a Linux subreaper ancestor |
| Exit code after handoff | Real, via `wait4`, on both OSes with no extra machinery (measured) | macOS: kqueue `NOTE_EXITSTATUS`, which misses a pane already a zombie at registration. Linux: none without a permanent subreaper ancestor (measured, section 2.2) |
| Listening sockets | Inherited and never closed. Callers queue in the backlog | Passed or rebound. There is a window where dials fail |
| Start lock, pid file | Inherited flock, same pid | Must pass the flock fd, rewrite the pid file, and keep both locks consistent |
| Peak memory | Old heap freed at exec. The new image peaks at about 2× its rebuilt heap during apply: about 200–340 MB for a busy 60-pane daemon with 1000 rows (section 3.2) | Old live heap (about 100 MB busy) plus the same new-image peak: about 300–450 MB |
| Exactly one reader per PTY | Trivial after exec. Before exec, the quiesce must not lose an in-flight chunk | Needs pause, ack and handover. Two processes hold the master until commit |
| Rollback | Before exec: free (nothing changed). After exec: re-exec the preserved old binary with the same manifest. If both fail, panes hang up as in a crash | Old process alive until commit. True rollback |
| Embedded daemon (in-process in `tuios-web`/SSH, `internal/session/autostart.go:38-66`) | Must refuse: exec would replace the web or SSH server | Possible in principle, still messy |
| Go specifics | Go opens every fd CLOEXEC. Clear it per fd with `unix.FcntlInt(fd, F_SETFD, 0)` before `syscall.Exec`, under `syscall.ForkLock` (below). `syscall.Exec` is supported from a multithreaded Go process, including with threads blocked in `waitid` or `kevent`. Verified on macOS and Linux (Appendix A) | `unix.UnixRights`/`ParseUnixRights`, none in the repo today |

**Decision: exec in place.** This settles what review left open (a two-process design plus a small exit-status reaper). The maintainer may still prefer otherwise; the evidence is:

| Concern | Exec in place | Second process | Evidence |
|---|---|---|---|
| Exit codes | Kept on both OSes. Parenthood is unchanged | Two platform-specific paths. macOS: kqueue `NOTE_EXITSTATUS` on a non-child, and the old daemon must keep reaping and forwarding until every watch is registered, because registering on a zombie fails with ESRCH. Linux: a non-child gets ECHILD. Only a subreaper that is an ancestor of every pane from daemon start sees the status, which means a permanent extra process (the reaper shim) whose own upgrade is the next problem | `docs/design/live-handoff-probes/macos/p1_kqueue_proc.c`, `docs/design/live-handoff-probes/linux/nonchild.go` |
| Memory | About 200–340 MB transient (busy, 1000 rows), with the GC tuning of section 3.2 | About 300–450 MB: both heaps plus the apply peak | `docs/design/live-handoff-probes/measure/` |
| Pause | Exec plus Go init: 11–31 ms once warm | Spawn plus init, about the same | `docs/design/live-handoff-probes/macos/p3/main.go` |
| Rollback | Re-exec of a hardlinked old binary. A post-exec hard crash before the new image is up is caught by the keeper, which brings the old binary back under a new pid (section 7.1). After that, a crash ends every pane, as it does today | True rollback until commit | |

What the second process buys is true rollback until commit. Exec in place bounds, but does not remove, that weakness with these:
- **Preflight on the same inode.** Run `<new> daemon handoff-accepts`, which prints its accepted manifest version range, protocol versions and backend (pure or ghostty), and exits. Do this before any pause. A binary that cannot run, or does not accept the version, is refused with nothing changed. It also proves the new binary starts at all: package init and flag parsing run here, the same code that would run first after `execve`. Record the device and inode the preflight ran, and check them again just before `execve`; on Linux the preflight and the exec run the open file itself (section 7). The first exec of a newly written binary on macOS costs 0.3–0.5 s (tuios: p50 318 ms, max 531 ms; probably the code-signature or first-launch assessment, cause not confirmed), against 11–17 ms warm. The preflight pays it outside the pause, but only for that inode: an installer that replaces the file between preflight and exec re-pays it, so a changed inode means preflight again.
- **Keep the old binary from daemon start, not at upgrade time.** By the time someone runs `daemon upgrade`, the installer has already put the new binary in the old one's place:
  - `scripts/install.sh` renames over the path (`scripts/install.sh:171-180`);
  - Homebrew re-points its symlink, and `brew cleanup` may delete the old Cellar copy.

  An inode with no name left cannot be hardlinked, and macOS has neither `/proc/self/exe` nor `fexecve`. So at daemon **start**, record the executable's device and inode and hardlink it to `<state>/handoff/tuios.prev`. A hardlink keeps the inode the daemon already ran, so the fallback re-exec pays no first-exec cost. When the hardlink would cross filesystems, copy it (about 35–40 MB of disk, binary-size ceiling, `docs/perf.md:2503`) and run `tuios.prev daemon handoff-accepts` once at start, so the copy's first exec is paid then and not inside a fallback. At upgrade time, check that `tuios.prev` still matches the recorded inode or content hash, and refuse otherwise. On Linux `/proc/self/exe` is a further source.
- **Fallback.** The new image runs adoption inside a recover boundary. On an adoption error it seeks the manifest fd back to 0 and re-execs `tuios.prev` with the original argv and env. The old image validates its own manifest version, so this path is the same code it ran before. A recover boundary covers only its own goroutine, so adoption must not start other goroutines until it has validated and applied everything.
- **Watchdog.** The CLI that issued the upgrade holds no fds, so it cannot rescue the panes. The new image arms a timer before adoption, and re-execs `tuios.prev` if adoption has not reached "accepting" within N seconds, which covers a hang or deadlock.
- **No fork while fds are exposed.** The daemon forks concurrently: hooks, plugin commands, federation ssh, git and agent probes. A fork between clearing CLOEXEC and `execve` would leak the masters into a long-lived child, so the pane never hangs up, and would leak the start-lock fd, so `LOCK_EX` stays held after the daemon dies and every later `start-server` fails with `ErrDaemonStarting` (`internal/session/daemon_startlock_unix.go:14-21`). So:
  1. stop every forker first;
  2. hold `syscall.ForkLock` for writing from the first `F_SETFD` until `syscall.Exec`;
  3. never return from that critical section except through exec or a full CLOEXEC re-set.
- **Startup side effects in the adopt path.** Normal start runs sweeps that are wrong for adopted panes. The order is at `internal/session/daemon.go:1350-1413`:
  - `CleanResurrectionDir`;
  - `stash.sweep`. The adopt path reads the files back instead (`stashStore.adoptFiles`), so an agent still opens the files it put there;
  - `pastes.sweep`;
  - `startSSHAgent`/`startDisplayFollow`, which sweep the links that panes' `SSH_AUTH_SOCK` and `WAYLAND_DISPLAY` point at;
  - `dropHistoryWhenOff`;
  - `checkGrantsSinceLastRun`, which notifies again;
  - `applyResumeOffers`.

  The adopt path must skip or guard each one, in the new image and in the fallback alike, or a pane's ssh agent link vanishes under a running agent.
- **Same argv and env.** The new image is exec'd with the daemon's original flags (socket, server name, debug, config) and its original environment. For example `startSSHAgent` reads `SSH_AUTH_SOCK` from the env (`internal/session/ssh_agent_follow.go:204`).

A new image that dies hard before its fallback can run (a runtime fatal error such as a concurrent map write or out of memory, or `SIGKILL`) would take every master with it. The implementation adds a keeper for that window: a process of the old binary that holds a copy of every carried descriptor until the new image is up, and execs the old binary in its own place if the new image dies first. Section 7.1 has its design and failure modes; section 6 the risk that remains.

### 2.2 Exit detection today and after adoption

- **Today.**
  - SysProcAttr is `Setsid: true, Setctty: true` (`internal/ptyspawn/spawn_unix.go:15-20`), so each pane leads its own session with the PTY as its controlling terminal.
  - `monitorExit` blocks in `p.cmd.Wait()` and reads `ExitCode()` and the signal (`internal/session/session.go:4859-4875`, started at `:2473`).
  - `noteExit` sets the status, drops transient OSC 7501 records, calls `onExit` (which removes grants and sends `MsgPTYClosed`) and emits `EventWindowExit` (`internal/session/session.go:4886-4914`, `:2197-2202`, `internal/session/daemon_stream.go:216-254`).
  - A local pane's read error does **not** call `noteExit`. Only remote panes do (`internal/session/session.go:4636-4646`).
  - No SIGCHLD handling, subreaper, pidfd or process kqueue exists in the repo. kqueue is used only in `internal/dirwatch/dirwatch_kqueue.go:32`.
- **Who reads the status.**
  - `ExitStatus()`/`ExitSignal()` (`internal/session/session.go:4602-4608`);
  - `internal/session/verb_handlers.go:545`, `internal/session/popup_wait.go:148`, `internal/session/verb_stream_pane.go:391-392`, `internal/session/verb_fan_compare.go:518`;
  - agent resume (`internal/session/agent_resume.go:211`, `:282`).

  A lost exit code changes user-visible results: `popup` waits and fan compares.
- **After adoption with exec in place.** The adopted `PTY` has `cmd == nil` but carries `pid`. A new `monitorAdoptedExit` calls `os.FindProcess(pid)` then `Process.Wait()`. On Unix `FindProcess` always succeeds, and `Wait` works because the process is still our child. On Linux `os.StartProcess` opens a CLOEXEC pidfd per child; none survives exec, and after exec `FindProcess` opens a fresh one (measured). SIGCHLD is not left ignored after exec. Exit code and signal are identical to today. Idle cost is zero: one blocked goroutine per pane, the same as now.
- **A child that exits during the handoff window: `monitorExit` must change first.** A `Wait` that is already blocked cannot be told to stop waiting, and it reaps as soon as the child exits. On darwin `Process.Wait` is a plain blocking `wait4` (the build tags of `os/wait_unimp.go` include darwin); on Linux it waits on the pidfd. So a child that exits after its record is written but before `execve` is reaped by the old image. That also runs `noteExit`, `onExit` (grants removed) and `MsgPTYClosed`, and the status vanishes at exec. The new image's `Wait` then sees ECHILD (reproduced on macOS), or, after pid reuse, waits on an unrelated process. Fix:
  1. `monitorExit` waits in two steps: a non-reaping peek;
  2. then a reap taken under a per-pane `reapGate`.

  Peeks that work in a pure-Go build (release builds are `CGO_ENABLED=0`, and `x/sys/unix` has no `Waitid` on darwin), measured on macOS:
  - raw `syscall.Syscall6(SYS_WAITID=173, P_PID=1, pid, &siginfo, WEXITED|WNOWAIT)`, reading `si_code` at offset 8 and `si_status` at offset 20;
  - or kqueue `EVFILT_PROC` with `NOTE_EXIT|NOTE_EXITSTATUS` on our own child. Registration fails with ESRCH when the child has already exited; treat that as "exited, go to the gate".

  On Linux, `unix.Waitid(P_PID, pid, ..., WEXITED|WNOWAIT)` or poll on a pidfd.

  The quiesce closes every `reapGate` before writing records. A child that the peek saw exit, but that was not reaped, stays a zombie of our pid, and the new image reaps it with its real status (measured with the two-step wait, Appendix A). A child already reaped before the gate closed is written as `exited, status N` and adopted as exited. The new image treats ECHILD as "exited, status unknown", never as a live pane. Because the gate lives in the **old** image, it must ship one release before any upgrade can rely on it: PR 2 below.
- **Pending output delays the exit (macOS, measured).** A child that wrote output and then exited is not reapable while that output sits unread in the master (observed for 1 s and more); it becomes reapable right after the master is read. So during a quiesce, a pane that prints and then exits does not become a zombie until reading resumes, and the reap hazard narrows to exits with no pending output. `TestExitDuringQuiesceKeepsStatus` must exit with no unread output, or it passes without exercising the gate. ⚠️ Not checked on Linux.
- **Exit status for a non-child (measured, the input to the section 2.1 decision).**
  - macOS: kqueue `EVFILT_PROC` with `NOTE_EXIT|NOTE_EXITSTATUS` on a non-child delivers the real wait status (`data=0x900` for exit 9), also after the target reparents to launchd, whether the watch was registered before or after the reparent. `NOTE_EXIT` alone gives `data=0`. Registering on a process that is already a zombie, or reaped, fails with ESRCH and no event.
  - Linux: `pidfd_open` plus poll gives liveness only, before 6.15. `waitid` (`P_PIDFD` or `P_PID`) from a non-child returns ECHILD. From 6.15 `PIDFD_GET_INFO` with `PIDFD_INFO_EXIT` on a pidfd gives any holder the status, once the process is reaped (measured on 7.0, section 7.1). A `PR_SET_CHILD_SUBREAPER` process above the old daemon gets a pane's real status (11) after the daemon exits; without it the pane goes to pid 1 and the would-be reaper gets ECHILD. `/proc/<pid>/stat` field 52 shows a zombie's status to a non-child, but only while it is unreaped, so it is not reliable.
  - Master EOF/EIO also signals the end once no process holds the slave. This requires the reader not to hold a slave copy. xpty keeps the slave open in the parent (`$GOMODCACHE/github.com/charmbracelet/x/xpty@v0.1.4/pty.go:11-13`, `:39-50`, `:90-104`), and `releaseSlave` closes it only for hosted panes (`internal/session/hosted_pane.go:221-247`).

### 2.3 What the daemon owns, and what happens to each

Per pane (the `PTY` struct, `internal/session/session.go:824-1102`):

| State | Where | Handoff action |
|---|---|---|
| PTY master fd | `pty paneIO`, narrowed to `io.ReadWriteCloser` plus `Resize` with no `Fd()` (`internal/session/session.go:818-821`, `:845`); concrete `*xpty.UnixPty` with `master, slave *os.File` (`xpty@v0.1.4/pty.go:11-13`, `Fd()` at `:53-55`) | Type-assert to reach the master. Clear CLOEXEC. Record the fd number in the manifest. The new image wraps it with `os.NewFile` in an adopted `paneIO` |
| PTY slave fd (daemon's copy) | Kept open by xpty for local panes (`internal/ptyspawn/spawn.go:84-121`, `xpty@v0.1.4/pty.go:90-104`) | **Close it before exec. Do not carry it.** Holding it prevents master EOF and is not needed for I/O or resize. Resize goes through the master (`internal/ptyspawn/winsize.go:28`) |
| Process | `cmd *exec.Cmd` (`internal/session/session.go:846`) | Carry the pid and pgid. Adopt as in section 2.2 |
| Extra fds passed to the child | `sp.extraFiles` (`internal/session/session.go:2141`, `:2163`, `:2262-2264`). One caller: verify-fan (`internal/session/verb_fan_compare.go:453-469`, through `internal/session/session_ops.go:244-247`, `:401`), which closes its write copy right after spawn (`internal/session/verb_fan_compare.go:472-476`) | Nothing to carry for the write end: the child keeps its own. The read end is the next row. `internal/session/verb_preview.go:195` is a short-lived `cmd.Run` and irrelevant |
| Pipe read ends the daemon keeps | verify-fan reads the verify script's status from `r` (`readVerifyStatus`, `internal/session/verb_fan_compare.go:491-516`). `capture_stdout` popups read the popup's stdout (`internal/session/verb_handlers.go:565-581`, `popupCapture.read` in `internal/session/popup_wait.go:44-70`) | Both read ends are CLOEXEC and close at exec. The verify script's `printf ... >&3` (`internal/session/verb_fan_compare.go:418-427`), or the popup's next write, then hits a pipe with no reader: SIGPIPE, which nothing in the repo ignores, likely kills the verify window's shell, and the `fanVerifies` record is lost. PR 4 and PR 5: the preflight refuses while a verify-fan or a capturing popup is running. Completeness step: carry the read ends as further inherited fds, with the verify and popup records |
| Reader pipeline | One `readOutput` goroutine with a 16 KB buffer, then the ring, then broadcast, then `vtWriteChan` (256, blocking) to `vtWriter` and the emulator (`internal/session/session.go:4610-4717`, `:4622`, `:2325`, `:4734-4769`) | Quiesce: stop reading, then drain `vtWriter` to idle, then capture. See section 2.4 |
| Terminal responses | `forwardTerminalResponses` copies the emulator's replies (DA, CPR, OSC 10/11 queries, kitty key queries) from a pipe into the master with a 4 KB buffer (`internal/session/session.go:4921-4942`, started at `:2469`) | Drain to empty after `vtWriter` is idle and before capture. Otherwise a shell or editor waiting for a CPR (Cursor Position Report) hangs forever |
| Emulator state | `terminal` | `snapshot.Capture` into the manifest. `Apply` in the new image. Scrollback depth per section 3.3 |
| Stream position | `outputSeq`, `outputBuffer` (64 KB), `resizeMarks`, `vtSeq`, `vtResizes` (`internal/session/session.go:882-890`, `:1007-1010`) | Carry all of them, so resumers (`pane-view`, `stream-pane`) continue from their seq |
| Cwd and place | `place`, from OSC 7 (`internal/session/session.go:1087-1089`); `WindowState.Cwd`, `StartDir`, `CwdHost` (`:122-132`) | Carry. Not in the snapshot |
| Program title | `title` (`internal/session/session.go:1086`) | Carry |
| OSC 133 marks, shell tracking | `marks`, `shell` (`internal/session/session.go:1092`, `:1098`) | Carry. Needed for scrollback jumps and `after-command-finished` |
| progstatus (OSC 7501) | `progStatus progstatus.Store` (`internal/session/session.go:1072`), mirrored to `WindowState.ProgramStatus` (`:224`) | Carry the store, not only the mirror |
| Agent state | `WindowState.Agent*` (`internal/session/session.go:149-218`), detection timers and notification (`:1023-1066`) | Carry the fields. Restart the timers fresh. Suppress `after-agent-state` for the unchanged state |
| Subscribers, leases, foreground pgid, cell pixel size | `internal/session/session.go:893-993` | Subscribers drop with their clients. Leases: carry or expire, an open question. Pgid and pixel size are re-read |
| Grants | `WindowState.Grants` in the session state (`internal/session/session.go:315-322`), `grants/applied.json` (`internal/session/grants_record.go:37-40`) | Carried by the session state. Do not run the grant-removal `onExit` wrapper during quiesce |
| Raw log | `rawLog`, only with `TUIOS_PTY_LOG` (`internal/session/session.go:847-849`) | Reopen in append mode |

Per daemon:

| State | Where | Handoff action |
|---|---|---|
| Main, link and herdr sockets | `internal/session/daemon.go:1288`, `:1315`, `:1319`, `:1323`; accept goroutines at `:1415-1428`; main socket already `SetUnlinkOnClose(false)` (`:1300-1302`) | Stop accepting with `SetDeadline` on the listener to unblock `Accept`. Never `Close` it. Clear CLOEXEC, carry the fd numbers. The new image wraps them with `net.FileListener`. Check that the link and herdr listeners also do not unlink on close. Queued connections survive (measured on macOS and Linux, Appendix A). The backlog is `somaxconn`: 128 on macOS, 4096 on Linux 6.8 (measured) |
| Accepted client connections | | Send `MsgDaemonUpgrading` (new message), then close. Section 2.6 |
| Start lock, pid file | `internal/session/daemon_startlock.go:22-48`; `internal/session/daemon.go:2348-2351` | Inherit the lock fd. The pid file is unchanged, since the pid is the same |
| Pane-token HMAC (hash-based message authentication code) key | Random per start, never written (`internal/session/pane_token.go:18-42`) | **Must carry.** Otherwise every agent's `TUIOS_PANE_TOKEN` stops verifying, and on platforms without peer pid that is the only identity (`internal/session/pane_token.go:12-22`). Secret: manifest file mode 0600, unlinked before exec |
| Peer-pid to pane identity | The kernel's peer pid is walked up to a pane's shell, and that answer wins (`internal/session/conn_scope.go:426-445`, `internal/session/pane_token.go:12-15`) | The new image must know each adopted pane's shell pid before it accepts the first connection, or in-tree agent calls are placed in no pane |
| Event hub | Memory ring of 4096 events plus a random boot id (`internal/session/daemon_events.go:14-25`, `:115-118`, `:421-434`) | Carry the boot id, next seq and ring. Otherwise subscribers get `GapBootChanged` (`internal/session/daemon_events.go:127`) |
| Agent mailbox | Memory, and the message log (`internal/session/message_log.go`) | Carry. The last row before the exec is `handover`, and the manifest says that the log is up to date (`MessageLog`). An image that reads the flag cuts the row off and goes on with the log. When the flag is set and the last row is not `handover`, a new image already wrote to the log and then died, so the previous image takes the queue, the mail and the holds from the log and not from the manifest. An image from before the log leaves the row there, and also a start after an older tuios adds one. At the next start tuios asks about each prompt before the row, and the rows after it count as they are |
| Replies of the person | `replyHistory` in `internal/session/reply_history.go`, 32 MB at most | Carry. Otherwise the person cannot step back to the messages they sent before the upgrade |
| Agent work under way | `childWaits`, `protoTurns`, `leadMail` in `internal/session/daemon.go` | Carry. Otherwise a lead hears of the same prompt of its child twice, an agent that speaks a protocol has no answers to read, and the messages about the answers of a lead start a new thread |
| Inbox, outbox, review notes, transfers | JSON files (`internal/session/attention.go:358-362`, `internal/session/host_outbox.go:167-170`, `internal/session/review_notes.go:65`, `internal/session/transfer_journal.go:134`) | Flush before exec (shutdown already does: `internal/session/daemon.go:1523-1530`). Reload as at start |
| Federation links | ssh child processes (`internal/federation/dial.go:215`, killed at `:251`) | Stop before exec, start after. Peers redial |
| Hosted panes (run here for another machine) | PTYs plus children (`internal/session/hosted_pane.go:175`, `:380`) | PR 4 and PR 5: refuse unless `--force`, which closes them as kill-server does. Completeness step: adopt like local panes |
| Plugins | Child processes (`internal/herdrplugin/runner.go:154-166`) | Stop, then start |
| Hooks | `sh -c` children run synchronously (`internal/hooks/hooks.go:252`, `:283`) | Refuse while one runs; every hook fired from the shut of the pipe holds waits on them (`internal/session/daemon.go:1580-1587`) |
| ssh-follow, ssh agent and display links, transcript watcher | `internal/session/ssh_follow.go:418`; `internal/session/daemon.go:1361-1362`, `:912-913` | Stop, then start. The fsnotify fd closes at exec |
| cleanupLoop, stallMonitor, agentMonitor, memtrim | `internal/session/daemon.go:2090`, `:2301`, `:2202`; `internal/memtrim/memtrim.go:51-82` | Gone at exec, started fresh. No state worth carrying |
| pprof | Optional listener (`cmd/tuios/main.go:631-633`) | Rebind if the flag is set |
| SSH server, MCP, web | Not daemon-owned: they are client processes, `tuios mcp` and `tuios-web` | Unaffected, except when they host an embedded daemon. Refuse (section 2.1) |

### 2.4 The exactly-one-reader invariant and the quiesce

- After exec, only the new image exists, so two readers are impossible. The risk is **before** exec: a chunk that `readOutput` has read from the kernel but not yet appended to the ring is lost at exec.
- There is no "stop reading but keep the fd" mechanism today. The only stop is ctx cancel plus closing the PTY (`internal/session/session.go:4624-4627`, `:4545-4549`). `holdForSlowSubscribers` runs before each read (`internal/session/session.go:4633`, `internal/session/graphics_backpressure.go:102`).
- Required primitive: `PTY.Quiesce()` returns only when all of these hold:
  1. the reader is guaranteed not to consume another byte;
  2. every consumed byte is in the ring and the emulator;
  3. `vtWriter` is **idle**: an ack has come back through `vtWriteChan`.

  `vtSeq == outputSeq` alone is not enough. `vtWriter` sets `vtSeq` and then, outside `terminalMu`, runs `noteFocusReporting` and `flushProgramStatus` (`internal/session/session.go:4760-4768`). A capture could then see equal seqs with progstatus and focus state not yet updated.
  4. the terminal-response pipe is drained (section 2.3).
- **The mechanism: a read gate.** The reader waits for readiness on {master, self-pipe} outside the lock. Under a per-pane `readMu` it checks the quiesce flag, then reads and appends to the ring. The quiesce takes `readMu`, sets the flag and writes the self-pipe.
  - Measured on macOS with a prototype (`docs/design/live-handoff-probes/macos/p2/main.go`): 0 reads during quiesce, and byte-exact output after resume (sha256) over 200 quiesce cycles of a 199–344 MB stream, with each of poll, select and kqueue. Lock acquire p50/p99/max about 2/14–17/22–30 µs. Reader parked p50/p99/max about 10/31–41/47–149 µs.
  - poll, select and kqueue all work on a darwin PTY master (a blocking fd from creack/pty v1.1.24 `pty.Open`), with no POLLNVAL.
  - Linux master readiness, measured: POLLIN on data.
  - What the wait costs a flood, the wait each platform uses (a kqueue kept per pane on macOS and the BSDs, poll on Linux), how the replies reach the program, and the designs measured against it: `docs/design/pane-read-path.md`.
  - Keep the locked section to read plus ring append. Quiesce latency is bounded by what runs inside `readMu`: if it includes the blocking send to `vtWriteChan` (capacity 256, `internal/session/session.go:4695`), the quiesce waits for the `vtWriter` backlog. So the send happens after unlock, and the quiesce asks for the `vtWriter` idle ack (condition 3) only once the reader has parked in its readiness wait, which it reaches only after that send. Otherwise the ack could overtake the last chunk.
- **End of the slave side differs by OS.** After every slave fd closes, a darwin master read returns `n=0, err=nil` (EOF), poll reports POLLIN|POLLHUP and kqueue `EV_EOF` with `data=0`. On Linux poll reports POLLHUP without POLLIN and read returns EIO. The reader treats both as the end.
- **FIONREAD reads 0 on a darwin master**, always. kqueue `EVFILT_READ` `data` gives the real count (1024 with the writer blocked). Anything that sizes pending output on macOS uses kqueue.
- **A read deadline is not available.** On darwin creack/pty opens the master blocking with `syscall.Open` plus `os.NewFile` (`$GOMODCACHE/github.com/creack/pty@v1.1.24/pty_darwin.go:13-18`), so `SetReadDeadline` fails with `ErrNoDeadline`. On Linux `pty.Open` calls `ptsname` and `unlockpt` through `ioctl(f.Fd())`, and `os.File.Fd()` switches the fd to blocking mode, so the master xpty receives is born blocking: `SetReadDeadline` returns nil and `Read` blocks in the kernel, a silent hang (measured). Opening `/dev/ptmx` with `os.OpenFile` and running the ioctls through `SyscallConn().Control` keeps deadlines (an i/o timeout at 100 ms), and one later `Fd()` call silently breaks them. That would need a tuios-owned open path; the read gate needs none. `UnixPty.Fd()` (`xpty@v0.1.4/pty.go:53-55`) has the same effect, so adopted panes reach the fd through `UnixPty.Control` and never `Fd()`.
- Bytes in the kernel buffer at exec are not lost. They are read by the new image.
- **Nothing changes a quiesced pane.** Clients stay attached until the commit, and a resize, a cell size in pixels or a push of the report colours would change the emulator, the kernel's window size and the replies (mode 2048 reports the size, mode 2031 the scheme) after the pane is written down. So the pane is frozen from the quiesce to the exec or the put-back (section 7, "Freezing a quiesced pane").

### 2.5 The handoff protocol

```mermaid
sequenceDiagram
    participant U as tuios daemon upgrade (CLI)
    participant D as daemon pid P (old image)
    participant N as new binary
    U->>D: verb daemon-upgrade {binary}
    D->>N: preflight: N daemon handoff-accepts (subprocess)
    N-->>D: {handoff: [1,1], protocol: 3, verb: 1, backend: pure}
    alt not accepted
        D-->>U: refused, nothing changed
    end
    D->>D: stop accepting (deadline, not close), stop forkers: plugins, federation, hooks, probes
    D->>D: start the keeper (tuios.prev) holding copies of the masters, sockets, lock and manifest fd (section 7.1)
    D->>D: close reap gates, quiesce every PTY, drain vtWriter and responses
    D->>D: capture snapshots, stream manifest to fd K
    alt any failure so far
        D->>D: resume readers, gates, accepting, restart plugins and links
        D-->>U: refused (clients still attached)
    end
    D->>D: MsgDaemonUpgrading to clients, close them
    D->>D: ForkLock, close slave copies, clear CLOEXEC on masters, listeners, lock, fd K
    D->>N: execve(N, original argv + --adopt-fd=K)  [same pid P]
    N->>N: arm watchdog, validate manifest, adopt fds, Apply snapshots, wait on pids
    alt adoption fails or watchdog fires
        N->>N: execve(state/handoff/tuios.prev, original argv + --adopt-fd=K)
    end
    N->>N: start federation, plugins, accept on inherited listener
    N->>N: release the keeper (one byte on its socket), reap it
    alt the new image dies before it releases the keeper
        N->>N: the keeper execs tuios.prev in its own place with the fds it holds, under its own pid
    end
    U->>N: hello (queued in backlog) and answer has new build id
    N-->>U: upgraded
```

- **Manifest format.** A header `{magic, HandoffVersion, writer build, backend, pane count}` followed by framed records:
  - the session state JSON (the existing resurrection writer);
  - one record per pane with the `live` section and the packed `TerminalState` (`vt/snapshot/pack.go:38-42`);
  - the daemon record: token key, pane shell pids, event hub, mailbox;
  - each emulator's **open grapheme cluster**. PR #628 assigns this to the handoff format (commit `b228b387`, `docs/REHYDRATION.md:497-503`). It is not optional here: a quiesce can split a cluster between two reads, and an emulator rebuilt without it would corrupt the daemon's own screen permanently, not only a client's.

  Framed records allow a streamed write and read: no whole-manifest buffer and no 16 MiB frame cap (`internal/session/wire_bounds.go:98`).
- **Versioning.** `HandoffVersion` is an integer. The reader accepts `[MinHandoffVersion, HandoffVersion]`. `TerminalState` itself has no version field; its fields are only ever added (`vt/snapshot/doc.go:13-15`). Gob tolerates added fields, so a minor build difference reads fine and the integer only moves for breaking changes. PR 3 to PR 5 require an exact match. Version 3 (section 7.3) is the first to read an older one: it reads version 2 with its own fields empty.
- **Where the manifest lives.** A file created 0600 under `<state>/handoff/` and unlinked immediately after open, so only the inherited fd names it. On Linux, `memfd_create` keeps it off disk: a sealed (`WRITE|GROW|SHRINK|SEAL`) 2 MiB memfd with CLOEXEC cleared survives exec intact (sha256), seals kept (measured). The file offset is inherited with the shared open file description, so the new image reads with `pread` or seeks to 0 first, on both OSes. A pipe is not enough: the writer and reader are the same process across an exec, so the pipe buffer would deadlock.
- **Commit point.** The `execve` itself.
  - Every fallible step (preflight, quiesce, manifest write) comes **before** clients are told and closed. A failure there resumes the readers, reopens the gates and accepting, restarts plugins and links, and returns an error with clients still attached.
  - Between closing clients and `execve`, only infallible steps remain, apart from `execve` itself. `ETXTBSY` (text file busy) and `ENOEXEC` (exec format error) are ruled out by the preflight having executed the same inode, checked again just before `execve`. A failing `execve` returns, and the daemon re-sets CLOEXEC and resumes. Clients are dropped and must reattach.
  - `--force` closes hosted panes before the commit point. That change is not undone by a refusal, which the command says.
  - After `execve`, the fallback is the re-exec of section 2.1.

### 2.6 Attached clients

- **Today no client reconnects to the local daemon.** The TUI quits with `ExitDaemonLost` (`internal/app/daemon_wiring.go:150-155`, `internal/app/update.go:2454-2457`, message at `cmd/tuios/session_commands.go:639-644`). SSH and web TUIs quit too (`internal/app/daemon_exit.go:15-33`, `:114-117`).
- **Reconnect does exist for other hosts:** 1 s first delay, 15 s cap, 3-minute budget (`internal/app/host_reconnect.go:44-70`), and for `pane-view` (`cmd/tuios/pane_view_command.go:188-204`, `:404-417`).
- **PR 5.** Add `MsgDaemonUpgrading{version}` before close. A new client prints "The daemon was upgraded to X. Your programs are still running. `tuios attach <s>`". An old client shows its existing daemon-lost text, which is acceptable.
- **Clients-follow step, in process.** A local TUI client that heard `MsgDaemonUpgrading` waits for the new image in the loop it uses after a daemon restart (`internal/app/daemon_reconnect.go`), with the restart's 15 s budget, and attaches with `AttachPayload.Reconnect`, so it does not fire attach hooks. It says "The daemon was upgraded. tuios reattached." The running client is the **old** binary. Whether it can talk to the new image is decided by the handshake on the first dial: the new daemon refuses a hello outside its protocol range, and the client refuses a welcome outside its own (`internal/session/protocol_version.go`), both before the attach, so nothing of an incompatible daemon is drawn. On that refusal the client stops waiting and exits with the PR 5 message, as it does when the wait runs out. A client attached to another machine's session, and the SSH and web clients, exit with the PR 5 message too.
- **Clients-follow step, by re-exec.** Not built. When the protocol range excludes the client, it could re-exec the new binary on disk as `tuios attach <session>` in the same terminal, which mirrors the daemon and keeps "one binary version per box after an upgrade".
- **Keystrokes typed during the blackout** are not sent, as during a daemon restart's wait, and the dock says so.

### 2.7 Platforms, backends, remote hosts

- **Windows/ConPTY.** Unsupported. ConPTY is a pseudoconsole handle plus pipe handles, not fds (`conpty@v0.2.0/conpty_windows.go:19-26`), and kill-server uses a named stop event (`cmd/tuios/session_commands_windows.go:37-60`). `daemon upgrade` answers that live upgrade is not supported on this platform, and names `tuios restart-server`, which stops every program in every pane. A future port would need `DuplicateHandle` of the HPCON (pseudoconsole handle) and pipes into a spawned process. There is no code for it.
- **ghostty backend (`-tags ghostty`).** Capture and apply work, and the in-process tests cover pure to ghostty, ghostty to pure and ghostty to ghostty (`internal/session/ghostty_wire_test.go:250-341`). A release binary carries one backend (`docs/ghostty-vt.md:15-20`). The preflight reports the new backend, and a backend change is allowed but logged.
  - Caveat: ghostty history capture is slow, more than 250 ms per 5000 rows at 200 columns by a code comment (`internal/session/scrollback_persist.go:52-57`), so cap the history depth on ghostty.
  - Caveat: `SetScrollbackMaxLines` after construction is a no-op on ghostty (`docs/ghostty-vt.md:158-159`), so the new image must build each emulator with the carried limit.
  - ⚠️ Ghostty capture and apply cost at depth is unmeasured: the library was not built on the measuring machine, and the numbers in sections 3 and 4 are for the pure Go emulator only.
  - ⚠️ A binary-to-binary pure to ghostty handoff is untested.
- **Remote hosts.** `hosts sync --restart` restarts only daemons whose version differs (`cmd/tuios/host_sync.go:32-41`, `:715-759`). The versions-span step adds `--live`, which runs `tuios daemon upgrade --binary <new>` remotely. A remote that refuses falls back to the current restart only with `--restart`.

## 3. Memory considerations

### 3.1 Baseline numbers

Measured on macOS, 18 cores, Go 1.26.9, pure Go emulator (Appendix A). Daemon readings are from a throwaway daemon through pprof (`/debug/pprof/heap?gc=1`) 35 s after the panes were made, so after the 30 s release loop.

| Measure | Value | Source |
|---|---|---|
| Daemon, no panes | 4.8 MB HeapAlloc, 34 MB RSS (resident set size) | Measured |
| 60 idle `sh` panes | 16.1 MB HeapAlloc, 58 MB RSS at 80x24. 17.0 MB, 67 MB RSS at 198x48 | Measured |
| 60 panes, each printed 1000 coloured 190-character lines | 100.1 MB HeapAlloc, 106 MB HeapInuse, 163–198 MB RSS at 198x48. 48.5 MB HeapAlloc at 78x22 | Measured |
| Where that heap is | 71.7 MB `vt.newBlankLine` (about 1.2 MB per full 198x48 screen), 14 MB `Scrollback.push`, 9.4 MB `createPTY` | Measured, pprof |
| 25-pane mixed load, live heap | 42.3 MB, then **29.6 MB** after #735 and #736 | PR #735 and #736 bodies |
| Daemon RSS after 49 of 50 panes close | 41–49 MB after memtrim | `docs/perf.md:2894` |
| Scrollback ring default | 10,000 lines, stored encoded (a plain line costs its length in bytes) | `vt/scrollback.go:17`, `:31-39` |
| Full 10k x 207 ring, decoded | 251 MB of cells. Never decode it whole | `docs/perf.md:2791-2793` |

- Heap tracks screen fullness, not pane count. A user report of 26–31 MB at 50–65 panes fits mostly idle panes. Full screens put the same count near 100 MB.

Snapshot capture and apply per 200x50 pane, through the real path `PTY.GetTerminalStatePacked` (`internal/session/session.go:4336-4348`, used by `handleGetTerminalState`, `internal/session/daemon_handlers.go:1174`). Apply is `decodePayload`, `CheckPacked`, `vt.NewEmulator` and `ApplyTerminalState`. Medians of 9.

| Fill, history rows | Packed size | Capture | Capture alloc | Apply | Apply alloc | 60-pane manifest |
|---|---|---|---|---|---|---|
| palette, 0 | 21.4 KB | 0.29–0.31 ms | 0.19 MB | 0.30 ms | 1.4 MB | 1.28 MB |
| truecolor, 0 | 37.3 KB | 0.61 ms | 1.14 MB | 0.35 ms | 1.7 MB | 2.24 MB |
| palette, 1000 | 416 KB | 6.4 ms | 3.24 MB | 5.7 ms | 29 MB | 24.95 MB |
| truecolor, 1000 | 566 KB | 11.2 ms | 9.59 MB | 6.6 ms | 31 MB | 33.94 MB |
| palette, 10000 | 3.96 MB | 62 ms | 33.3 MB | 45 ms | 274 MB | 237 MB |
| truecolor, 10000 | 4.85 MB | 94 ms | 43.5 MB | 55 ms | 285 MB | 291 MB |

- `terminalMu` is held under 1 ms per capture, even at 10,000 rows.
- An idle prompt pane packs to 2.0 KB. 60 of them capture serially in 14 ms and apply in 11 ms.
- Apply allocates about 29–31 MB of garbage per 1000-row pane, from 112-byte `uv.Cell` rows.

### 3.2 Peak during handoff

- **Exec in place, before exec.** The peak is the live heap plus the capture buffers in flight, because records stream to the manifest fd. Capture allocates 3.2 MB (palette) to 9.6 MB (truecolor) per 1000-row pane, so W workers hold up to W × 9.6 MB: about 170 MB on 18 workers, about 40 MB on 4. The worker count sets the trade between pause and memory.
- **At exec** the old image's memory is released wholesale.
- **After exec, the apply peak.** The new image reads one record at a time, but apply garbage accumulates faster than the GC returns it. HeapInuse sampled every 2 ms while 60 panes were applied:

| 60 panes | Live heap added | Peak, 1 worker | Peak, 4 workers | Peak, 18 workers |
|---|---|---|---|---|
| Screens only | +77–80 MB | +75–80 MB | +60–72 MB | +72–88 MB |
| 1000 rows, palette | +92–93 MB | +197 MB | +195 MB | +254 MB |
| 1000 rows, truecolor | +106–108 MB | +223 MB | +245 MB | +342 MB |

  - With history the new image peaks at about 2× its rebuilt live heap, and a single worker does not avoid that. So adoption lowers the GC target for its duration (`debug.SetGCPercent` or a `GOMEMLIMIT` through `debug.SetMemoryLimit`), bounds its workers, restores both, and then calls `memtrim.Request()`. It only trims when the heap holds at least 32 MB beyond live data (`internal/memtrim/memtrim.go:23-84`).
  - Measured on the implementation (PR 4 artifact): 60 busy panes at 200x50 with 1000 rows, applied on 4 workers. At `GOGC=25` for the apply, HeapInuse goes from 44–45 MB (the manifest read) to a peak of 124–126 MB and ends at 116–124 MB. At the default `GOGC=100` the same apply peaks at 182–187 MB. The tuning costs 70–85 ms of apply time (165–181 ms against 95–96 ms), and saves about 60 MB at the peak. The implementation keeps `GOGC=25`.
- **The manifest** sits in the page cache (macOS, an unlinked file) or in a memfd (Linux). **A memfd is RAM** (random-access memory) until the new image closes it, so on Linux the true peak adds the whole manifest. Close or truncate it as soon as adoption has read it. Sizes for 60 panes, from the table above: 1.3–2.2 MB screens only, 25–34 MB with 1000 rows, 237–291 MB with 10,000 rows. Hence section 3.3.
- **Second process.** The old live heap (about 100 MB for the busy case) stays resident while the new image hits the same apply peak: about 300–450 MB transient, against about 200–340 MB for exec in place. Plus the manifest in flight on the socket.
- **After the handoff.** The new image has no alternate-screen or reflow scratch until it is used again, which is better than steady state. #735 and #736 release those every 30 s (`vt/reflow.go:66`, `vt/emulator.go:874`, `internal/session/daemon.go:2079-2120`). #762 (client side) is still open.

### 3.3 Scrollback: transfer it or not

- `persist_scrollback` governs history across a daemon **death**: on by default, 1000 lines and 2048 KB (`internal/config/userconfig.go:231-244`). When the processes survive, as in a handoff, the history is still live context for a running program, often an agent's earlier output.
- The user runs `persist_scrollback = false` and wants no history restored on restart, only agents. Handoff is not a restart. Still, the choice is offered rather than imposed.
- First slice: no knob. Carry a fixed 1000 rows, the depth every client already gets (`vt/snapshot/capture.go:9-11`). The knob comes in the completeness phase, so the smallest slice adds no config surface. Proposed knob `handoff_scrollback`:

| Value | Carries | Cost for 60 panes | When |
|---|---|---|---|
| `"ring"` | The whole encoded ring via `CopyScrollback`, a byte or so per cell, no decode (`docs/perf.md:2797-2810`) | ⚠️ Not measured through `CopyScrollback`. The packed 10,000-row figure is 237–291 MB of manifest, with 3.7–5.7 s capture serially | Fidelity first |
| `"snapshot"` (**proposed default**) | 1000 rows, the same depth a client gets on attach (`vt/snapshot/capture.go:9-11`) | 25–34 MB. Capture 0.39–0.65 s serially, 0.04–0.07 s on 18 workers | Matches what a client can already scroll without a round trip |
| `"none"` | The screen (and the main screen under the alternate one) | 1.3–2.2 MB. Capture 0.02–0.04 s serially | Smallest pause. For users who want no history, like this user |

- Open question: should `persist_scrollback = false` imply `handoff_scrollback = "none"` when the knob is unset? This spec proposes **no**: they answer different questions.

## 4. Performance and visual considerations

### 4.1 Pause and what a chatty process experiences

- **Kernel buffer, slave to master (measured).** A chatty pane **blocks in `write()`** once it fills: it does not lose data and does not error. On both OSes a blocking writer of 200,000 bytes with the master unread for 1 s completed with every byte intact once the master was read.

| OS | Buffered before the writer blocks | How measured |
|---|---|---|
| macOS (Darwin 27) | about 1,024 bytes, raw and cooked | Non-blocking writes until `EAGAIN`; kqueue `EVFILT_READ` `data` reads 1024 with the writer blocked |
| Linux 6.8 | cooked: 19,457 B with 1-byte writes, 12,288 B with 4 KB writes. raw: 20,480 B with 1-byte writes, 11,776–15,360 B with 4 KB writes | Same. The blocked writer sits in state S, wchan `wait_woken` |

- **Effect on agents.** An agent streaming tokens blocks on stdout for the pause. Its network sockets are unaffected. A pause under one second is invisible to an LLM (large language model) API stream. An agent's own `tuios` CLI calls during the pause queue in the inherited listener's backlog. That backlog is bounded by `somaxconn`: 128 by default on macOS, 4096 on Linux 6.8. ⚠️ Not verified under load.
- **Pause, from measured parts (60 panes, pure Go emulator).**

| Part | Screens only | 1000 rows | Source |
|---|---|---|---|
| Capture | 0.02–0.04 s serially, 0.002–0.004 s on 18 workers | 0.39–0.65 s serially, 0.035–0.07 s on 18 workers | `docs/design/live-handoff-probes/measure/capture_apply.txt` |
| Exec plus Go init (tuios, 34 MB binary, warm) | 11.4 ms with an empty heap, 16.7 ms with 200 MB, 31.3 ms with 1 GB | same | `docs/design/live-handoff-probes/macos/p3/main.go` |
| Apply | 0.021–0.023 s serially, 0.006 s on 18 workers | 0.29–0.35 s serially, 0.09–0.10 s on 18 workers | `docs/design/live-handoff-probes/measure/capture_apply.txt` |
| Sum | about 0.05–0.1 s | about 0.7–1.0 s serially, about 0.13–0.17 s plus exec in parallel | |

  - For comparison, fork plus exec of tuios to its first byte: p50 11.7 ms, p95 15.8 ms.
  - The first exec of a newly written binary on macOS costs 0.3–0.5 s more. The preflight on the same inode keeps it out of the pause (section 2.1).
  - At 10,000 rows: capture 3.7–5.7 s serially or 0.31–0.58 s on 18 workers, apply 2.6–3.1 s or 0.6–0.77 s.
  - Measured on the implementation, the same 60 busy panes (PR 4 artifact): the quiesce of all 60 takes 0.2–0.4 ms; capturing, encoding and writing the 25.9 MB manifest on 8 workers 66–91 ms; the apply 165–181 ms (above); and the pause from the first pane stopping to every pane reading again 298–306 ms, which includes the exec, Go init, config load, reading the manifest and adopting the sessions. The preflight, before anything pauses, is 0.43–0.48 s for a newly written binary. A kept-open `yes` pane held 1024 bytes in the kernel when the panes stopped, read through kqueue, as measured outside tuios.

### 4.2 Client-visible blackout and redraw

- PR 5: the blackout ends when the user reattaches. Clients-follow step: the pause plus the first reconnect attempt (1 s first delay in `internal/app/host_reconnect.go:44-65`; a local upgrade should retry within 100 ms).
- The redraw is a full repaint. The client primes each pane from a snapshot, as on attach (`primePaneFromDaemon`, `docs/REHYDRATION.md:154`, `:587`). Nothing new is needed. The client's emulator is rebuilt from the new daemon's.

### 4.3 Fidelity that keeps applications working

| Must survive | Carried? | Source |
|---|---|---|
| Alternate screen plus the main screen under it | Yes | `vt/snapshot/state.go:51`, `:102` |
| Bracketed paste, mouse modes, DECCKM (cursor keys mode), autowrap, origin | Yes, through `GetModes()`. Synchronized output (2026) is deliberately excluded | `vt/emulator.go:1047-1072` |
| Kitty keyboard flags (both screens), modifyOtherKeys | Yes | `vt/snapshot/state.go:69-80`, `:91-92` |
| Cursor shape, DECSC (save cursor) per screen, scroll region, charsets | Yes | `vt/snapshot/state.go:56-68`, `:157-158` |
| Parser mid-sequence | Yes | `vt/snapshot/state.go:193` |
| Open grapheme cluster | **Not today.** A known gap, and the handoff format must close it (PR 3), because a quiesce can split a cluster | `internal/session/snapshot_complete_wire_test.go:298-304` |
| Kitty and sixel image pixels | Yes. The pane record carries the pictures the daemon keeps for a client that attaches, within the same byte limit | `internal/session/kitty_replay.go`, `internal/session/handoff_pane_state.go` |
| Reverse video (DECSCNM), ANSI modes other than IRM and LNM | Not implemented or not carried on the pure Go emulator | `docs/REHYDRATION.md:660-673` |
| Terminal size | The kernel winsize lives in the PTY and survives. Carry the daemon's `width`/`height` so the emulator matches. No SIGWINCH (window size change signal) is needed | |

Pictures: a client that attaches after the upgrade gets each picture of a pane from the new daemon, as it did from the old one. The program does not have to draw again. A daemon that is older than this field ignores it. After such a downgrade, a pane shows no pictures until its program draws them again.

### 4.4 Idle and event-driven budgets

- An adopted pane must not add timers. Exit detection is a blocked `Wait` goroutine, as today. The idle budgets hold: zero renders and zero idle wire bytes (`docs/perf.md:3-6`, `:37-42`, `:207`).
- The handoff code runs only during the verb. It adds no tick.

## 5. Phased plan

This follows the maintainer's numbering: PR #628 is PR 1, and it names the handoff format as PR 3 and fd adoption and the command as later PRs. Each step is shippable, and each lists its E2E tests and the negative controls that `e2e/tui/NEGATIVE_CONTROLS.md` must record. PR 2 to PR 5 together make the first user-visible feature. Only PR 2 is needed in a release **before** the first upgrade can rely on it, because its exit gate lives in the old image.

### PR 2: quiesce, gated exit wait, adopted pane (no user-visible change)

Scope:
- `PTY.Quiesce`/`Resume`: a read gate, `vtWriter` idle ack, response-pipe drain. The gate's design is prototyped and measured on macOS (section 2.4).
- `monitorExit` as a peek-then-reap behind `reapGate`, with a pure-Go peek per OS (section 2.2).
- An adopted `paneIO` built from a raw fd plus a pid, reached through `UnixPty.Control` and never `Fd()`.
- The `--adopt` daemon start path that skips the restore-time sweeps (section 2.1).
- A test-only, env-gated self-exec that hands panes to the same binary. It is not a user command.

E2E tests:
- `TestQuiesceLosesNoBytes`: a fast numbered counter, quiesce and resume in a loop, contiguous output. Control: read outside the gate.
- `TestExitDuringQuiesceKeepsStatus`: a pane exits with status 7 while quiesced, with no unread output (section 2.2: on macOS pending output holds the exit until reading resumes), then resume. The exit event carries 7. Control: plain `cmd.Wait`.
- `TestSelfExecAdoptsPanes`, test-only hook: same pids, same daemon pid, `exit 9` after adoption reported as 9. Control: CLOEXEC not cleared. A second control lets a fork happen during the exposed window (a forced hook), and the `start-server` after `kill-server` must still succeed.

### PR 3: the handoff format

Scope:
- The manifest: header, `HandoffVersion` 1, framed records.
- Records: session state, the per-pane `live` section, the packed `TerminalState` with the **open grapheme cluster**, the token key, pane pids, the event hub boot id, seq and ring, the mailbox.
- Fixed 1000-row history.
- A layout-hash test that forces a version bump when a carried struct changes.

E2E tests:
- `TestSelfExecCarriesPaneState`: the alternate screen with the main screen under it, bracketed paste and SGR mouse on, kitty flags, title stack, OSC 7 cwd, progstatus and OSC 133 marks are all equal after adoption. Controls: drop `Modes`; drop `place`.
- `TestWireCarriesAnOpenCluster` flips from known bug to passing. The test already enforces the flip.
- `TestTokenOnlyCallerSurvivesSelfExec`: a `setsid` helper outside the pane tree authenticates by token alone. Control: fresh key.
- `TestPaneViewResumesAcrossSelfExec`: no `GapBootChanged`. Control: new boot id.

### PR 4: fd adoption by a different binary, preflight, fallback

Scope:
- `daemon handoff-accepts` preflight, with the device and inode checked again before `execve`.
- `tuios.prev` hardlinked at daemon start.
- Fallback re-exec and watchdog.
- Original argv and env, listener inheritance without close.
- Adoption under a lowered GC target and bounded workers (section 3.2).
- Refusal for Windows, an embedded daemon, hosted panes, and a running verify-fan or capturing popup (section 2.3).

E2E tests:
- `TestDaemonUpgradeKeepsPaneProcesses` (section 1.4), with the binary copied to a second path. Controls are listed in section 1.4.
- `TestDaemonUpgradeRefusesAndChangesNothing`: `--binary /bin/false`, and an older baseline via `TUIOS_E2E_BASELINE_BIN` (`e2e/tui/verb_hello_term_test.go:282-300`). Same build, same pids, client still attached. Control: skip the preflight.
- `TestDaemonUpgradeFallsBackToPreviousBinary`: a test-only env var fails adoption in the new image. The daemon comes back on the old build with the same pids. Controls: remove the fallback exec; a hang in adoption must be caught by the watchdog.
- `TestDaemonUpgradeQueuesCLICallsDuringSwap`: `tuios ls` in a loop never errors. Control: close and rebind the listener.
- `TestDaemonUpgradeRefusesWhileVerifyFanRuns`: refused, and the verify result still arrives. Control: skip the refusal, and the `fanVerifies` record is lost.
- Artifact: JSON with pids, end-to-end pause ms, apply peak HeapInuse, manifest bytes, kernel buffer size and tick contiguity. The kernel buffer and capture, apply and exec costs are already measured outside tuios (Appendix A); the artifact confirms them in the real path. The macOS buffer is read from kqueue `EVFILT_READ` `data`, because FIONREAD reads 0 on a darwin master.

### PR 5: the `tuios daemon upgrade` command and client notice

Scope:
- The verb and command, with synchronous completion on hello with the new build id.
- `MsgDaemonUpgrading` and the reattach message.
- Federation, plugins, ssh-follow and hooks stopped and started.
- `unknown_verb` from an older daemon explained.

- An upgrade from inside a pane is confirmed by the person (`internal/session/upgrade_confirm.go`). The binary runs as the daemon, so a pane does not get one by asking, but someone who works entirely inside tuios has no terminal outside it. The daemon runs the preflight, then puts an ask (the `ask-human` machinery) with the answers No and Yes, marked with the binary's full path and version, and blocks the call for up to 60 s. Every attached client shows it as a modal dialog (`internal/app/upgrade_confirm.go`) naming the pane, the path and the version, with No under the cursor.
  - The proof of a person is the ask's: `answer-ask` takes only a live attach nonce, issued to a process outside every pane, and an upgrade's ask takes none over a link. The client adds that only a key pressed there answers it: keys `send-keys` or a tape put through the client, a paste and a click answer nothing, and keys in the first half second are dropped.
  - The first answer closes the ask, and the close takes the dialog off every other client. No, Esc, the wait running out, the ask dismissed or superseded, no client that could answer, and the agent features off refuse with the refusal a pane always got.
  - Yes upgrades to the file the preflight ran and the person saw: a file put at the path since is refused, at the start of the handoff and again before the exec.
  - A plugin and a non-human link are refused without a dialog. A caller outside every pane needs none.

E2E tests:
- `TestAttachedClientIsToldToReattach`. Control: no `MsgDaemonUpgrading`, so the generic daemon-lost text appears.
- `TestFederationLinkRedialsAfterUpgrade`, through the existing federation rig.
- `e2e/tui/upgrade_confirm_test.go`: a pane's upgrade confirmed at the client, refused by default, Esc and No, by the wait running out, with no client, and against keys that are not the person's; two clients; a plugin; and an upgrade from outside every pane. Controls in `e2e/tui/NEGATIVE_CONTROLS.md`.

### Later: clients follow, versions span, completeness

| Step | Scope | E2E tests (control) |
|---|---|---|
| Clients follow | TUI reattach, in-process or by re-exec as `tuios attach`, with a bounded input buffer. SSH and web reattach. tmux shim resubscribes. Herdr link refreshed | `TestAttachedClientFollowsDaemonUpgrade`, screen equal by the REHYDRATION invariant (handling of the upgrade message removed). `TestTmuxShimControlModeSurvivesUpgrade` (no resubscribe) |
| Versions span | `MinHandoffVersion < HandoffVersion`. install.sh third answer, `tuios update` hint, `just install-live`, `hosts sync --restart --live`. Ghostty capped history | `TestDaemonUpgradeFromPreviousRelease` (`MinHandoffVersion` bumped past the baseline must refuse cleanly) |
| Completeness | Hosted panes adopted. `handoff_scrollback` knob with `ring`. Kitty image re-placement. Leases. Decide default-on | One per item. Each control removes the carry |

## 6. Risks and open questions for the maintainer

Risks:
- **Post-exec hard crash.** A new image that dies before it is up (a runtime fatal error, out of memory, or `SIGKILL`) no longer ends the panes: the keeper of section 7.1 brings the old binary back with them, under a new pid. What remains: the daemon so brought back is not the panes' parent, so on Linux before 6.15 it hears a pane end without its exit status until the next restart (wait-for omits it and the window says it is not known); bytes the dead image read after it started serving are lost; and a crash of the image the keeper started, or of the new image after it released the keeper, ends every pane as a crash does today. Mitigations for those: the preflight runs init and flag parsing, the watchdog, the fallback re-exec, and the cross-version E2E.
- **Fork during the exposed-fd window.** Mitigated by stopping forkers plus `syscall.ForkLock`. One missed fork site can leak a PTY master, so the pane never hangs up, or leak the start lock, so the daemon can never start again. PR 2's fork control guards it.
- **Apply memory peak.** The new image peaks at about 2× its rebuilt heap while it applies history, up to +342 MB for 60 busy truecolor panes on 18 workers (section 3.2). With the apply on 4 workers at `GOGC=25` the implementation peaks at 124–126 MB of HeapInuse for 60 busy palette panes, against 182–187 MB at the default (section 3.2).
- **Pipe read ends.** verify-fan, `capture_stdout` popups, plugin commands and hook commands hold pipe read ends that close at exec, and the child's next write dies of SIGPIPE (section 2.3). The handoff refuses while any of them runs. A new feature that keeps a pipe read end is the same hazard, so the refusal check lists them in one place.
- **First exec of a new binary.** 0.3–0.5 s on macOS, cause not confirmed. Paid by the preflight on the same inode and by the hardlinked `tuios.prev`. An installer that swaps the file between preflight and exec forces a second preflight.
- **Silent semantic drift.** A changed meaning in a carried field passes gob decoding. The layout-hash test forces a version bump on struct change, but not on a change of meaning. Review discipline is the remaining guard.
- **Secrets in the manifest.** The pane-token key and screen contents. The file is 0600 and unlinked at open, and on Linux a memfd. It is still readable by the same user while it exists, which matches the token's stated threat model (`internal/session/pane_token.go:24-29`).
- **Embedded daemons.** `tuios-web` and the SSH server can host the daemon in-process (`internal/session/autostart.go:38-66`). They must be refused.

Settled:
- **Exec in place, not a second process** (section 2.1). Review proposed herdr's two-process design plus a small reaper that forwards exit codes, for true rollback until commit. The measurements decide against it: a second process needs two platform-specific exit-status paths (kqueue `NOTE_EXITSTATUS` that misses existing zombies on macOS, a permanent subreaper ancestor on Linux), holds about 100 MB more at peak, and saves nothing on pause (exec plus init is 11–31 ms). The maintainer may still prefer the stronger rollback. PR #628's "new daemon image" fits exec.

Open questions, with the answers the first slice takes (PR 2 to PR 5):
1. **PR split.** Is the PR 2 to PR 5 split above the plan's intended order? The branch keeps each PR's commits contiguous, so it can be split along it.
2. **Default history depth.** Fixed at 1000 rows, the depth a client gets on attach. There is no `handoff_scrollback` knob yet, and `persist_scrollback = false` does not change it: they answer different questions.
3. **Clients across a protocol bump.** A TUI client is sent `MsgDaemonUpgrading` with the new version before its connection closes. A local client whose protocol the new image serves attaches again by itself (section 2.6). One it does not serve exits with status 0 saying the daemon was upgraded, its programs are still running, and `tuios attach <session>` continues. An older client says the daemon was lost. Re-exec of the client is not built.
4. **Hosted panes before the completeness step.** Refused, with nothing changed, as are a daemon embedded in another program, a window whose process runs on another machine, a running verify-fan and a `capture_stdout` popup. There is no `--force`.
5. **Leases and in-flight verbs.** Failed with a retryable error: a JSON verb call still running or waiting when the clients are dropped is answered `daemon_upgrading`, and calling again reaches the new image. Requests stop before the manifest is written (`request_gate.go`): the daemon waits up to 250 ms for the ones in progress, and after that no request is answered ok. One that had not started waits, then ends with `upgrade_try_again`, and the client sends it again. A TUI client's keys still pass to its panes. A state push that waits is never answered, and is dropped with the connection. Leases end with their connections; pane-view takes its lease again when it reconnects.
6. **Hooks.** An event only: `daemon-upgraded`, raised once by the image that took the panes over, with the build they came from, the build that has them, and `fallback` when the previous binary took them back. No hook.
7. **install.sh default.** Opt-in in install.sh: `--upgrade-server`, or `u` at its prompt, whose default stays to leave the daemon. `tuios update` names `tuios daemon upgrade` and leaves the daemon. `hosts sync --restart` and `just restart` upgrade live first and restart only when that cannot happen, since both were asked to move the daemon anyway (section 7, "Where the upgrade is wired in").

## 7. Implementation notes

Where the implementation departs from the spec above, or settles what it left open, and why.

- **The reply forwarder.** The spec drains the terminal-response pipe at the quiesce. A blocking `Read` on that pipe cannot be drained: a reply the forwarder has taken but not yet written is in its hands, and no lock can be held around the blocking read. The forwarder now takes replies with the emulator's non-blocking `TakeResponses`, under a per-pane `respMu`, woken by `vtWriter` after each write. The emulator queues a reply only inside a write, so the wake covers every reply, and the quiesce flushes under the same lock (`internal/session/pty_quiesce.go`).
- **The read gate.** The reader takes `streamMu` before it lets `readMu` go, and holds it until its chunk is queued for `vtWriter`. So the quiesce needs no ack from the reader that it has parked: once it has seen `readMu` with the flag set, `streamMu` is next free behind the last chunk, and the marker it queues lands after it. A wake pipe beside the master gets the reader out of `poll` on `Close`, which closing the master does not do.
- **Freezing pane starts and closes.** The spec does not say what stops a pane starting or closing between the manifest write and the exec. A pane started then would be killed by the exec; one closed then would leave its descriptor number free for another file, which the new image would adopt. A manager-wide `paneLife` lock is taken for reading by `createPTY`, `ClosePTY` and `Session.Stop`, and for writing by the handoff from the manifest write to the exec. The reap gates shut first, because a reap runs the pane's exit, which may close the pane.
- **Freezing a quiesced pane.** The quiesce sets a pane's `frozen` flag under `streamMu` and `terminalMu`, so no resize is queued behind its marker and no cell size reaches its emulator after it. From then to `Resume`, a resize (from a client, the `resize` verb or a lease) and a cell size in pixels are held, not applied, and the last of each is kept. A push of the report colours is held per session the same way, from before the first pane stops, so each session's record names the colours its emulators were given. A size the coalescing of `pty_winsize.go` held back is written to the kernel at the quiesce, since its timer does not cross the exec. After the exec what was held is dropped: every client attaches again and announces its sizes and pushes its colours, and a push that differs from the carried colours tells a program with mode 2031 on that the scheme changed, from the new image. When the handoff is put back (a second preflight that fails, an exec that returns, the 5 s abandon), `Resume` applies the last size and cell size held and the session the last colours, since the clients still attached would not ask again (`TestSelfExecFreezesPaneDuringHandoff`, `TestHandoffPutBackAppliesWhatWasHeld`).
- **Hooks across the handoff.** A hook is a `sh -c` child of the daemon whose stderr the daemon reads, and one running at the exec would stay a zombie of the daemon's pid, or die of SIGPIPE, never waited for. Each hook takes a pipe hold while it runs (see "Pipes the daemon reads"): the handoff is refused while one runs, waits briefly for one that started since that check, and from the point the holds shut every hook fired waits for them in its own goroutine. A put-back opens the holds and the waiting hooks run. The exec ends them before they started: an event in that span (a focus change, a workspace switch, an agent state the settle timer reports) fires no hook. They are not carried in the manifest, which is written before the span ends (`TestHandoffHoldsHooks`).
- **What is carried.** A pane is carried when a window in its session's state names it. A PTY no window names (one whose window was being added as the handoff started) is not, and its program sees its terminal hang up at the exec, as the `new-window` that made it sees its connection drop. The slave copies are not closed by hand: they are close-on-exec, so the exec closes them. A pane's exit action is a closure, so the manifest carries what it is built from: `KeepOpen`, `CloseOnExit` (new-window's `close_on_exit` and a plugin's pane) and the window's own `Popup`. Section 7.3 lists every other thing a window holds outside the manifest's state, and which of them are carried.
- **Panes on other machines refuse.** A window whose process runs on another host (`WindowState.Host`) has a stream over a federation link, not a descriptor here, so a handoff is refused while one exists, as for hosted panes.
- **The commit point.** The verb that starts a handoff answers once the fallible steps are done, and the commit (closing the clients and the exec) runs after the reply is written, through the connection's takeover. A prepared handoff that is not committed within 5 s is put back.
- **The manifest.** The daemon record is JSON, because the event ring and the mailbox are JSON types; the pane records are gob. The new image reads the whole manifest before it applies anything, about 26 MB for 60 busy panes. The layout test hashes the handoff's own record types and only names the types they carry from elsewhere (`SessionState`, `TerminalState`, the events, the mail), whose fields are only ever added to.
- **The open cluster.** It is carried through an optional interface of the snapshot package that the pure Go emulator implements; libghostty-vt keeps its own and carries none. The change is in `tuios.dev/vt`, so its pin moves to a pseudo-version of that commit until vt is tagged.
- **The fallback loop.** An image started as a fallback carries `TUIOS_HANDOFF_FALLBACK=1`, and does not fall back again: if it cannot adopt the panes either, it ends, and the panes hang up as in a crash. The variable is removed from the environment once the adoption has gone through, so no pane inherits it.
- **Keeping the previous binary.** On Linux the daemon keeps an open descriptor of `/proc/self/exe` from its start, and nothing is linked or copied: the handoff carries the descriptor across the exec (the manifest's `fallback_fd`), the fallback execs it as `/proc/self/fd/N`, which is the kernel's own `fexecve`, and the adopting image closes it once the adoption has gone through. Some file systems do not start a file that has no name left: on overlayfs, the root of most containers, `execve` of the descriptor of a removed file fails with `ENOENT`. So before anything pauses, the daemon starts the kept file once and ends it at once (`prevBinary.startable`). If that fails, it copies the file into a sealed `memfd` and tries that. The copy is then the fallback of this upgrade, for the keeper too. Its memory, as large as the binary, is free when the new image closes the descriptor or when the upgrade is put back. A daemon that did fall back runs from the copy, so it holds that memory until the next upgrade. The copy carries the path of the binary as its name, so the daemon still finds the `tuios` command it gives to its panes. If neither starts, the upgrade is refused with nothing changed. A root-owned install would otherwise be copied and hashed at every start, since `protected_hardlinks` refuses the link. Elsewhere `tuios.prev` is kept under the daemon's state folder (`<state>/handoff/`, per server). A daemon running inside another program, or on a platform with no handoff (Windows), keeps none and refuses to hand off. A copy, made where a hard link would cross file systems, is checked by its SHA-256 at upgrade time; a link by its inode. An image a handoff made keeps its binary last, after its keeper has stood down, because the keeper would exec that file; it holds `prevMu` from before it serves until then, so an upgrade asked for in that span waits for the copy rather than being refused (found on Linux, where the copy of about 45 MB was slow enough to hit, `TestDaemonUpgradeRightAfterAnUpgrade`).
- **Pipes the daemon reads.** Besides a fan check and a capturing popup, a plugin command (stdout and stderr) and a hook command (stderr) are read on pipes, and each takes a hold while it runs. The handoff is refused while any hold is taken. Once the panes are frozen the holds are shut until the handoff is put back: a hook that fires meanwhile waits, so it runs if the handoff is put back and never starts if it goes through, and a plugin command is refused with `plugin_host_upgrading`. A plugin whose startup command runs as a service holds the daemon for as long as it runs, so the plugin has to be turned off for an upgrade.
- **A fallback that cannot run.** When the watchdog fires and the fallback exec fails, or there is no fallback to run, the adopting image exits rather than hold every pane and serve nothing, and the panes hang up as in a crash.
- **The preflight refuses a binary someone else could have put there.** One owned by neither the daemon's user nor root, or writable by its group or others, is refused before it is run. `tuios daemon upgrade` makes the same check before its own run. On Linux the daemon checks an `O_PATH` descriptor of the binary (close-on-exec) and runs the preflight and the exec through it (`/proc/self/fd/N`), so renaming a folder on the path cannot change what runs; a script keeps the path, and the new image writes back its name, which the exec set to N (an image started from an execute-only file cannot, and keeps N). Other systems, darwin among them, have no `/proc/self/fd`: the daemon opens the binary to read, checks the open file, clones that open file (`fclonefileat`, APFS) or, where it cannot, copies its bytes into a new 0700 folder `exec-*` in the handoff folder (refused if that folder is not the user's or others can write it), and runs the preflight and the exec on the copy, named `tuios`. The copy keeps the binary's `com.apple.quarantine` mark, so Gatekeeper judges a downloaded binary as it would by its path. Measured on macOS 27 (arm64, a 43 MB release build): the clone takes 0.3 ms, a written copy about 40 ms, each SHA-256 pass about 30 ms, and the first run of the new file about 475 ms, all in the preflight, before anything pauses. The pause itself is unchanged (31 to 57 ms against 29 to 42 ms by path, no panes), and the copy passes `codesign -v --strict`. A hard link is not used: it moves the change time of the binary the person confirmed, and fails across file systems. The copy's SHA-256 is checked after the preflight, outside the pause, and its identity by one stat in `commit`. On darwin the new image's `os.Executable` names the copy, so the copy lives as long as that image; the image that adopts the panes from it removes it (`TUIOS_HANDOFF_OLD_COPY`). A script, a binary the user cannot read, and a copy that cannot be made keep the path, so for those the binary belongs in folders no other user can write. `daemon handoff-accepts` prints the manifest range it reads, its backend, version and system; the protocol ranges the spec lists are left out until the client-follow step checks them.
- **Where the upgrade is wired in.** Section 1.2 named `hosts sync --restart --live`, `just install-live` and a third answer in install.sh. Every path instead goes through one helper, `tuios daemon upgrade --or-restart`, which upgrades live and restarts only when the upgrade could not start, with nothing changed: a daemon from before live upgrades (`unknown_verb`), a refusal, a binary that fails the preflight, a protocol mismatch, Windows. The restart runs the new binary's own `kill-server` and `start-server` on the same server. A binary that fails the owner and mode check is refused before anything runs it, never restarted or started with. The restart pins the file it checked and compares it before each of its three runs by path, as the live path pins the confirmed file, and reports `restarted` only when a daemon other than the old one answers after `start-server`. A fallback to `tuios.prev` is never followed by a restart, because every program still runs and the failure needs reading. `hosts sync --restart` runs the helper on each host with the binary it installed, so there is no `--live` flag: a restart was already asked for, and a live upgrade ends less. From a pane of this machine's daemon, `--local` upgrades live only, without `--or-restart`, since a restart would end the command's own pane: the daemon asks the person in its dialog, and anything but Yes leaves it on the old version with a note. The helper itself never restarts a running daemon from a pane, for any refusal (`unconfirmed` in its JSON when the refusal was the dialog's), and `just restart` from a pane drops `--or-restart` so a daemon from before live upgrades is left too. A `--binary` without the helper restarts the old way. `just restart` runs the helper with the tuios on PATH. install.sh gains `--upgrade-server` and the third answer, and never restarts on a refusal, since nobody asked for a restart. `tuios update` names the command and leaves the daemon. There is no flag to force the plain restart in `hosts sync`; `tuios kill-server` on the host, then `hosts sync --start`, does it.


### 7.1 The keeper: a crash of the new image after the swap

The fallback and the watchdog are code in the new image, so they cannot help when that image dies hard: a fatal runtime error (a concurrent map write, a panic in a goroutine no recover covers), the out-of-memory killer, `SIGKILL`, or the kernel killing the image as it starts (on macOS a code-signature refusal kills the process after `execve` has already replaced it). The new image is then the only process holding the masters, and every pane's program gets its hangup. The keeper closes that window (`internal/session/handoff_keeper.go`, `handoff_keeper_unix.go`).

**Mechanism.**
- Before any pane stops, the old image starts `tuios.prev daemon handoff-keeper --hold=<fds> -- <restore argv>` with `syscall.ForkExec`, in a session of its own, under `ForkLock` for reading. Its file list is exactly stdin, stdout and stderr on `/dev/null`, one end of a socket pair at 3, and from 4 on a copy of every descriptor the exec carries: the manifest (made, empty, before the keeper starts, written once the panes stop), each pane's master, the listening sockets and the start lock. `os/exec` is not used, because its `ExtraFiles` call `Fd()`, which turns a listener's shared file description blocking.
- The daemon's end of the pair is close-on-exec like everything else, is carried across the handoff's exec (it is in the manifest's daemon record and the exec's descriptor list) and across the in-place fallback's exec (it is in `adoptFallback`'s list).
- The image that is up writes one byte and closes the socket as its last step of adoption, after it serves, and reaps the keeper by pid: the keeper is the old image's child, so it is the new image's child too. A handoff put back, an exec that fails, or a `shutdown` (kill-server, `SIGTERM`) releases it the same way.
- The keeper blocks in `read`. A byte means stand down, and it exits. End of file (or a reset) means every copy of the daemon's end is closed, which happens only when the daemon's process is gone. It then sets close-on-exec on its socket and execs the restore argv (`tuios.prev` with the daemon's own flags and `--adopt-fd=K`, K as the old image numbered it), with `TUIOS_HANDOFF_FALLBACK=1` and `TUIOS_HANDOFF_KEPT` mapping each number the manifest names to the number the keeper holds it at.
- The image so started maps the manifest's descriptor numbers through `TUIOS_HANDOFF_KEPT` and adopts the panes as a fallback does, from the manifest: the emulators are rebuilt from the snapshots, and the programs' output since then is still in the kernel buffers. Nothing is snapshotted again. It reports `fallback` and `recovered` (the `hello` `upgrade` field, the `daemon-upgraded` event's state, and `tuios daemon upgrade`), and it does not fall back again.

**Why this shape.** Go cannot fork without exec, so options (a) and (b) of the brief are one design here: a child started before the exec. Passing the descriptors by inheritance needs no `SCM_RIGHTS`. Death is detected by end of file on a socket, which is portable, fires on `SIGKILL`, costs no polling, and avoids `PR_SET_PDEATHSIG`, which on Linux fires when the forking thread exits and so can fire at the old image's own `execve` in a multithreaded Go process. Being the daemon pid's child across the exec is what lets the new image reap it. When the daemon dies, the keeper is reparented to init or launchd and becomes the daemon itself by exec, so nothing is left to reap. The keeper costs one fork and exec of a binary already warm (the hard link of the running image), before the pause. Measured with `TestDaemonUpgradeMeasuresABusyDaemon` (60 busy panes, 1000 rows each), two runs each on the same machine: the pause from the first pane stopping to every pane reading again was 283 and 301 ms without the keeper (the build before it) and 286 and 293 ms with it, so no change within the noise. The command's end-to-end time was 762 and 785 ms without and 958 and 760 ms with; the 958 run had a 634 ms preflight against about 440 ms in the others, so the keeper's own start is not separable from that noise.

**What a recovery loses.**
- The daemon's pid: it is the keeper's pid now, and the pid file says so. The panes keep their pids, terminals and screens, but their parent died, so they belong to init or launchd (or a Linux subreaper above the daemon). `monitorExit` sees `ECHILD` from its peek and waits through the kernel's process events instead (`waitForeignExit`): on macOS kqueue `EVFILT_PROC` with `NOTE_EXITSTATUS` gives the real status of a non-child (section 2.2, `p1`); on Linux a pidfd says the process ended, and from 6.15 its `PIDFD_INFO_EXIT` gives the status once the new parent has reaped it. On an older Linux the status is lost: wait-for omits `exit_code`, and a kept-open window says "The program ended. Its exit status is not known." This lasts until the daemon next restarts, which ends the programs anyway.

**Exit status after a recovery on Linux: why a pidfd, and why not a subreaper.** When the image dies its children (the panes and the keeper) are reparented to the nearest `PR_SET_CHILD_SUBREAPER` process among the dead image's own ancestors, or to init. The keeper is the dead image's child, a sibling of the panes and not their ancestor, so making it a subreaper, before or after its exec, changes nothing for them; making the daemon a subreaper does not help either, since it is the process that died. Only a subreaper above the daemon from its start would get the panes, and that is the permanent extra process section 2.1 rejects, whose own upgrade is the next problem. The other ways to a non-child's status are worse: `waitid` (`P_PID` or `P_PIDFD`) from a non-parent is `ECHILD`; `/proc/<pid>/stat` field 52 shows it only while the zombie is unreaped, and init reaps at once; `PTRACE_SEIZE` would report it, but Yama's default `ptrace_scope=1` refuses a non-ancestor, and a traced pane could no longer be debugged itself; a parent process per pane changes what a pane's pid is, which pane tokens, agent detection and `list-windows` rely on. Linux 6.15 records a process's status for anyone holding a pidfd to it (`PIDFD_GET_INFO`, `PIDFD_INFO_EXIT`), when the process is reaped. `waitForeignExit` holds such a pidfd already, so after poll fires it reads the status, polling up to 2 s for the reap (`pidfdExitStatus`). Measured with a probe (a grandchild that exits 9 after its parent is killed): on 7.0 (Ubuntu 26.04) the status reads 9, 11 ms after poll fires, once init has reaped it; on 6.8 (Ubuntu 24.04) the ioctl fails with `ENOTTY`. On 6.13 and 6.14 the ioctl exists without the status and answers `ESRCH` once the process is reaped, so those read as lost too. A pane that ended before the restored image opened its pidfd is lost on every version.
- Connections the dead image had accepted. Callers in the listener's backlog are answered by the image the keeper started.
- When the image died after it started reading the panes (the `serve` point below), what it read: the restored emulators start from the manifest's snapshots, so that output never reaches them. In the E2E run of that case the counter had one gap. Plugins and federation children the dead image started are orphaned, and end when their pipes do.

**Failure modes.**

| When or what | What happens |
|---|---|
| The exec itself fails (returns) | The old image puts everything back and releases the keeper, which exits; the old image reaps it |
| The new image dies at any point from `execve` to the end of adoption: before Go init finishes, while reading the manifest, while rebuilding emulators, after the fallback is disarmed and serving has begun | Its end of the socket closes with the process. The keeper sees end of file and execs `tuios.prev`, which adopts the panes under the keeper's pid |
| Adoption fails cleanly or hangs | The in-place fallback re-execs `tuios.prev` in pid P, carrying the keeper's socket; that image releases the keeper |
| The in-place fallback image dies too | The keeper restores, a second try of `tuios.prev`, now as a non-parent |
| The image the keeper started dies | The panes end, as in a crash. There is no keeper of the keeper |
| The new image dies after it released the keeper | An ordinary daemon crash: the panes end |
| Release racing a crash | The byte is in the socket before the close, and the keeper reads data before end of file. A crash after the write is the row above; one before it is a recovery. There is no third outcome |
| The old image dies after starting the keeper and before its exec | The keeper restores from the manifest. If the manifest is complete the panes are taken back; if not, the restored image refuses it and exits, and the panes end, as they would have without the keeper |
| The keeper dies (killed) before the release | The new image loses only the protection. Its release write fails with `EPIPE` (Go returns it as an error for descriptors other than 1 and 2, with no `SIGPIPE`), and it reaps the dead keeper |
| A deliberate stop of the new image before it is up (kill-server, `SIGTERM`) | `shutdown` releases the keeper first, so a daemon stopped on purpose is not brought back. Only a death the image did not choose leaves the socket closed with no byte |
| Two daemons | The keeper acts only when every copy of the daemon's end is closed, and both execs carry it, so the daemon's process is gone. One process serves the listener at any time; the start lock's open file description is held by the keeper throughout, so no `start-server` wins it in between |
| Descriptors leaking into pane programs | The keeper starts before any descriptor loses close-on-exec, from a file list that names only what it holds; no pane can start (the handoff holds `paneLife`). The keeper starts nothing but its final exec, and the image it starts sets close-on-exec on every descriptor it adopts. Its socket is set close-on-exec before that exec |
| The keeper outliving a successful upgrade | It exits on the release byte, written as soon as the new image serves. In every E2E run the first `ps` after the new image answered already listed no keeper (that one `ps` took 74–86 ms) |
| Zombies | The image that releases the keeper reaps it; the old image reaps it on a put-back. A keeper that restores is the daemon; the dead image is reaped by its own parent. `TestDaemonUpgradeKeeperStandsDown` checks the daemon has no defunct child after an upgrade |
| Idle cost | None after the release: the keeper has exited and been reaped. Before it, one process blocked in `read` |
| An older new binary that knows no keeper | It would never release it, and a later kill-server would look like a crash. The keeper record moved `HandoffVersion` to 3, so the preflight refuses such a binary |

**Tested.** `TestDaemonUpgradeSurvivesACrashOfTheNewImage` ends the new image with `knob handoff_crash`: `SIGKILL` at the top of `RunAdopted`; a panic in a goroutine of its own after every pane is rebuilt and before the fallback is disarmed; `SIGKILL` after it serves and before the release; and a failed adoption whose in-place fallback is killed too. `TestDaemonUpgradeKeeperStandsDown` covers the keeper's life when nothing goes wrong. `e2e/tui/NEGATIVE_CONTROLS.md` records a control per piece. The tests check, on every platform, that a pane does not read as exited while its program runs after the recovery, that it is heard when it exits, and that wait-for and the kept-open window give its status where the kernel tells a non-parent (macOS, Linux 6.15 and later) and name it as not known elsewhere.

### 7.2 Linux

Run on 2026-10-17 on Linux arm64, in a Debian 13 container (Go 1.26.9, `CGO_ENABLED=0`, 3 CPUs) on colima's Ubuntu 24.04 kernel 6.8, and the handoff tests again on an Ubuntu 26.04 VM with kernel 7.0. Every live-handoff E2E test passes in the container, with the default seccomp profile (nothing needed a wider one), the hosts-sync and install-script ones included; on 7.0 the `daemon upgrade`, self-exec, quiesce and keeper tests pass (the VM has no Go or ssh for the others). `go build`, `go vet` and the unit tests of `internal/session`, `internal/ptyspawn`, `cmd/tuios` and `vt` pass.

- **Found and fixed.** An upgrade asked for the moment a new image answered was refused with "this daemon kept no copy of its binary", because the image keeps its binary only after it serves, and a copy (the binary on another file system than the state folder) took long enough to hit. Section 7, "Keeping the previous binary".
- **The keeper on Linux.** The four crash points of `TestDaemonUpgradeSurvivesACrashOfTheNewImage` recover with every pane, from the memfd manifest the keeper held; the keeper is gone within the first `ps`. The restored daemon reads a pane's real status on 7.0 and names it as not known on 6.8 (section 7.1).
- **Busy daemon** (`TestDaemonUpgradeMeasuresABusyDaemon`, 60 panes, 1000 rows, two runs, 3 CPUs): paused 515 and 517 ms (capture 162–163 ms, apply 318–321 ms), the command 574 and 578 ms end to end with a 4–5 ms preflight, manifest 25.9 MB, apply peak heap in use 127 MB, nothing pending in any pane's kernel buffer when it stopped. The pause is longer than macOS's 283–301 ms on 18 cores, from fewer cores for the capture and the apply; the command is shorter, since Linux pays no first-exec cost for a new file.
- **Not checked on Linux.** Whether a process with unread output on its master is reapable (section 2.2): `TestExitDuringQuiesceKeepsStatus` passes, but it exits with no pending output by design.

### 7.3 What a window holds outside the session state (handoff version 4)

The session state, the pane records and the daemon record of versions 2 and 3 carried the screen, the stream and every field of `WindowState`. What the daemon holds about a window, a pane or a session outside those was rebuilt fresh by the new image, or not at all. Version 3 already carries one such record, the cards this daemon's panes hold on other machines (`far_holds`), and rebuilds the other task state from the cards (`loadStores`); version 4 reads it as written. Version 4 carries the part of it a person or a program can see. The inventory, field by field (`PTY` in `internal/session/session.go`, `Session` beside it, `Daemon` in `daemon.go`):

| Field | Carried in v3 | Visible if lost | Decision |
|---|---|---|---|
| Pane: close on exit (`close_on_exit`, plugin panes): a closure | no | yes: the window stays open, empty, when its program exits with no client attached | carried, `handoffPane.CloseOnExit`, from `PTY.closeOnExit` |
| Pane: popup closes on exit | rebuilt from `WindowState.Popup` | yes | rebuilt as before, and now also run for a popup whose program the old image reaped before the manifest and whose close it had not run |
| Pane: kept open, exit status | yes | | carried |
| Pane: grant-table entry and its removal on exit | rebuilt from `WindowState.Grants` | | rebuilt as before |
| Pane: protocol mark's removal on exit (`start-agent --protocol`) | no | no: the mark of a dead pane admits nothing | rebuilt with the mark |
| Pane: a waiting new-window or popup caller's exit status (`popupExit`) | no | no: the waiting call ends with `daemon_upgrading` | not carried |
| Pane: cell size in pixels | no | briefly: the kernel keeps the window size until the next resize, which writes no pixels until a client reports its cell | not carried (section 2.3) |
| Pane: a window size the coalescing held back (`winsizeHeld`, its timer) | no | yes: the program keeps the size before the burst until the next resize, while the daemon and its clients lay it out at the new one | written to the kernel at the quiesce, so the record's size is the kernel's |
| Pane: asked size, size leases, lease timer | no | no: a lease lives as long as its stream, and a stream that resumes sends its lease again | not carried |
| Pane: last OSC 9;4 report (`lastProgress`) | no | briefly: a harness rule that reads it misses it until the harness reports again, which it does on every step | not carried |
| Pane: how long the running command had the full screen (`Alt`, `AltSince`, `AltRun`) | no | yes: an editor that ends after the upgrade counts as a long command and can raise its notice | carried, in `handoffLive.Shell`. An older image reads the record without them, so the version stays |
| Pane: detection and screen-scan pacing, parked notifications, the run claim, pacing and coalescing counters | no | no | not carried |
| Pane: session the pane was made in (`sessionID`) | no | no: the owner is carried, and that is what every callback reads | not carried |
| Session: created and last active | no | yes: every listing of sessions is in order of creation, and a call naming no session acts on the one active last; both came out in the daemon's map order | carried, `Created`, `LastActive` |
| Session: last used, start folders | yes | | carried |
| Session: workspace return (`returnTo`) and trail | no | yes: a workspace that empties (the end of an `xpanes` run) goes to the lowest workspace with panes, not where the person came from | carried, `ReturnTo`, `WorkspaceTrail` |
| Session: report colours (OSC 10, 11, 4) | no | yes: until a client attaches, a program asking is told black and white, and a program with mode 2031 on is then told the scheme changed | carried, `ReportColors`, given to each emulator before its snapshot is applied |
| Session: agent bookkeeping (claims, harness pids, subagents, turns, holds, completion marks, agent start folders) | no | partly, for a short time: a report's precedence over detection, the subagent list and turn timing return with the agent's next hook or the next detection pass | not carried: agent-state completeness step |
| Session: the transcript file of each pane, and the ones before it | no | yes: a harness names its file once, in a report. The search of the maintenance pass finds only a file that belongs to a running harness it knows, so the thread of the pane could stay empty | carried, `Transcripts` and `PastTranscripts`. The new daemon follows the files again once it serves |
| Session: per-client state (push origins, focus versions, tree ops, size policy and reserve), listing caches, viewer counts, save timers | no | no: rebuilt as clients attach | not carried |
| Daemon: plugin that opened a pane (`plugins.panes`) | no | yes: `plugin.pane.focus` and `plugin.pane.close` answer `plugin_pane_not_found` | carried, `PluginPanes` |
| Daemon: protocol panes | no | yes: `list-agents` loses the protocol, and the pane's `request-approval` falls back to `[agents.approvals]` | carried, `ProtocolPanes` |
| Daemon: pane creators | no | yes, with the agent features off: a pane can no longer type into a pane it opened | carried, `PaneCreators` |
| Daemon: moved windows | no | yes: a hook in a moved pane names the session in its `TUIOS_SESSION` and gets `window_not_found` | carried, `MovedWindows` |
| Daemon: delivery queue (`queue-prompt`) | no | no: the message log keeps it. A prompt that was being typed waits for an answer in the Inbox | carried, `Queue`: each message with its id, sender and parts, and when each pane was last typed into. The upgrade first closes the queue and waits up to 5 seconds for a message being typed. A message that was typed and sent is not carried, so it is never typed twice. A message the agent did not take is carried as stalled and watched again. A mail wake is carried with the mail (`MailWakes`) |
| Daemon: agent activity rings (`agent-activity`) | no | yes: the recap is empty until the agent's next event | not carried: completeness step |
| Daemon: paste buffers | no | yes, but not per window | carried, `Buffers`: at most 16 MiB by default, with names, owners and the next automatic number |
| Daemon: Inbox question an outbound `ship` call waits on | no | rarely: a caller that comes back with its `request_id` after the upgrade is asked again | not carried |
| Daemon: last prompt each window was answered on (`respond`) | no | rarely: a second answer to the same prompt is not caught as a duplicate | not carried |
| Daemon: herdr workspace metadata tokens | no | until the tool reports again; they expire | not carried |
| Daemon: herdr sequence numbers, per-pane rate buckets, connection counts | no | no | not carried |
| Daemon: paste image files written (`pastes.written`) | no | no: the files stay on disk, and are not deleted when this daemon stops | not carried |
| Daemon: hooks whose events come from the shut of the pipe holds to the exec | no | rarely: the hook of a focus change, a workspace switch or an agent state in that span does not run | not carried, deliberately: each waits on the pipe holds, runs after a put-back, and ends unstarted at the exec (section 7, "Hooks across the handoff") |

`TestEveryDaemonFieldIsCarriedOrNamed` holds this inventory: it fails for a field of the daemon's state that no record carries and that has no reason to be left out.

**Failure modes, written down before the change.**

| Case | What happens |
|---|---|
| A `close_on_exit` program exits during the quiesce, before its pane's reap gate shuts | The old image reaps it and queues the close. If the close runs before the manifest, the window is not carried. If it is queued behind the handoff's `paneLife` lock, the pane is written down as exited with `CloseOnExit`, and the new image runs the close once its panes have started. The same holds for a popup |
| It exits after the gates shut and before the exec | It stays a zombie of the daemon's pid. The new image reaps it with its status, and the onExit it built from `CloseOnExit` closes the window. `TestSelfExecClosesCloseOnExitWindows` holds the handoff for 3.5 s across such an exit |
| It exits after the new image is up | The rebuilt onExit closes the window, as before the handoff |
| An image of version 3 or older is offered a manifest of version 4 | Its preflight answer reads `"handoff":[2,3]` (`[2,2]` from version 2), so the daemon refuses with nothing paused, and `tuios daemon upgrade` refuses before it calls the verb. A manifest that reached it anyway is refused by `checkHandoffVersion`, which runs before anything is adopted, so the fallback takes the panes |
| An image of version 4 reads a manifest of version 2 or 3 | Every new field is absent, and reads as empty: no window closes on exit, no return, no colours, no records. That is what an older image adopted, so `MinHandoffVersion` stays 2. `TestDaemonUpgradeAcrossHandoffVersions` upgrades an older daemon to this build |
| The fallback after a version change | `tuios.prev` is always the binary of the image that wrote the manifest, kept at its start and checked by inode or SHA-256 at the upgrade, so it reads its own version. An upgrade from an older version that fails to adopt falls back to the older binary, which adopts its own manifest; `TestDaemonUpgradeAcrossHandoffVersions` runs it |
| The CLI and the daemon are different builds | The CLI's preflight checked the binary against the CLI's own version. It now checks it against the version the daemon's `hello` reports (`handoff`), and leaves the check to the daemon when the daemon does not report one |
| Report colours applied after the snapshot | A program that turned on mode 2031 would be told the scheme changed from the emulator's own black. The colours go into each emulator before the snapshot, while no mode is set, and `installPTY` gives it the same colours again, which is no change |

Each carried field has an E2E test and a negative control: `e2e/tui/handoff_settings_test.go`, and `e2e/tui/NEGATIVE_CONTROLS.md` under "Live handoff".

### 7.4 Unsaved Inbox items and review notes (handoff version 5)

The daemon submits each changed store once before it captures the manifest.
If a write fails or exceeds the save deadline, the daemon logs the problem and includes the unsaved data in the manifest.
The next daemon restores that data before it resumes normal saves.
It reads the file for a store that has no snapshot in the manifest.

Version 5 reads manifests from versions 2 through 5.
An older daemon cannot read the new snapshots.
Preflight therefore refuses a live downgrade to version 4 or earlier.

### 7.5 Saves on a slow disk

A save normally ends with an fsync, and a busy disk can take many seconds for one.
The new image reads the files through the same kernel, so the handoff needs each file to be written and renamed.
It does not need the fsync.

1. Before anything pauses, the daemon stops the fsync of its saves. It waits up to 30 seconds for an fsync that already runs, because an exec cannot end a thread in one. Panes, clients and keys work as normal during this wait.
2. From then until the exec, each save writes and renames its file, and leaves out the fsync. The manifest has no fsync either: its file has no name, and only the new image reads it.
3. The new image runs the missing fsyncs after it adopts the panes. When the handoff is put back, the old image runs them.

A power loss between steps 2 and 3 can lose the changes of that time.
A crash of the daemon cannot.

If the disk does not finish within 30 seconds, the upgrade is refused and the message names what is still being saved.
If a write fails, such as on a full disk, the upgrade is refused at once and the message names what is not saved.

A stop has the same problem. The daemon gives a normal save 2 seconds. Then it waits up to 30 seconds for the fsync that runs, and writes the rest without one. `kill-server` waits up to 60 seconds for the daemon, and says after 5 seconds that it still waits.

## Appendix A: measurements made for this spec

The probes are short scratch programs, kept with their raw outputs under `docs/design/live-handoff-probes/`. None touches a running tuios daemon; the heap measurement starts its own throwaway one. Each finding was rerun independently, and each mechanism claim has a negative control.

**macOS** (Darwin 27 arm64, Go 1.26.9, creack/pty v1.1.24). Directory `docs/design/live-handoff-probes/macos/`. Rerun from that directory: `clang -O2 -o p1 p1_kqueue_proc.c && ./p1`, and for N in 2, 3, 4: `GOWORK=off GOFLAGS=-mod=mod go build -o pNbin ./pN && ./pNbin`.

| Probe | What it does | Result |
|---|---|---|
| `p1_kqueue_proc.c` | A separate watcher process registers kqueue `EVFILT_PROC` on a non-child, before and after it reparents to launchd, and on a zombie | `NOTE_EXIT\|NOTE_EXITSTATUS` delivers the real wait status (`data=0x900` for exit 9) in every case that registers. `NOTE_EXIT` alone gives `data=0`. A zombie or reaped target fails with ESRCH and no event |
| `p2/main.go` | Opens a PTY master with `pty.Open`, tests poll, select and kqueue readiness, end of the slave side, FIONREAD, and a child that writes then exits; runs a read-gate prototype for 200 quiesce cycles of a 199–344 MB stream | All three readiness calls work, no POLLNVAL. EOF is `n=0, err=nil`, POLLIN\|POLLHUP, `EV_EOF data=0`. FIONREAD reads 0; kqueue `data` reads 1024 with the writer blocked. The exiting child is not reapable while its output is unread. The gate: 0 reads during quiesce, sha256-exact after resume; lock acquire p50/p99/max about 2/14–17/22–30 µs |
| `p3/main.go` | Times tuios `--version` and a minimal Go program: fork plus exec to first byte (50 runs), `syscall.Exec` in place from a process holding 0, 200 MB and 1 GB of touched heap, and the first exec of 5 freshly copied binaries | Fork plus exec p50 11.7 ms, p95 15.8 ms. In place: 11.4, 16.7, 31.3 ms. First exec of a new inode: tuios p50 318 ms, max 531 ms |
| `p4/main.go` | Exec in place as in section 2.1: two children (`exit 7` before exec, `sleep 1; exit 9` after), a unix listener with a queued connection, a flocked lock file, CLOEXEC cleared, `syscall.Exec` on itself. Then the reap hazard: a goroutine in `cmd.Wait` across the exec, and the two-step wait with a cgo `waitid`, a raw `SYS_WAITID` and a kqueue peek | Same pid. Lock still held from another process. `net.FileListener` accepts the queued connection. `Wait` returns 7 and 9. A blocked `cmd.Wait` reaps a child that exits before exec, and the new image gets ECHILD. Every two-step variant keeps the status. Control, CLOEXEC not cleared: the other process gets the lock, and `FileListener` fails with EBADF |

**Linux** (kernel 6.8.0-100-generic, Ubuntu 24.04 aarch64 VM under colima, `golang:1.26` image, Go 1.26.9, creack/pty v1.1.24). Directory `docs/design/live-handoff-probes/linux/`, output in `out.txt` and `rerun.txt`. Rerun from that directory: `tar c . | docker run --rm -i --init golang:1.26 sh -c 'mkdir /src && tar x -C /src && cd /src && sh run.sh'`.

| Probe | What it does | Result |
|---|---|---|
| `ptybuf.go` | Fills the slave side until `EAGAIN` with 1-byte and 4 KB writes, cooked and raw; holds a blocking 200,000-byte writer for 1 s | Cooked 19,457 / 12,288 B, raw 20,480 / 11,776–15,360 B. The writer blocks (state S, wchan `wait_woken`); every byte arrives |
| `execinplace.go` | The macOS exec-in-place probe, plus a pidfd and fd census across the exec | All results reproduce. Each child's CLOEXEC pidfd is gone after exec, `FindProcess` opens a fresh one, `Wait` works. SIGCHLD is not ignored. No stray fds. `somaxconn` is 4096 |
| `nonchild.go` | `pidfd_open` plus poll and `waitid` from a non-child; a `PR_SET_CHILD_SUBREAPER` process above a daemon stand-in, with and without the flag; `/proc/<pid>/stat` field 52 | Liveness only. `waitid` gives ECHILD. The subreaper gets the real status (11); without it the pane goes to pid 1. Field 52 shows the status only while unreaped |
| `ptypoll.go` | Master readiness, end of the slave side, and `SetReadDeadline` on a `pty.Open` master and on a master opened with `os.OpenFile` plus ioctls through `SyscallConn().Control` | POLLIN on data; last slave close gives POLLHUP and EIO. The `pty.Open` master is blocking: the deadline returns nil and `Read` hangs. The positive control times out at 100 ms, until one `Fd()` call breaks it |
| `memfd.go` | A sealed 2 MiB memfd with CLOEXEC cleared, across `execve` | Contents intact (sha256), seals kept, offset inherited |

**tuios** (macOS, 18 cores, Go 1.26.9, pure Go emulator). Directory `docs/design/live-handoff-probes/measure/`.

| Probe | What it does | Result |
|---|---|---|
| `zz_handoff_measure_test.go.txt` | Fills 200x50 emulators with the `wirePTY` (256-colour) and `wirePTYTruecolor` fillers at 0, 1000 and 10,000 history rows; captures through `PTY.GetTerminalStatePacked` and applies as a daemon would, per pane, serially and on 18 workers; samples HeapInuse every 2 ms while 60 panes apply on 1, 4 and 18 workers. Rerun: copy it to `internal/session/zz_handoff_measure_test.go`, then `HANDOFF_MEASURE=1 go test -count=1 -v -run TestHandoffMeasure ./internal/session/`, then delete it | `capture_apply.txt`, `apply_peak.txt`: the tables of sections 3.1, 3.2 and 4.1 |
| `daemon_heap.sh`, `hmprobe_main.go.txt` | Starts a throwaway daemon in scratch XDG directories with `--pprof`, makes 60 sessions at a chosen size (the helper exists because the CLI creates 80x24), optionally prints 1000 coloured 190-character lines in each, and reads `/debug/pprof/heap?gc=1` and RSS at t+3 s and t+35 s. Rerun: build tuios and the helper (its header says how) next to the script, then `W=200 H=50 ./daemon_heap.sh print1000 <port>` | `daemon_heap.txt`: the daemon rows of section 3.1 |

**The implementation** (macOS, 18 cores, Go 1.26.9, pure Go emulator). `TestDaemonUpgradeMeasuresABusyDaemon` in `e2e/tui/live_upgrade_test.go` makes 60 panes at 200x50, each printing 1000 coloured 191-character lines, and upgrades the daemon to a second copy of its binary. The new image reports what it measured through a test-only verb. Run four times, two at `GOGC=25` and two at the default, for the figures in sections 3.2 and 4.1. Rerun: `TUIOS_E2E=1 TUIOS_E2E_BIN=<tuios> TUIOS_E2E_HANDOFF_MEASURE=1 go test -count=1 -run '^TestDaemonUpgradeMeasuresABusyDaemon$' .` in `e2e/tui`.

⚠️ Still unmeasured: ghostty capture and apply at depth, a binary-to-binary pure to ghostty handoff, the listener backlog under load, and pending output holding an exit on Linux.

## Glossary

- **CLOEXEC**: close-on-exec flag. An fd with it set is closed by `execve`.
- **ConPTY**: Windows pseudoconsole API.
- **CPR / DA**: Cursor Position Report / Device Attributes, terminal replies to queries.
- **E2E**: end-to-end test.
- **EAGAIN / EBADF / ECHILD / ESRCH**: errno values: try again (would block) / bad file descriptor / no child processes, from a wait call / no such process.
- **EIO / EOF**: I/O error / end of file returned by a read.
- **ETXTBSY / ENOEXEC**: text file busy / exec format error, from `execve`.
- **EVFILT_PROC / EVFILT_READ / EV_EOF**: kqueue filters for process events and readable data, and the flag marking end of file.
- **fd**: file descriptor.
- **FIONREAD**: ioctl that returns the number of bytes ready to read.
- **flock**: BSD (Berkeley Software Distribution) advisory file lock, held by an open file description.
- **GC**: garbage collector. `GOMAXPROCS` is the number of OS threads running Go code at once; `GOMEMLIMIT` is the Go runtime's soft memory limit.
- **HeapAlloc / HeapInuse**: Go runtime heap statistics: bytes in live and not-yet-swept objects / bytes in in-use heap spans.
- **HMAC**: hash-based message authentication code.
- **inode**: a file's identity on its filesystem. A hardlink shares it; a copy gets a new one.
- **kqueue**: BSD and macOS kernel event notification API.
- **memfd**: Linux anonymous memory-backed file (`memfd_create`).
- **NOTE_EXIT / NOTE_EXITSTATUS**: `EVFILT_PROC` flags: report a process exit / include its wait status.
- **OSC 7 / 133 / 7501**: escape sequences for cwd, shell prompt marks and tuios program status.
- **pgid**: process group id.
- **pidfd**: Linux file descriptor referring to a process.
- **POLLIN / POLLHUP / POLLNVAL**: poll results: data to read / hang-up / invalid fd.
- **pprof**: Go's profiler, served over HTTP (hypertext transfer protocol) by the daemon's `--pprof` flag.
- **RSS**: resident set size.
- **SCM_RIGHTS**: socket control message that passes fds between processes.
- **SIGCHLD / SIGPIPE**: signals for a child's state change / a write to a pipe with no reader, which kills by default.
- **somaxconn**: kernel cap on a listening socket's backlog of unaccepted connections.
- **subreaper**: Linux process (`PR_SET_CHILD_SUBREAPER`) that adopts orphaned descendants instead of init.
- **WNOWAIT**: wait flag that reports an exited child without reaping it.
