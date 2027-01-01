# TUIOS JSON verb protocol

The TUIOS daemon speaks a typed, line-delimited JSON control protocol over the
same unix socket the interactive client uses. It is layered additively on top of
the existing binary framing: a connection is classified as JSON or binary from
its very first byte, so older clients (older tuios binaries, the SSH server, the
web build) keep working unchanged while new tooling can drive the daemon with
one JSON object per line.

This is the stable, language agnostic surface for scripting, CI, and test
harnesses. You can talk to it from a shell with a here-string and read replies
with jq, no client library required.

## Transport and framing

- One request is one line of JSON terminated by a newline.
- One response is one line of JSON terminated by a newline.
- The daemon detects the protocol from the first byte of the connection. A JSON
  client's first byte is `{` (or leading whitespace); a binary client's first
  byte is the high byte of a length prefix, which is always `0x00` or `0x01` for
  frames under the 16MB cap, so the two never collide.
- A single request line is capped at 12 MiB. A line over 64 KiB ends the
  connection after 30 seconds with no new byte, or when its average falls below
  32 KiB a second after the first 30 seconds. A line that needs more than 30
  seconds moves to one separate memory place for slow lines. When another line
  has that place, the daemon answers `busy`. Read the answer while you write a
  large request: a refusal can come before the line ends. Requests are processed in order on a
  connection; issue one request, read one response, then send the next. Run
  independent requests concurrently by opening more than one connection.
- The socket is protected by filesystem permissions (mode 0700). There is no
  application level auth token; use SSH for remote access.

## Connecting

The protocol shares the socket the TUIOS client uses. There is no separate port and no handshake to negotiate: connect and write JSON. The daemon tells the two apart by the first byte, since a JSON request starts with `{` and a binary client frame never does.

```bash
if [ -n "$XDG_RUNTIME_DIR" ]; then
  SOCK="$XDG_RUNTIME_DIR/tuios/tuios.sock"
elif [ -S "/run/user/$(id -u)/tuios/tuios.sock" ]; then
  SOCK="/run/user/$(id -u)/tuios/tuios.sock"
else
  SOCK="/tmp/tuios-$(id -u)/tuios.sock"
fi

printf '{"id":1,"verb":"list-sessions"}\n' | nc -U "$SOCK" | jq .
```

`socat - UNIX-CONNECT:"$SOCK"` works in place of `nc -U "$SOCK"`. The socket path for Windows is in [Sessions](https://tuios.dev/docs/sessions#daemon-location).

You can send several requests on one connection. They are answered in order, one response line per request line. To run requests in parallel, open more connections.

The socket is only accessible to your user: its directory is created with mode `0700`, and TUIOS refuses a directory that another user owns or that is a symlink. There is no token or password on top of that. What a program inside a pane may do over the socket is limited by the pane's [grants](AGENT_STATE.md#what-a-pane-may-do).

### Limits

The daemon limits the connections and the memory that clients can use.

| Limit | Value | What happens past it |
|-------|-------|----------------------|
| Connections on the main socket | 1024 | The daemon sends a `too_many_connections` error and closes the connection. |
| Connections from panes, hooks and plugins, together | 896: 128 of the 1024 are kept for you | The daemon refuses the connection and says why. A program in a pane cannot take the connections that your own client and commands need. |
| Connections from the programs of one pane | 64 | The daemon refuses the connection and says why. One pane cannot take the connections of the others. |
| Connections on the link sockets, together | 256 | The same. Other machines cannot take the connections that your own clients need. |
| Memory for requests over 64 KiB | One budget for your own clients, and a smaller one for links and panes without the `admin` grant | The request waits up to 2 seconds. Then the daemon refuses it with `busy`, skips the rest of the line for up to 30 seconds, and closes the connection. |
| Length of one request line | 12 MiB | The daemon refuses the request with `invalid_request` and closes the connection. |
| Large writes to one pane | One at a time | A queued write waits for the write ahead of it. When the write ahead has held the pane for 5 seconds and the pane still does not read, the daemon refuses the queued write with `busy`. |

A TUIOS client takes a few connections. A command takes one connection while it runs. A request of 64 KiB or less, such as a key press, never waits for the memory budget.

`busy` and `too_many_connections` are the only errors that can clear without a change to the request. When you get `busy`, the daemon did nothing. Wait a short time and send the request again. If the connection closed, open a new one first. When you get `too_many_connections`, close some clients or commands, then connect again.

## Request envelope

```json
{"id": 1, "verb": "list-windows", "params": {"session": "work"}}
```

- `id` is opaque and optional. It may be a number or a string. The daemon echoes
  it back verbatim on the matching response. Omit it and the response omits it.
- `verb` is the verb name (required).
- `params` is a verb specific object. It may be omitted when a verb takes no
  parameters.

## Response envelope

A success response carries a `result` object:

```json
{"id": 1, "result": {"type": "window_list", "total": 2, "windows": [ ... ]}}
```

An error response carries an `error` object with a stable string `code`, a human
readable `message`, and usually a structured `hint` naming what resolves the
failure:

```json
{"id": 1, "error": {
  "code": "session_not_found",
  "message": "session wrok not found",
  "hint": {
    "param": "session",
    "command": "tuios ls",
    "did_you_mean": "work",
    "available": ["notes", "work"],
    "detail": "the name matches no live session. ..."
  }
}}
```

### The hint object

`hint` exists so a caller never has to guess what to do next, and never has to
make a second call just to learn what values are legal. Every field is optional
and omitted when empty, so a consumer that reads only `code` and `message` is
unaffected.

| Field | Meaning |
| --- | --- |
| `verb` | The verb that resolves or explains the failure, e.g. `list-verbs` for an unknown verb. |
| `command` | The exact CLI command that resolves it, written to be run as-is. Placeholders are in `<angle brackets>`. |
| `param` | The offending parameter, for `invalid_params` and anything that failed on one input. |
| `accepted` | The values `param` will take, when that set is closed. |
| `did_you_mean` | The closest match to what the caller asked for, when one is close enough to suggest. |
| `available` | What does exist: session names, addressable windows, verb names, option keys. |
| `detail` | One sentence of context that does not fit the fields above. |
| `missing` | On a `forbidden` refusal over a link: the link capabilities the caller lacks, such as `files`. |
| `table` | With `missing`: the config table on the refusing machine that grants them, such as `[hosts.laptop]`. |
| `host` | With `missing`, when a daemon passes on a refusal it got from a host: that host's name on the caller's side. |

A hint is advisory. Acting on `command` or `did_you_mean` is always optional, and
the absence of a hint never changes what `code` means.

Every `result` carries a `type` discriminator string so a generic client can
dispatch on the result shape without tracking which verb it sent.

Most verbs that name a session accept an empty or omitted `session`. From a
caller inside a pane, it resolves to the pane's own session. From a caller
outside every pane, it resolves to the most recently active session. The
exceptions say so in their own `session` parameter description in `list-verbs`:

- `subscribe` reads an omitted `session` as every session. Its `session` is a
  filter, not a target.
- `wait-for` with `session-exists` requires `session`, because it names the
  session to wait for. `wait-for` with `agent-state` and `any_session` takes no
  `session` and watches every session.
- `kill-session` and `remove-worktree` require `session` and never guess.
- `list-hooks`, `list-options`, `list-themes` and `list-glyphs` fall back to the
  caller's session or the most recently active one, and to the daemon's defaults when there is no
  session at all, rather than failing.

## Versioning and introspection

The protocol carries a version integer. Bump it only on an incompatible change
to the envelope or to an existing verb; adding a new verb is backward compatible
and does not bump it.

### Support window

A client and a daemon one minor release apart work together, in both
directions. A live upgrade works from the previous minor release too. Code
that serves only an older peer is removed. The CI job `mixed-versions` pairs
this build with the previous minor release (`scripts/e2e-mixed-versions.sh`).

### The hello handshake

`hello` is the first call a client should make. It reports the protocol range the
daemon serves and identifies the daemon, so a version mismatch is reported as a
`protocol_mismatch` error rather than surfacing later as a decode failure or a
dropped connection.

Request:

```json
{"id": 1, "verb": "hello", "params": {"client": "tuios", "version": "1.4.0", "protocol": 1}}
```

Result:

```json
{"id": 1, "result": {
  "type": "hello",
  "protocol": 1,
  "min_protocol": 1,
  "daemon_version": "1.4.0",
  "pid": 4242,
  "instance": "5b0e9c1f2a7d4e83",
  "sessions": 2,
  "link_policy": true,
  "pane_grants": true,
  "expect": true,
  "steady_titles": true,
  "load": {"cores": 8, "load1": 0.84, "mem_pct": 41.5, "agents_working": 3},
  "os": "linux",
  "handoff": 3
}}
```

`link_policy` says the daemon holds calls from other machines to a link
policy (see [What a linked machine may do here](#what-a-linked-machine-may-do-here)).
`tuios stdio-proxy` reads it before it would reach the daemon on its own socket
for a link, and refuses when it is set. It is absent from an older daemon.

`pane_grants` says the daemon holds calls from panes to their grants (see
[pane-grants](#pane-grants)) and takes a pane's token with `pane-grants`. On a
platform where the daemon cannot read the peer's pid, the `tuios` CLI reads it
and then presents `$TUIOS_PANE_ID` and `$TUIOS_PANE_TOKEN` on every
connection it opens from a pane. It is absent from an older daemon.

`expect` says the verbs that act on a pane take `expect` (see
[What the caller saw](#what-the-caller-saw)). It is absent from an older
daemon, which refuses the parameter with `invalid_params`.

`steady_titles` says `subscribe` takes `steady_titles`. It is absent from an
older daemon, which refuses the parameter with `invalid_params`.

`link_allow` lists the kinds of call that the link policy allows, such as
`["list", "mail"]`, and `link_table` names the config table that sets the list,
such as `[hosts.laptop]`. `link_name` is the name that the other machine gave
itself. They are present only on a connection from another machine. A client reads them to say what it may do before the person tries it.
They are absent from an older daemon.

`load` is the machine's load: `cores`, `load1` (the one-minute load
average), `mem_pct` (memory in use, Linux only), `agents_working` and
`load_ok`. `load_ok` is false when the daemon could not read the load, as on
Windows and FreeBSD: `load1` is then 0 and means nothing. It is absent from a
daemon from before the field, whose `load1` was read. The daemon reads the
system at most every 5 seconds. A linked daemon reads it off
the hello its heartbeat sends, so `list-hosts` can report each host's load
with no call of its own. It is absent from an older daemon.

`instance` is an id for the running daemon image. It changes when a live upgrade execs another binary, while `pid` stays the same.

`handoff` is the live handoff manifest version this image writes: a binary that `daemon-upgrade` names must read it, which `<binary> daemon handoff-accepts` says. `tuios daemon upgrade` checks it before it calls the verb, since the CLI may be another build than the daemon. It is absent from a daemon older than v0.14.0. One with `daemon-upgrade`, v0.13.0 to v0.13.3, writes version 3, and `tuios daemon upgrade --check` reads that from the presence of the verb.

`upgrade` is present only on an image that took its panes over in a live upgrade (see [daemon-upgrade](#daemon-upgrade)), and says what the handoff measured: `from` (the build the panes came from), `panes`, `manifest_bytes`, `preflight_ms`, `quiesce_ms`, `capture_ms`, `pending_max`, `pending_total` (bytes the programs wrote while their panes were stopped), `stopped_at` (Unix nanoseconds), `apply_ms`, `apply_heap_start`, `apply_peak_heap_inuse`, `apply_heap_end`, `paused_ms`, `fallback`, set when the new binary could not take the panes over and the binary that was running took them back, and `recovered`, set with `fallback` when the new image died before it was up and the handoff's keeper started the binary that was running in its place, under the keeper's pid.

`os` is the operating system the daemon runs on, as Go names it: `linux`,
`darwin`, `windows`. A client attached from another machine reads it to start
a command entry with `sh -c` or `cmd /C`. It is absent from an older daemon.

A client may also send `term` and `color_term`, its `TERM` and `COLORTERM`. A session the connection later creates, with `new-session`, `switch-session`'s `create` or `start-agent`, gives its panes that terminal, as a session made by attaching or by `tuios new` gets the client's. A caller with no terminal of its own (a script, CI, an agent) sends them empty or leaves them out, and its sessions get the daemon's fallback, `xterm-256color` and `truecolor`. The `tuios` CLI sends both.

The handshake is optional, not a gate: a daemon serves every other verb whether
or not `hello` was called. A daemon that answers `hello` with `unknown_verb`,
or closes the connection with no response line, is older than the support
window. The `tuios` CLI reports it as a version mismatch, with the
`tuios kill-server` command that resolves it.

### Changes to existing verbs

Changes that alter what an existing verb does, for a caller that relied on the
old behaviour. None of them bumps the protocol integer: every field keeps its
name and type, and a caller that sends nothing new keeps working. What changes
is an answer, and each entry says which.

**The Inbox has the kind `notice`.** A queued message that waits, or that an
agent did not take, was a `question` before. A client that does not know the
kind shows the item and raises no alert. An item of the kind `finished` or
`errored` gains `talked`, and the synced window state gains `agent_talked`.
Both are true when the person typed the last prompt of the agent. They are
omitted when false.

**list-windows and get-window report an exited pane.** An entry has
`exited`, `exit_code` and `signal` once its process exited, and `keep_open`
when the window stays after the exit. Other entries keep their shape.

**`set-agent-session` joins the transcript its session id names.** A harness
whose manifest has a `session_file` names its transcript by the session id,
and only `set-agent-state` used to join it. What changes for a caller:

- `set-agent-session` with no `transcript_path` joins the window to the file
  the id names, once the harness has written it, and to that session of the
  store for a `by_session` harness. Amp's plugin sends it from
  `session.start`, so an Amp pane is joined from that report on, where it
  waited for the first `set-agent-state`. The answer carries
  `transcript_refused` when the file was refused.
- A report on either verb that changes the id of a pane of such a harness,
  and joins no file, drops the previous conversation's join and raises
  `transcript`. The pane used to keep showing the last conversation until
  the new file existed. Only a tree transcript (Pi's) was dropped before. A
  report that moves the join to the new conversation's file raises
  `transcript` too, even before that file holds a whole record.
- A `set-agent-state` with no `harness` joins and drops for the pane's
  harness, as it already did for a `transcript_path`.
- A session id with `..` in it, or that ends in `.`, names no file, as one
  with `/` or `\` already did.

**A pane whose program ended stops waiting for the person.** When the
program in a pane exits and the pane stays open to show its last screen, the
pane's agent state goes to none, and its open `approval`, `plan`,
`question` and `ask` items close with the reason `window_closed`. These
items used to stay open after the program that could act on the answer was
gone. A `finished` or `errored` item stays until the pane closes.

**A pane's OSC 1 name labels an unnamed workspace.** The name a pane's program
gives with OSC 1 is the label of its workspace while the workspace has no name
of its own and the pane is its active one. OSC 0 sets the icon name too, but
it does not count: shells and agents send it with every prompt. What changes
for a caller:

- A `list-windows` entry, and `get-window` with no client attached, carry
  `icon_name` when the pane gave one. The synced session state carries
  `icon_names`, a map from window ID to the name, filled from the daemon's
  emulators into every snapshot and never stored, so a value a client sends
  back is ignored.
- The daemon pushes the session's state when a pane's OSC 1 name changes, so
  a client labels a workspace whose panes it does not stream. Pushes for OSC 1
  and OSC 7 changes start at least 100 ms apart.
- In the attached session's own views an unnamed workspace reads as the
  name instead of its number: the dock, the rail's workspace tags, the go-to
  picker, the tab menu and `{workspace}` in `appearance.host_title`. A name
  set with `set-workspace-name` still wins. `list-workspaces`, the session
  navigator's rows for other sessions, herdr's tab label and the tmux shim
  are unchanged.
- The pane snapshot carries `explicit_icon_name`, and each title stack entry
  `explicit_icon`. An older peer leaves them out and reads as no name.

**A usage limit is a state of its own.** An agent that stopped on its
harness's usage or rate limit reads `limit_reached`. What changes for a caller:

- The agent state can be `limit_reached` in `get-agent-state`, `list-agents`,
  the synced window state, `agent-state` events and `wait-for agent-state`.
  `needs_you` is false for it and `ready` true. An older client draws it as a
  state it does not know.
- `set-agent-state errored` with `kind` `usage_limit` now lands as
  `limit_reached`, where it stayed `errored`. A reader that looked for
  `errored` with `blocked_by` `usage_limit` reads `limit_reached` instead.
- Claude Code's `StopFailure` hook with `error` `rate_limit` or
  `billing_error` reports `limit_reached`. Any other error reports `errored`
  with the error named (`stopped on overloaded`), where it said `stopped on an
  error`.
- Every `list-agents` entry gains `limit_resets` (the reset the harness named,
  in its words, empty otherwise) and `context` (`tokens`, `window`, `percent`,
  `near`, or null). See [Context size](AGENT_STATE.md#context-size).
- The metadata keys `context_tokens` and `context_window` are written by the
  status line feed, the transcript (tokens only, under the source
  `transcript`) and protocol panes.

**Task cards carry attachments.** `get-task` gains `attachments`, a card's row
gains `attachment_count`, a card's history and `task-changed` gain the actions
`attached` and `detached`, and `attach-task`, `detach-task` and
`get-task-attachment` are new ([Task verbs](#task-verbs)). A daemon from
before this answers the new verbs with `unknown_verb`.

**`agent-transcript` over a link needs `transcripts`, which the default
grants.** The person's own client attached through a host reads the
conversation of an agent on that host. Before, the call over a link needed
`respond`, which the default does not grant. `respond` still includes
`transcripts`, so a table that allows `respond` reads as before. A table that
sets `allow` without either now refuses with `forbidden` naming
`transcripts`. The call still needs the nonce of a person's attach: a
process in a pane, a link stream the hub did not vouch for and a caller with
no nonce still get `not_human`.

**herdr's `pane.focus` and `agent.focus` show the pane's session.** A
focused pane in a session that no client shows now moves the attached client
to that session, as `workspace.focus` does, so the pane is on screen. Before,
the pane was focused in its session and the client stayed where it was.
The herdr stream also sends `workspace_focused`, `tab_focused` and
`pane_focused` when a client moves to another session, once each and in that
order, as herdr does when its active workspace changes. A window focused in a
session no client shows sends no `pane_focused`.

**`set-session-name` raises the new event `session-labelled`.** Before, a
display name changed with no event, so a subscriber, and herdr's
`workspace.renamed` through it, never heard of it. A subscriber that names no
types gets it.

**The herdr socket sends `workspace_renamed` for a rename.** `rename-session`
sent `workspace_created` for the new name, for a workspace the herdr client
already had, and `workspace.rename` sent nothing. Each now sends one
`workspace_renamed` with the label `session.snapshot` then shows, as herdr's
`workspace.rename` does. See
[AGENT_STATE.md](AGENT_STATE.md#herdr-compatibility).

**The new event `agent-seen`** says a finished pane was looked at, or marked
unread again. A subscriber that names no types gets it.

**The herdr socket reports a seen `done` pane as `idle`.** herdr's `done` is an
idle agent nobody has looked at yet, and tuios's mapping did not read the
seen bit. See [AGENT_STATE.md](AGENT_STATE.md#herdr-compatibility). What
changes for a herdr client:

- `agent_status` is `done` only while the pane has a finished turn nobody has
  looked at, and `idle` after. `errored` stays `done`.
- `pane.agent_status_changed` fires when a pane is looked at or marked unread.
- `pane.focus` and `agent.focus` mark the pane seen, with or without a client.
- `agent.wait`, `events.wait` and `agent.prompt` with `wait` match that status.

**The new verb [report-program-status](#report-program-status)** applies an
OSC 7501 report to a pane. `tuios status` sends it when it has no terminal.

**The herdr socket sends `tab_renamed` when a workspace is named.** A herdr
tab is a tuios workspace, and naming one with `set-workspace-name` or herdr's
`tab.rename` sent nothing to a `tab.renamed` subscriber. See
[AGENT_STATE.md](AGENT_STATE.md#herdr-compatibility). What changes for a herdr
client:

- `tab_renamed` carries the tab's `tab_id`, its `workspace_id` and the new
  `label`, the label `tab.get` reads next.
- Clearing a name sends the label the tab falls back to, its workspace number.
- An empty workspace in the background sends nothing when named: its name
  comes with the `tab_created` of its first pane.

**The new verb [list-routes](#list-routes)** lists this machine's addresses.

**queue-prompt takes `client_id`.** A second call from the same sender with the
same `client_id` for the same pane queues nothing and answers `duplicate: true`. A call without it
works as before.

**A hooked agent that stops reporting shows as silent.** A pane whose claim
is a report, and whose state is `working`, may go without a report for
`[agents] silent_after` (default `10m`). After that, what changes for a
caller:

- `get-agent-state` and every `list-agents` entry report `state` as `unknown`
  and gain `reason`: `silent`. `reason` is empty for every other pane.
  `activity` is `unknown`. `source`, `agent_state_at` and `evidence_age_ms`
  still describe the last report. `ready` stays false.
- The `agent-state` event reports `state` `unknown` with `reason` `silent`
  when the pane goes silent, and the reported state with no reason when the
  next report comes.
- A selector's `state:` term matches the shown state, `unknown`.
- The synced window state keeps `agent_state` `working` and gains
  `agent_reason`. A session's window summary reports `agent_state` `unknown`
  and gains `agent_reason`. Both are omitted when empty.
- `ask-agent`, `fan`, the queue and agent mail still read the pane as
  `working`, so nothing is typed into it.

The next report from the pane's agent clears it, a report that its
`if_state` refuses included. The herdr socket API still reports the pane as
working.

**An agent can be settled.** `mark-attention` takes the actions `settle` and
`unsettle`, which name a pane with `session` and `window` (see
[mark-attention](#mark-attention)). What changes for an existing caller:

- `get-agent-state` and every `list-agents` entry gain `settled`. It is true
  while the agent is on the Settled shelf: the person settled it, or it has
  rested for more than an hour. The synced
  window state and the session listing's window rows gain `agent_settled`,
  omitted when false and taken from the daemon's own state on every client
  push. A row of another machine's agents (`list-hosts` with agents) carries
  that host's `settled`, display only.
- The daemon clears the settle in the change that makes the agent need the
  person: it goes to `needs_input`, `errored` or `none`, it finishes a turn
  (`completion_seq` goes up), or it sends the person mail.
- A `settle` closes the pane's open `finished` item with the reason
  `dismissed`, as `dismiss-attention` does, and marks the turn seen.
- The hook event `after-settle` exists (see [HOOKS.md](HOOKS.md)).

**Asks of one agent take turns.** An `ask-agent` that comes while another
ask of the same target runs no longer types over it, and no longer fails with
`not_ready` once `ready_timeout` passes. It waits for its turn, first come
first served, for up to `timeout`, and then goes on as before. A turn that
does not come in time is `not_ready`, and nothing is typed. An ask whose
caller closes its connection while it waits leaves the line and types
nothing. The reply gains
`queued_behind` and `waited_turn_ms`. A queued prompt (`queue-prompt`) is not
typed while an ask holds the target's turn.

**list-tasks takes all_sessions.** It lists every session's cards, and the
answer has `all_sessions: true` in place of `session`. The agents view's
board reads it. A daemon from before this ignores the parameter and answers
for one session, without `all_sessions`; a daemon with no task verbs answers
`unknown_verb`. In both cases the board says the daemon is too old. A selector
takes `stage:`.

**Cards move on their own, and fan and start-agent take task.** The daemon
moves a task card when it records a fact about the card's work, and sends the
`task-changed` `staged` event with `reason` naming the fact (see
[Task verbs](#task-verbs)). `fan` takes `task` and `task_session` and stamps
the card with the fan it makes. `start-agent` takes `task` and claims the card
for the pane it opens. Both answer with the card's row in `task`, and take
`human_nonce` for the stamp or the claim. A daemon from before this refuses
`task` by name with `invalid_params`, so a client can start the agent without
it and claim after. `claim-task` with `next` skips a card a fan of another
session works on.

**list-host-sessions rows carry agents.** A remote session row gains
`agents`, one entry per agent pane: `id`, `title`, `state`, `state_at`,
`harness`, `message`, `kind`, `meta` and `subagents`, at most 32 a session.
The agents view draws them as rows.

**list-hosts names the ssh failure of a host it cannot reach.** A row with
status `unreachable` gains `failure`, `fix` and, for some, `fix_command`,
when ssh's own words name the failure. `failure` is one of `host_key_new`,
`host_key_changed`, `auth`, `dns`, `refused` and `timeout`. `fix` is one
plain sentence. `fix_command` is the command that fixes it, as a person types
it: `ssh ADDR true` for `host_key_new` and `ssh-copy-id ADDR` for `auth`. The
`reason` of such a row is the sentence of its class, in place of "The host
did not answer." The status value is unchanged. A row whose words match no
class has none of the three fields.

**list-hosts reports each host's load.** A host row gains `cores`, `load1`,
`mem_pct`, `agents_working`, `load_ok`, `load_at` and `rtt_ms`, from the last hello on the
link: the handshake, then the heartbeat. A link that carries traffic is not
pinged, so its heartbeat now pings once the load is older than a minute. The
fields are absent until a hello from the host carried a load.

**list-hosts reports the path of a TRP link.** The row of a TRP host that is
up has a `path` object. `carrier` is `quic` or `tcp`, and `remote` is the
address that the packets go to. `rtt_ms` is the round trip now, and
`min_rtt_ms` is the lowest one on this connection. `packets_sent` and
`packets_lost` count from the start of the connection. They are absent on
TCP. While this machine sends a copy to the host, `copy_rate` is the rate that
the link allows copies, in bytes a second. `copy_delay_ms` is the delay that
the link treats as part of the path. A `copy_rate` far below the speed of the
network shows that the link holds copies back. `path` is absent for an SSH
host, and in an answer to another machine.

**list-hosts says how Tailscale reaches a host.** The row of a host that is up
has a `route` object when its link uses a Tailscale address. `via` is `direct`,
`relay` or `peer_relay`. `relay` names the relay, `addr` is the address of a
direct path, and `asked_at` is the time of the answer. `list-hosts` takes
`route`, which asks Tailscale again first. A copy that is slow and goes through
a relay has a `relay` object in its transfer row, with `host` and `via`. An
answer to another machine has no `route`.

**send-agent-message takes a message in parts.** `text` is no longer
required when `parts` is given. `parts` is the form `queue-prompt` takes. A
message that fits 8 KiB and holds no image has its blocks put in place. Any
other has each paste and image written to the paste folder, attached, and
named in the body. A daemon from before this answers `text is required` for a
message sent in parts alone.

**queue-prompt takes host.** A message for a pane on a linked machine is
passed there over the link. See [The delivery queue](#the-delivery-queue).

**queue-prompt takes images.** A part may be `{"kind":"image","data":…}`. A
daemon from before this answers `invalid_params` for the kind. See
[The delivery queue](#the-delivery-queue).

**queue-prompt takes a message in parts.** `text` is no longer required when
`parts` is given, and the result gains `parts`, the count read. A message
with a long paste can now put a file in the paste folder when it is typed. The
queues are also bounded in bytes, 32 MiB a pane and 128 MiB in all, and
`queue_full` covers both bounds. See [The delivery queue](#the-delivery-queue).
A caller that sends only `text` sees no change.

**A link checks that its host still answers.** A link that carried no frame
for 15 seconds sends `hello`, with no params, on a stream of its own. A reply
of any kind, an error included, counts as an answer. Two pings in a row with
no answer in 5 seconds end the link, and it is dialed again. After this
machine wakes from sleep, or after `retry-host`, one ping with no answer is
enough. `retry-host` on a host that is up now sends that ping at once, and on
a host that is not up it starts the backoff again from 1 second. The next
dial after a ping ends a link, after a wake from sleep, or after a dial that
timed out runs ssh with `-o ControlPath=none`, so a master connection that did
not survive the sleep is not used. The drop reason is
"The host stopped answering." An older far daemon answers the ping as it
answers any `hello`.

**list-worktrees reports a merged branch.** With `changes`, each row gains
`merged`, and `merged_into` when `merged` is true. See
[list-worktrees](#list-worktrees). A worktree record gains `start_commit`, the
commit its branch was at when `new-worktree` made it. An older peer ignores
all three.

**The default window_size is latest.** A daemon with no `[daemon]
window_size` now uses `latest`, so `session-info` reports `window_size:
"latest"` where it reported `smallest`. Under `latest` the session's agreed
chrome reserve counts only the clients of the session's size along each axis,
and every client whose hello does not offer `ViewChrome`. On the client
protocol, a hello can carry `Machine` (the client's short host name, kept only
when it is a valid machine name), `ClientKind` (`ssh` or `web`) and
`ViewChrome`. `MsgAttached` can carry `ClientID`, `ClientCount`, `SizedBy`,
`SizedByClient` and `SizedByKind`, and `MsgSessionResize` the three `SizedBy`
fields. They name the client that set the size for the hint a larger client
shows, and tell a client whether it is that client. An older peer ignores all
of them.

**A client that is not tuios can stream a pane and answer the Inbox.** Three
additions serve a native phone app on `ssh host tuios stdio-proxy`:

- The new verb [stream-pane](#stream-pane) streams one pane as bytes, with a
  sequence number on every frame, so a client resumes after a dropped network
  instead of taking a new screen.
- The new verb [attach-presence](#attach-presence) gives a connection the
  person's `human_nonce` without an attach.
- A pane can now be smaller than its clients asked for, while a stream holds a
  size lease on it. A client that compares the pane's size with its own
  layout sees the difference. The pane goes back when the lease ends.

`respond`, `reply-approval`, `answer-ask`, `dismiss-attention` and every other
verb that takes `human_nonce` now also accept the nonce of a presence. A
presence made for one session acts only in that session. See
[Nonce scope](#nonce-scope).

**A phone can get the Inbox by Web Push.** The new verbs
[register-push, list-push and remove-push](#register-push) keep the person's
phones. When an Inbox item of a kind a phone asked for opens or closes, the
daemon sends an encrypted push to the phone's push service. The verbs take
the person's `human_nonce`, from an attach or a presence with no session, and
over a link the `respond` capability. Each registration opens an Inbox item.

**A pane records the pane that started it.** When a process in a pane calls
`new-window`, `split-window`, `start-agent`, `fan` or `new-worktree`, the pane
it makes records the caller's pane. What changes for a caller:

- `list-windows`, `get-window` and every `list-agents` entry gain
  `started_by`, `{"session", "window"}`. It is omitted when no pane started
  the window: the call came from outside every pane, or over a link.
- The synced window state gains `started_by`, taken from the daemon's own
  state on every client push, and saved with the session. An older peer drops
  it. The gui-bridge `state` window rows gain it too.
- The new verbs `search-panes`, `command-history` and `list-ports` read pane
  text, the shell commands a pane ran, and the TCP ports a pane's processes
  listen on (see [search-panes](#search-panes)).

**A pane's OSC 7501 reports are part of its state.** A program in a pane can
report what it does with the Program Status Protocol (see
[PROGRAM_STATUS.md](PROGRAM_STATUS.md)). What changes for a caller:

- `get-agent-state` and every `list-agents` entry gain `program_status`, the
  pane's records, the root first: `id` (absent for the root), `state`, `kind`,
  `progress` (always present, -1 for none), `app` (the record's own or its
  nearest parent's), `title`, `msg` and `at`. It is an empty list for none.
- `source` can be `program`. `set-agent-state` does not accept it.
- `blocked_by` and the `kind` param of `set-agent-state` can be `auth`.
- The synced window state and a session's window summary gain
  `program_status`, omitted when empty and taken from the daemon's own state on
  every client push. An older peer drops it.

**The daemon keeps paste buffers.** The new verbs `list-buffers`,
`show-buffer`, `set-buffer`, `delete-buffer` and `paste-buffer` read and
change one list of buffers that every client and session shares (see
[list-buffers](#list-buffers-show-buffer-set-buffer-delete-buffer-paste-buffer)).
A client now calls `set-buffer` for each yank. The tmux shim's buffer
commands use these verbs when the daemon has them, so a buffer the shim set
before is no longer read from its file. The error code `no_buffer` is in the
catalog.

**A host that waits for a Tailscale sign-in can be dialed again on request.**
The new verb `retry-host` takes `host` and makes that link dial again now
instead of after its backoff. While the host is in `tailscale_check`, the link
then dials again every 5 seconds at most, for two minutes. A dial in progress
is not stopped, and a call within 2 seconds of the start of the last dial wakes
nothing. The result has `host`, `status` and, when the link has one,
`approval_url`. A restricted connection and a linked machine may not call it.
`approval_url` is only an https address on `login.tailscale.com`,
`controlplane.tailscale.com` or the host's `tailscale_login`, matched exactly.
For any other address the banner named, the row has no `approval_url` and has
`approval_refused: true`. A caller over a link gets neither field, and the
`reason` of such a host without the address.
`host-changed`, and the push to attached clients, now also fire when a link in
`tailscale_check` gets a new `approval_url`, so a client sees the new sign-in
page at once. The `reason` of such a host is reworded to "Tailscale SSH needs
you to sign in before tuios can reach this machine." and goes on to name the
page. The status value is unchanged.

**remove-worktree removes the worktree's checkpoints.** The daemon saves a
pane's work tree under `refs/tuios/checkpoints/` when its agent finishes a turn
(see [list-checkpoints](#list-checkpoints)). Those refs belong to the whole
repository, so `remove-worktree`, and `keep-fan` through it, now delete the
ones taken in the removed worktree. The checkpoints of panes in other
checkouts stay. The result is unchanged. The error code `no_checkpoint` is in
the catalog.

**keep-fan can merge the kept attempt, and confirm_required has a second
use.** `keep-fan` takes `merge`, `merge_mode` and `into`. With `merge`, the
kept attempt's branch is first merged into its base, as `ship-merge` does, and
the result carries it as `merge`. A merge that is refused stops the call
before any sibling is removed. Without `merge` the verb is unchanged.
`ship-push` and `ship-pr` answer `confirm_required` with what they would send
and a token, as a write by `select` does. A `worktree` record, in
`list-worktrees`, `list-sessions` and the session state, may carry `pr`. The
new error codes `nothing_to_commit`, `merge_conflict`, `checkout_dirty`,
`no_remote` and `gh_unavailable` are in the catalog. See
[ship-commit](#ship-commit).

**A pane lists its subagents.** The daemon keeps each subagent a pane's
agent runs, not only the count (see
[Each subagent](AGENT_STATE.md#each-subagent)). What changes for a caller:

- `get-agent-state` and every `list-agents` entry gain `subagent_list`: id,
  type, description, state (`running`, `done`, `failed`, `stopped`),
  started_at, ended_at, now, last, tools and result. `subagents` keeps its
  meaning, the running ones. The synced window state and a session's window
  summary gain `agent_subagent_list`, taken from the daemon's own state on
  every client push and omitted when empty, which an older peer drops.
- `report-agent-activity` takes the event `subagent_update`, and its
  activity takes `call_id`, `spawn`, `outcome` and `tools`. A
  `subagent_stop` no longer forgets the subagent at once: it stays on the
  list as ended for a minute.
- `set-agent-state`'s activity takes `spawn`, `agent_type` and `call_id` on a
  `tool` event. An older daemon ignores them.
- `agent-activity` entries of kind `subagent_start` and `subagent_stop` name
  the subagent in `text` by its description and type, "Research tmux
  (general-purpose)", or its type alone, and a `subagent_stop` carries
  `outcome`, `duration_ms` and `tools`.
- The Claude Code hook sends the subagents' own tool calls, which it dropped
  before, as `subagent_update`, and reads `background_tasks` from `Stop` and
  `SubagentStop`. The integration's version is unchanged: the events it
  hooks are the same.

**A pane counts the subagents its agent is running.** An agent that hands work
to subagents and ends its turn reports `done` while they work, so the daemon
keeps, per pane, the subagents its hooks reported starting and not yet
stopping (see [Agent metadata](AGENT_STATE.md#agent-metadata)). The reports
come with the new verb [report-agent-activity](#report-agent-activity), and
`set-agent-state` is unchanged: `state` is still required, and its `activity`
still takes the five events it did. What changes for a caller of the older
verbs:

- `subagents` is a reserved metadata key, written by tuios: `1 subagent`,
  `3 subagents`, absent at none. `set-agent-meta` refuses it like `now` and
  `prompt`, and its `clear` leaves it.
- `get-agent-state` and every `list-agents` entry gain `subagents`, the count
  as a number, 0 while none run. The synced window state gains
  `agent_subagents`, omitted when zero and taken from the daemon's own state
  on every client push, and so does a session's window summary.
- `agent-activity` entries have three more kinds: `subagent_start` and
  `subagent_stop`, with the subagent's type as `text`, and `session_start`,
  with how the conversation started.
- The Claude Code integration is version 3: it adds `SubagentStart` and
  `SubagentStop` entries, so `integration status` reads a version 2 install as
  out of date until it is installed again. Its `SessionStart` sends the same
  `set-agent-state` as before and then a `report-agent-activity`
  `session_start`.

**A session's size follows its window_size policy.** The daemon reads
`[daemon] window_size` and a session's own `daemon.window_size` (see
[SESSIONS.md](SESSIONS.md#session-size-with-more-than-one-client)). With the
default of that release, `smallest`, nothing changes. What changes for a caller:

- `session-info` gains `window_size`, `session_width` and `session_height`.
- `set-option` of `daemon.window_size` is applied by the daemon, not by a
  client, and `get-option` of it can answer with `source: "config"`.
- On the client protocol, a hello and a welcome can carry `WindowSize`. A
  client that offers it reports input with the new binary message
  `MsgClientActivity`, and draws a session larger than itself as a view. A
  daemon uses a policy other than `smallest` only while every attached client
  offered it. `MsgSessionResize` gains `Policy`. Each side sends nothing new to
  a peer that did not offer `WindowSize`. The daemon refuses a
  `MsgClientActivity` frame over 16 bytes unread, as it does any frame over
  its type's limit.
- An attach can carry `ViewOnly`, for a client that sends no input. Under
  `largest` and `latest` such a client does not count toward the size.
  `tuios-web --read-only` sets it. An older daemon ignores it.

**A call from another machine is held to a link policy.** Every verb and
every binary message that arrives over a link is checked against what the
`[hosts]` table on the receiving machine lets the calling machine do, before
it runs (see [What a linked machine may do here](#what-a-linked-machine-may-do-here)).
A refused call does nothing and fails with `forbidden`, and a hint naming the
capability and the table that grants it. The default lets a link do what it
could before, with these exceptions:

- `respond`, `reply-approval`, `dismiss-attention` and the new
  `release-agent-message` need the `respond` capability, which the default
  does not grant. Over a link they used to be refused only for want of a
  verified nonce (`not_human`); with the default policy they are now
  `forbidden` first. `tuios respond -w HOST:SESSION:WINDOW` needs
  `allow = [..., "respond"]` on that host for this machine.
- `open-host-connection` over a link, which relays on to the far machine's own
  hosts, needs every capability, so the default refuses it.
- A binary message a policy refuses is answered with `MsgError` code 10
  (`ErrCodeForbidden`), and the connection stays open.
- Calls on the daemon's own socket are unchanged.

**Mail from another machine can be held for the person.** With
`hold_mail = true` for the sending machine, `send-agent-message` over a link
to anyone but `human` stores the message addressed to `human`, with `held`,
`held_for` and `held_for_label` naming the window it was for. The reply
carries `held: true` and `held_for`, and `to` is `human`. The agent does not
see it until the person passes it on with `release-agent-message`. The Inbox
mail item carries `held_id` and `held_for`. Without `hold_mail` nothing
changes.

**A pane on another machine can outlive a dropped link.** `open-pane` takes
`resumable`, and the far daemon then keeps the process for its
`hosted_grace` for the asking machine after the connection drops, returning
`resume_token` and `grace` (seconds). `open-pane` with `resume` reattaches it.
The asking daemon now always sends `resumable`; a far daemon that does not
know it refuses it with `invalid_params`, and the asking daemon sends the
request again without it, as it does for `window`. What changes:

- A window on another machine no longer closes when the link drops, for up to
  the far grace. `list-windows`, `session-info` and the state pushed to clients
  carry `host_link: "reconnecting"` and `host_link_until` (unix seconds) while
  it is being reattached. A caller that waited for `window-exit` on a link drop
  now waits for the grace, or for the process to exit.
- Keystrokes to such a window while it is reconnecting are refused, not queued.
- Closing such a window sends `close-pane` to the far daemon, which ends the
  process at once.
- On the far machine, a pane opened with `resumable` is still read while no
  connection is attached, so its process no longer blocks on a full pty while
  the link is down. A pane opened without it behaves as before.

**Mail for a machine whose link is down can wait for it.** `send-agent-message`
takes `host`, a machine in the `[hosts]` table: the daemon delivers the message
to `session` there over its link and returns that machine's answer with `host`
and `queued: false`. When the link is down it keeps the message instead, on
disk, and answers `{"type": "agent_message_queued", "queued": true,
"queue_id": 3, "waiting": 1, ...}`; the messages go in order when the link is
back. At most 64 wait per machine and 256 in all; past that the send is
`rate_limited`. A send is also queued when the call fails without an answer
from the far machine while the link stays up (a timeout, no room for another
stream), and when earlier mail for that machine still waits or is being
delivered, so it cannot arrive ahead of it. With the link up the queue is
tried again at once, then after 1 second, doubling to 30 seconds. A message
whose file does not arrive waits aside, and the messages after it go first.
After 3 uploads that fail with the link up it is refused. An upload that the far
machine answers with `busy`, `too_many_connections`, `daemon_upgrading` or
`upgrade_try_again` does not count. The `waiting` rows of
`agent-message-receipts` carry the `reason`. An error
the far machine answers is returned as before and is not queued. What changes
for existing callers:

- `list-attention` has a seventh kind, `outbox`, one item per machine with
  mail waiting or refused. A consumer that switched on the six kinds sees a
  kind it does not know.
- `dismiss-attention` on an `outbox` item discards the mail still waiting for
  that machine, and answers `for_host` and `discarded`.
- `list-hosts` rows carry `queued`.
- With `host`, the daemon copies each attachment when you send, and a file it
  cannot read is refused then. A caller without the admin grant sends only files
  in its own folder or its session's stash. A file is capped at 8 MB, and the
  copies that wait at 256 MB. At the delivery the daemon puts each copy in the
  far session's stash with `stash-put` and attaches the stored path. The copy goes
  away when the mail is delivered, refused or discarded.
- A message that is refused after it waited is mailed back to the pane that
  sent it, from `tuios`, with the reason.
- `tuios send-agent-message -s HOST:SESSION` falls back to this when the host
  is unreachable, instead of failing with `host_unreachable`.
- A message queued from `human` arrives on the far machine as `claimed_human`:
  no nonce the far daemon would honour survives the wait. `host` is refused
  over a link and dropped from a hosted pane's report channel.

**A result from another machine is marked untrusted.** The CLI reaches a
session on another machine with a host-qualified target (`-s HOST:SESSION`,
`-w HOST:SESSION:WINDOW`) through `open-host-connection`, and speaks that
machine's own verbs. The daemon relays the bytes and decodes none of them, so
the rules below are the CLI's. The verbs on the wire do not change.

- Every `--json` result from another machine carries `host` and
  `"untrusted": true`. It used to carry `host` only. This covers
  `list-windows`, `capture-pane`, `wait-for`, `list-agents`,
  `send-agent-message`, `ask-agent`, `stash get` and every other verb that
  prints its result with `--json`. A `--json` error another machine answered
  carries them too.
- In `tuios ls --all-hosts --json` and `tuios list-agents --all-hosts --json`,
  each other machine's entry in `hosts` carries `"untrusted": true`. The
  `local` entry does not.
- `tuios capture-pane` takes `--json`. Its plain output from another machine
  is fenced as untrusted content, as mail is, with `│ ` before every line.
  Control characters, bidi controls and zero-width characters are removed.
  With `--ansi` or `--resolved`, SGR sequences (`CSI ... m`) are kept and
  every other escape (OSC, DCS, cursor moves, modes) is removed. A local
  capture prints as before.
- `tuios send-agent-message --attach PATH` to another machine first asks that
  machine for its session's stash root with `stash-list`. A path under that
  root passes through as written. Every other path must be a regular file on
  this machine: it is put in the far stash with `stash-put`, the stored path
  is attached, and one line on stderr says so ("Sent notes.txt to build's
  stash."). A file over 8 MB is refused before it is sent. The far daemon
  checks its link policy (`mail`) on `stash-list` and each `stash-put`, so a
  link without it refuses the message before it is sent. A message queued for
  a host whose link is down keeps a copy of each file, see below.

**An agent on `needs_input` or `unknown` is not ready to be asked.** The
states that count as ready are now `idle`, `done`, `errored` and `none`. They
used to include `needs_input` and `unknown` as well. `fan` types its first
prompt only on `idle` or `done`, and used to accept `unknown` too.

An agent on `needs_input` is most often sitting on a permission menu, and text
typed there is read as the answer: the question approved or denied whatever
the agent had asked for. `unknown` is what the silence timer writes when a pane
went quiet and nothing on its screen said the agent is at its prompt, and an
agent in the middle of a long tool call looks the same.

- `list-agents` returns `ready: false` for a pane on `needs_input` or
  `unknown`. It used to return `true`. `ready` still means what it always
  meant, that `ask-agent` would type at the pane without waiting, and it is
  that answer that changed. A script that polls `ready` before asking now waits
  for the prompt to be answered, or for the agent to reach its prompt.
- `ask-agent` waits on a pane on `unknown` like one that is `working`, and
  fails with `not_ready` when `ready_timeout` runs out, with a message that
  says the state was unknown. `force` sends anyway.
- `fan` does not type into an agent on `unknown` when its harness can show
  that it is at its prompt, which is a harness whose manifest has an idle rule
  on the screen or the title (see below for the list); such an agent reaches
  `idle` from its prompt box or title. For another agent `unknown` counts as
  ready, since nothing could ever show more.
- `ask-agent` against a pane on `needs_input` fails with the new code
  `agent_blocked` and writes nothing. It used to type the question. It also
  stops waiting with `agent_blocked` when a pane it is waiting on reaches
  `needs_input`, instead of running out `ready_timeout`.
- `force` on `ask-agent` still skips the wait for a working agent. It no longer
  types at a pane on `needs_input`; the new param `allow_blocked` does, for a
  caller that has read the prompt and knows it takes free text. `force` and
  `allow_blocked` together are what `force` alone used to be.
- `list-agents` and `get-agent-state` gain `blocked_by`: `approval` or
  `question` for a pane on `needs_input`, empty when the source did not say and
  for every other state. A screen, title or notify rule supplies it from its
  `kind`, a report supplies it with the `kind` param of `set-agent-state`, and
  a report without one is guessed from its message the way a rule without a
  kind is. `get-agent-state` also gains `ready`, with the same
  meaning as in `list-agents`.

**`agent_session_id` can change without a state report.** The new
`set-agent-session` verb writes the window's `agent_session_id`, which
`get-agent-state` and `list-agents` return, without touching the state, its
source or `harness_id`. Before it, the field changed only with a
`set-agent-state` report. A consumer that read a new id as a sign of a new
state report should read the state fields instead. The ten session-only
integrations (see [Agent state](AGENT_STATE.md#harness-integrations)) send it,
so a pane running one of them now carries an id while its state comes from
screen rules. Separately, the daemon forgets the harness pid a window's id was
reported with when the detector sees the agent leave the pane. `set-agent-state`
reads that pid only while a report holds the pane mid-turn, which the agent
leaving has already ended, so its answers are unchanged.

**A restore keeps each pane's `agent_session_id`, and the Inbox has a
`resume` kind.** A daemon restart used to bring every window back with its
`agent_session_id` empty, although the state file held it: the restore's state
push took daemon-owned fields from the empty session it had just made. The id
now comes back on every restored window that ran on this machine (a window that
ran on another machine drops it, since the conversation is over there), so
`get-agent-state` and `list-agents` return it after a restart. With it, the
restore offers to resume each conversation whose harness has a `[resume]`
command and whose pane had an agent running when the state was saved (a saved
`agent_state` other than none, or an `agent_harness`; a pane whose agent had
exited keeps its id and gets no offer), as `daemon.resume_agents` says. A
restored window also comes back with no agent state: `agent_state`,
`agent_message`, `agent_kind`, `agent_state_at`, `agent_harness`, `agent_meta`
and `foreground_cmd` are cleared, since its shell is new. They used to come
back as saved, so a restored pane at a fresh prompt reported the old agent as
`working` until it closed. Clearing them is also what keeps an offer from
coming back on every later restart. In the default `ask` mode,
`list-attention` gains one item of the new kind `resume` per such pane, with
the command as its summary, and subscribers see an `attention` event opening
it. `AttentionKindNames`, the order `list-attention` groups by and the
`counts` object gain `resume`, between `errored` and `finished`. A client that
groups by kind and does not know `resume` should treat it like any unknown
kind. Windows also carry a new field, `agent_session_harness`, the harness
the id belongs to; `set-agent-state` with `agent_session_id` and
`set-agent-session` write it with the id, and a `set-agent-session` report that
names the stored id under a different harness is now applied (it updates the
harness) rather than answered as unchanged.

**A prompt is pasted and submitted with a carriage return.** `ask-agent` and
`fan` used to write the text followed by a line feed. Claude Code and Codex
submit on a carriage return, which is what the Enter key sends, and several
agent TUIs bind a line feed to "insert a newline", so a prompt could sit in the
input box unsent, and a prompt of several lines was a sequence of Enters. Both
verbs now write the text with its trailing line breaks dropped, wrapped in
`ESC[200~` and `ESC[201~` when the pane has bracketed paste (DECSET 2004) on,
then wait about 300 ms, or less once the pane has drawn the paste and gone
quiet, then write one carriage return. Line endings inside the text become line
feeds, and the paste delimiters are removed from it so the text cannot end the
paste early. A pane without bracketed paste still reads each line feed in the
text as the application decides, which for a shell is one command per line.

**The submit key and paste come from the harness's manifest.** `ask-agent` and
`fan` read the `[input]` block of the target pane's harness (see
[AGENT_STATE.md](AGENT_STATE.md#typing-a-prompt)). Every bundled harness keeps
the carriage return and the bracketed paste described above, so for them
nothing changes on the wire, with one exception: for GitHub Copilot, a pane
with focus reporting (DECSET 1004) on is sent a focus-in report (`ESC[I`)
before the paste, because Copilot ignores a synthetic Enter after it lost focus.
A user manifest can set `submit = "lf"` or `bracketed_paste = false` for its
harness.

**More harnesses read their screen and title for `working` and `idle`.** The
bundled manifests now carry herdr's working rules for every harness that has
them, and idle rules for Cline, Devin, Grok, Kiro, Maki and Qwen Code on the
screen and Amp, Grok and Hermes in the title, beside the four that had them.
What a caller sees:

- `list-agents` and `get-agent-state` report `working` and `idle` from
  `source: screen` or `source: osc` for these harnesses where they used to
  report nothing from those tiers.
- `ready` is `false`, and `ask-agent` and `fan` wait, for a pane of Amp,
  Cline, Devin, Grok, Hermes, Kiro, Maki or Qwen Code on `unknown`. It used to
  be `true`, because these harnesses had no rule that could show they were at
  their prompt. `force` on `ask-agent` still types at once, and a user manifest
  without the idle rules gives the old answer back.
- Codex reports `needs_input` from its screen for an approval form, the
  directory trust prompt and the update offer. It used to report it only from
  its title and notifications.
- Claude Code reports `needs_input` for a live form under the last rule, a
  dynamic workflow question and an MCP elicitation dialog, and `working` for
  the `/btw` overlay and for background agents and MCP tasks still running.
  Its screen rules now match substrings case-folded.
- Gemini CLI's title rules key on the glyph Gemini CLI writes. A title whose
  text starts with "Action required" after the working glyph `✦` reads as
  `working`, where it used to read as `needs_input`.
- Grok's footer-hint rules read the last two lines only, as herdr's do.

**`explain-agent-screen` says more.** The result gains `manifest_source`
(`bundled` or the path of the user file in force), `replaces_bundled`, and
`progress`, the pane's last OSC 9;4 report. Each entry of `rules` and
`title_rules` may carry `groups`, naming each nested group that refused, and
`text`, what a rule reading a region narrower than the tail read there. The
title rules are explained against the progress report too.

**An OSC 9;4 report can be read by the harness's own rules.** A report from a
pane whose manifest has a title rule with `region = "osc_progress"` that
matches the report is read by those rules instead of mapped by the sequence's
published meaning. No bundled manifest has such a rule, so nothing changes for
a bundled harness.

**A submitted prompt has to be taken.** After Enter, `ask-agent` and `fan` give
the pane five seconds to show that it took the prompt, the check herdr calls
`agent_prompt_stalled`. The pane shows it by turning `working`, by turning
`needs_input` when it was not on `needs_input` before, by turning `done` or
finishing a turn (`completion_seq` goes up), by its screen showing a turn
running with its input box empty, for a harness with rules for both (Claude
Code), or by printing something after Enter. The screen counts because a
harness that reports its state from hooks can take a prompt and have the
report come late or never, when the harness kills a slow hook. Output counts only for a pane whose harness has no screen or title rule
that reports `working`, which today leaves out Claude Code, Codex, Gemini CLI,
opencode and every other harness with such a rule: a TUI that read Enter as a
newline redraws its input box, so output from it proves nothing.

- `ask-agent` fails with the new code `prompt_stalled` when the pane showed none
  of that. It used to wait out `settle` and return an empty reply with
  `settled_by: idle`. The question was typed either way, and the ask is still
  recorded in the ring. The new param `stall_timeout` (milliseconds, default
  5000) sets the window.
- The `settle` clock of `ask-agent` starts when the pane took the question,
  not when Enter was sent, so a pane that is quiet before it reacts is not
  counted as having answered.
- Silence does not end an `ask-agent` while the pane's own report says
  `working`. A rest state ends it only when the state holds for 300 ms.
- `fan` records the new `prompt_status` value `stalled`, with a `prompt_note`,
  where it used to record `sent`. A prompt stays `pending` for the few seconds
  the check takes. A client that does not know `stalled` should treat it like
  `not_sent`, which is what `tuios fan --wait` from an older build prints.

**A message from `human` says whether it is verified.** Any caller can send
`send-agent-message` with `from: "human"`, and such a message used to be stored
exactly like the person's reply from the mail overlay. Now:

- The attach reply (`AttachedPayload`) carries `human_nonce`, a fresh random
  secret per attach. It is an additive field, empty from an older daemon.
- `send-agent-message` takes a new param `human_nonce`. The tuios client sends
  it with a reply from the mail overlay, and only when it has one, since an
  older daemon refuses the param.
- A message from `human` is stored with `verified_human: true` when
  `human_nonce` matches a client attached to the same session now, over the
  same kind of connection: a nonce issued to an attach on the link socket
  verifies only a send on the link socket, and a local one only a local send.
  Otherwise it is stored with `claimed_human: true`. The send result and
  `read-agent-messages` both report the two fields, and the mail overlay and
  `tuios read-agent-messages` show a claimed one as unverified.
- Over a link, the hub relays the stream without reading it, so no flag in the
  request can stand for a check the hub made. A client attached through the
  link got its nonce from this daemon, and its reply verifies against that
  attach; every other `from: "human"` over the link is claimed.

The nonce alone is not an identity, since an agent can attach too. The next
entry closes that.

<a id="nonce-scope"></a>
**Nonce scope.** Every verb that takes `human_nonce` applies one rule, in the
daemon's `humanNonceFor` (`internal/session/human_sender.go`). The verbs are
`respond`, `reply-approval`, `answer-ask`, `dismiss-attention`,
`mark-attention`, `send-agent-message` from `human`, `release-agent-message`,
`queue-prompt`, `cancel-queued`, `review-note`, `paste-image`,
`register-push`, `list-push` and `remove-push`.

- A session is a boundary. A presence made with
  [attach-presence](#attach-presence) and `{"session": X}` proves the person
  only for an act in session X. Anywhere else the verb fails with
  `not_human`, and nothing is done.
- A presence made with no session proves the person for every act that its
  connection can reach. A connection that calls `restrict-connection` loses
  its presence.
- The nonce of an attach proves the person for an act in any session, because
  the Inbox of one client answers for every session. `send-agent-message` and
  `paste-image` also need the attach to be to the session of the act.
- An act that is in no single session, such as an Inbox item of another
  machine, takes the nonce of an attach or of a presence with no session. A
  phone for Web Push gets the Inbox of every session, so `register-push`,
  `list-push` and `remove-push` are such acts.
- The sender rules apply to both kinds: the caller is outside every pane,
  comes over the same kind of connection, and is the process that holds the
  nonce when the kernel gives the process ids. The TRP server carries the
  links of many machines in one process. It names each link to the daemon,
  and a nonce from one link is refused on another.

**A process inside a pane cannot act as the person.** The daemon reads the
pid of every caller from its socket (`SO_PEERCRED` on Linux, `LOCAL_PEERPID`
on macOS) and counts the caller as inside a pane when the daemon is one of its
ancestors, when its controlling terminal is one of the daemon's pane
terminals, or when its environment names one of the daemon's windows in
`TUIOS_PANE_ID` or `TUIOS_WINDOW_ID`, or the daemon's socket in
`TUIOS_SOCKET`. The last two also place the client's hook commands and dock
components, which are automation and not the person. A process whose
record cannot be read counts as inside a pane. docs/AGENT_STATE.md, "Who can
act as the person", has the threat model.

- `send-agent-message` and `ask-agent` with `from: "human"` from such a caller
  fail with the new code `forbidden` and store nothing. `send-agent-message`
  used to store the message as `claimed_human`, and `ask-agent` used to record
  the ask as from human. A caller outside every pane is served as before.
- The attach reply to such a caller carries no `human_nonce`, so nothing it
  sends verifies.
- `verified_human` also needs the sender to be allowed to act as the person,
  and, where the kernel gave both pids, to be the process that holds the
  attach. The tuios client sends its reply from the process that attached, so
  its replies still verify. A nonce copied to another process does not.
- `read-agent-messages` with `to: "human"` from such a caller is served as a
  peek: it marks nothing read, and the result carries the new field
  `peek_forced: true`. It used to mark the person's mail read.
- A state push from an attached client inside a pane no longer marks the
  focused window's finished turn seen, so `finished_unread` stays true until
  the person looks.
- Over a link, only a stream the hub vouched for can verify. The hub puts
  `{"human":true}` in the stream's open frame when the process that called
  `open-host-connection` may act as the person on the hub; the open frame's
  payload used to be empty, and an empty payload still means not vouched. The
  proxy on the far machine dials the new link-human socket
  (`<socket>.link-human`) for a vouched stream and the plain link socket for
  any other. An attach through the plain link socket gets no nonce, and a
  `from: "human"` send over it is `claimed_human`. A far daemon from before
  this change has no link-human socket, so the proxy falls back to the plain
  one; a hub from before it vouches for nothing, so no attach through it
  verifies on a far daemon that has the change.
- Windows and the BSDs do not give this build the peer's pid. There every
  caller is treated as before, and the nonce is the only proof.

**A reply the person did not type is not signed as theirs.** The tuios client
sends a reply from its mail overlay without the attach nonce when any key that
`send-keys`, `run-command` or a tape script routed to the client opened,
edited or sent the reply line, so the daemon stores it as `claimed_human`. The
reply line reads `automated reply:` while that is so. Such a reply used to be
signed like one typed at the keyboard.

**The Inbox.** The daemon keeps one attention queue over every session, read
with the new verbs `list-attention` and `dismiss-attention` and followed with
the new event type `attention` (see [list-attention](#list-attention)). What
changes for an existing caller:

- `subscribe` with no `types` filter now also delivers `attention` events. A
  consumer that switches on `type` and ignores the ones it does not know is
  unaffected; one that treats every unknown type as an error should filter.
- The replay ring holds `attention` events like any other retained event, so a
  resume with `after_seq` replays them.
- `EventTypeNames`, and so the accepted set of `subscribe`'s `types` param in
  `list-verbs`, gains `attention`.
- The error catalog gains `not_human`, raised by `dismiss-attention` (and,
  since peek and respond, by `respond`). Its
  nonce is checked the way a reply from `human` is, so a caller inside a pane
  is refused even with a live nonce.
- Dismissing a `finished` item marks the pane's turns seen, so its
  `finished_unread` in `list-agents` goes false, the same as focusing the pane
  in a client. Dismissing a `mail` item marks the person's mail in that thread
  read, the same as reading it in the mail overlay, and the attached clients get
  the usual read receipt.
- The daemon writes the queue to `attention/items.json` under the session state
  directory, mode 0600, and reads it back on start. Only `finished` and
  `errored` items are kept across a restart; see
  [list-attention](#list-attention).
- A pane that stays on `needs_input` or `errored` and reports a new kind,
  message or name updates its Inbox item. No `agent-state` event is sent for
  it and no hook fires, the same as before: the state did not change.

**Peek and respond.** Two new verbs, [peek-prompt](#peek-prompt) and
[respond](#respond), read the prompt an agent is blocked on and answer it
without attaching. What changes for an existing caller:

- The error catalog gains `prompt_changed`, raised only by `respond`.
- `not_human` is now raised by `respond` as well as `dismiss-attention`.
- The harness manifest schema gains an optional `[answers]` block under a
  `needs_input` screen or title rule (see
  [the answers block](AGENT_STATE.md#the-answers-block)). `schema_version`
  stays 1: an older build ignores the block, and a manifest without one loads
  as before. A block this build rejects fails the manifest's load.
- The config file gains `[daemon] respond_from_shell`, false by default. It is
  not an option `set-option` can change.
- The bundled Claude Code and Codex manifests declare answers. Their rules
  match exactly what they matched before; only the block is new.
- Later, a `needs_input` screen rule gains the optional keys `show`,
  `tool_field`, `what_fields` and `hint_fields` (see
  [a prompt drawn as a dialog](AGENT_STATE.md#a-prompt-drawn-as-a-dialog)).
  An older build ignores them. The bundled Crush manifest uses them and
  declares answers for its permission dialog.

**A lead answers for its children.** The new verb
[set-lead-answers](#set-lead-answers) lets a pane answer prompts of the agents
it started. It is off for every pane. What changes for an existing caller:

- An `approval` item gains `lead_offer`, the name of the agent that started the
  pane, while its start-up prompt could be that agent's to answer.
- `list-windows` and `pane-grants` gain `lead_answers`.
- `agent-activity` gains the kind `answer`.
- A manifest's `needs_input` rule gains the optional key `asks` (see
  [what a prompt asks](AGENT_STATE.md#what-a-prompt-asks)). An older build
  ignores it.

**An agent that ended with no request.** When an agent that a lead started is
killed or crashes, its pane stays, the lead gets one message, and the Inbox gets
a `resume` item. What changes for an existing caller:

- A `resume` item gains `ended` (why the agent ended), `batch` (the same on the
  items of agents that ended together) and `waits_for` (`memory` or `turn`).
- `resume-agent` answers `typed: false` with `waits_for` when the resume runs
  later, with `memory` when memory is low. It names the options it leaves out in
  `left_out`. It refuses an agent with `forbidden` when options are left out or
  when the resumed agent has a wider permission mode than the caller.
- `resume-agent` types only at an empty prompt. When the prompt can hold text, it
  opens a new pane, answers `new_pane: true`, and `window_id` is the new pane. It
  used to add the command to that text. An agent that tuios started runs in its
  pane with no shell.
- A `resume` item gains `left_out` (an agent with such options has no `batch`)
  and `new_pane`. When a resumed agent does not start, its item comes back and
  `ended` says why. Resume items stay through a crash of the daemon.
- `start-agent`, `delegate` and `fan` take `low_memory`. Without it, a call from
  an agent is refused with `not_ready` while memory is low.
- `list-agents` gains `memory` while memory is low.

**An agent asks the person for access.** The new verbs
[request-access](#request-access), [list-access](#list-access) and
[remove-access](#remove-access) put a request for access in front of the person.
What changes for an existing caller:

- An `ask` item gains `access`: who asks, for what, the reason, and what it
  means. Such an item is answered as a live upgrade is, only with
  `upgrade_dialog` from a client attached on this machine.
- In `access`, `who` is the program and the pane as tuios knows them. The item's
  `name` is what the pane calls itself. For a machine, `listed` is its name in
  `config.toml`, when that is another name. `name_warnings` holds plain warnings
  about it. `agents` lists the agents whose prompts the answer covers.
- `answer-ask` gains `prompts`, each as `WINDOW:PROMPT` from `agents`. An
  answer whose `prompts` are not the agents that wait gives `applied` false with
  reason `changed`.
- A `forbidden` refusal for a missing grant names `request-access` in its hint.
- A `finished` item gains `given`: the `id`, `machine` and `access` that the
  person gave to another machine, and `with_key` when the access counts only
  with the paired key of that machine. Such an item has no pane. Pass `id` to
  [remove-access](#remove-access) to take the access back. No other machine can
  dismiss or snooze the item.

**Trust per repository.** The new verb [trusted-repos](#trusted-repos) lists,
adds and removes the repositories whose work folders start trusted. The list is
empty at first. What changes for an existing caller:

- An `approval` item gains `trust_offer` while it is a folder trust prompt:
  `prompt_id`, and `repo` and `name` when the repository can be trusted.
- `agent-activity` gains the kind `trust`.
- A manifest's `needs_input` rule gains the optional key `folder_trust`, and its
  `[launch]` table gains `trust_args` and `trust_flag_once`. An older build
  ignores them.

**Approvals answered from the Inbox.** The new verbs `request-approval` and
`reply-approval` let a harness hook hold a permission prompt until the person
answers it in the Inbox (see [request-approval](#request-approval)). It is off
unless `[agents.approvals]` in the config names the harness. What changes for
an existing caller:

- An `approval` item gains `request_id` and `expires` while a hook holds it,
  and `options` is now filled then: the decisions `reply-approval` takes for
  it, with `always_scope` (the rules always adds) when `options` holds
  `always`. All four are absent when nothing holds the item, which is every
  item when approvals are off.
- While a hook holds an `approval` item, its `summary` is the held call's
  line, the one `request-approval` was given, and a new message the pane
  reports meanwhile does not replace it. When the hold ends the item shows the
  newest message reported during it. With nothing held, a new message updates
  `summary` as before.
- The `attention` event's `closed` gains the reason `answered`. The closing
  item then carries `answer` (`once`, `always` or `deny`) and `answered_by`
  (the id of the client that answered).
- A decision from `reply-approval` moves the pane from `needs_input` to
  `working` straight away, with an ordinary `agent-state` event, instead of
  waiting for the harness's next report.
- When an attached client of the person moves the session's focus to a pane
  whose approval is held, the hold ends with no decision and the harness asks
  in its pane. Nothing else about focusing a pane changed.
- The error catalog's `not_human` is also raised by `reply-approval`.
- The Claude Code integration is now version 2: its `PermissionRequest` hook
  entry gets a 310 second timeout instead of 5, so a hold can run. With
  approvals off the hook still returns within 500 ms. `tuios integration
  status` reports a version 1 install as out of date until it is installed
  again. The opencode and Kilo plugins are version 2 as well: a
  `permission.asked` event runs the hook and waits for what it prints, and
  sends a reply to opencode only when the hook printed one. The plugin names
  the tool call a request is about, from `tool.execute.before`, so the Inbox
  line is `approve bash: <command>` rather than opencode's permission name.
- Only a call the Inbox can show whole on one line is held; every other
  prompt is reported as before and answered in the pane. See
  [request-approval](#request-approval).
- In the Inbox, `space` on a held approval does not open the peek of
  [respond](#respond): the hook keeps the prompt off the pane, so there is
  nothing to read. The TUI says to answer with `1`, `2` or `3` instead.

**The Inbox and the host listings cover every machine.** A daemon with a
`[hosts]` table now keeps one stream per linked host over the link: it lists
the host's Inbox, then subscribes to the host's `attention`, `agent-state`,
`agent-message`, session and window events from the position the listing was
current to, resuming with `after_seq` after a redial and listing again after a
`gap` (see [Following linked hosts](#following-linked-hosts)). What changes for
an existing caller:

- `list-attention` also lists the items of every linked host, with `host` set
  and an id of the form `host:id`, and `counts` counts them. It used to list
  this machine's items only. A caller that wants the old answer passes the new
  param `host: "local"`. `session` without `host` still names a session on this
  machine, so a far session of the same name is not in it.
- Items gain `stale` and `seen_at`: while a host's link is down its items stay,
  with `stale: true` and when the host was last heard from, and the item is
  updated (an `attention` event with action `update`) each time the mark
  changes.
- A host item never carries `request_id`, `expires` or `always_scope`, and
  `options` is display only: a held approval is answered on the machine that
  holds it, so `reply-approval` never sees a host item's id.
- `dismiss-attention` accepts a host item's id. It hides the item on this
  daemon only, until the host changes it, and marks nothing on the host; the
  result carries `host`. A dismiss is the person's fact, and a second hub or a
  client on the host still sees the item.
- `attention` events of a host item carry `host`. A subscriber that names a
  `session`, `window` or `pane` does not get them, because it reads those
  names as this machine's; one that names none does.
- `subscribe` takes the new param `hosts`. With it, the `agent-state`,
  `session-created` and `session-closed` events of linked hosts are delivered
  too, each with `host` set and only its identifying fields, and `session` and
  `window` match events of other machines. Without it nothing relayed from a
  host is delivered, so an existing subscriber sees what it saw.
- The new event type `host-changed` (in `EventTypeNames` and the accepted set
  of `types`) says a host's link changed state or what the host holds changed.
  It carries `host` and `status` and nothing else. `subscribe` with no `types`
  filter delivers it.
- `list-hosts` gains `events_push: true` at the top and, per host, `events`
  (`live`, `polling`, or empty while the link is not up) and `events_note`,
  which says why a host is polled: its tuios is too old to have an Inbox or to
  resume its stream, and the note names the update.
- `list-host-agents` lists every session on each host, where it used to list
  only the host's most recently active one. Each row gains `session`, and the
  rows gain `agent_state_at`, `cwd`, `blocked_by`, `completion_seq` and
  `finished_unread`. The entry's `session` is set only when every row is in the
  same session. Hosts are asked at once rather than one after another. A host
  that predates `all_sessions` on `list-agents` is asked session by session.
- `list-host-sessions` and `list-host-agents` answer for a host that did not
  answer with the rows it last gave, with `stale: true` and `fetched_at` (unix
  seconds), beside the `error` it always had. Both gain `events`. With
  `wait_ms`, the verbs reply after that time at the latest, and a host that has
  not answered yet has `no_answer: true`. The daemon keeps waiting for that
  host, so a short wait does not end its connection. `list-hosts` takes
  `wait_ms` too, and a host with no answer yet has the status `connecting`.
- `list-agents` takes the new param `all_sessions`, and every row gains
  `session`.
- The `MsgHostsChanged` push to attached clients gains `Changed`, the hosts
  whose link, sessions or agents changed. The daemon now sends it on such a
  change too, not only when the `[hosts]` table changes. An older client reads
  it as it always did, as a reason to list the hosts once.

**A pane on another machine reports to the daemon that holds its window.**
`open-pane` takes the new param `window`, the asking daemon's id for the
window, and then returns `calls_token`; the asking daemon opens the new verb
`pane-calls` with it (see [Reports from a pane on another
machine](#reports-from-a-pane-on-another-machine)). What changes:

- A hosted pane's process gets `TUIOS_PANE_ID`, the owner's window id. It used
  to get none.
- On the machine running the process, `set-agent-state`, `set-agent-meta`,
  `set-agent-session` and `wait-for` (condition `agent-message`) with `window`
  set to a hosted pane's id or window id, `read-agent-messages` with `to` set
  to it, and `send-agent-message` with `from` set to it are no longer answered
  there. They are sent to the owner and its answer is returned. A caller that
  is not in that pane gets `forbidden`, and when the owner is too old to take
  the call, `protocol_mismatch`. Such a call used to fail there with
  `window_not_found` or `session_not_found`. A forwarded
  `send-agent-message` may attach only paths in the owner session's stash,
  like a message from the link, and a forwarded `wait-for` is capped at one
  hour on the owner and ends if the report channel drops.
- The asking daemon may send `open-pane` twice on one connection. A far
  daemon from before this refuses `window` with `invalid_params`, and the
  asking daemon then asks again without it, so a window still opens on that
  machine, with no reports from the pane.
- The `session` param of `open-pane` was documented as exported as
  `TUIOS_SESSION`. It is exported as `TUIOS_SESSION_REMOTE`, as it has been
  since hosted panes stopped exporting `TUIOS_SESSION`; the description now
  says so.

**A connection can restrict itself.** The new verb `restrict-connection` (see
[restrict-connection](#restrict-connection)) narrows what one connection may
do for as long as it is open, and `tuios mcp` restricts every connection it
opens. A connection that never calls it is served exactly as before. What
changes for everyone:

- Every pane is started with `TUIOS_PANE_TOKEN` beside `TUIOS_PANE_ID`. It is
  new, and nothing reads it but `restrict-connection`.
- `fan` records on each session it starts the session of the pane that ran
  it, when a pane of this daemon ran it, and `list-worktrees` rows gain
  `launched_from` for such a session. Rows of any other session are unchanged.
  The field is additive on the saved session record, so an older daemon reads
  a newer record and drops it.
  The record also holds that session's ID, and reach is checked by the ID, so
  a later session that takes the name reaches nothing. When that session ends,
  the sessions it started stop naming it. A record written before the ID names
  its lead by name alone. That name reaches nothing, and a restore drops it,
  so such a lead reaches its attempts again only by `fan --join` or as the
  person.
- On a restricted connection, every verb outside the table in
  `internal/session/conn_scope.go` answers `forbidden` with a hint naming
  `restrict-connection`, and under scope `own` a verb that names no session
  gets the caller's own session, not the most recently active one.

**A shell's commands are facts the daemon reports.** The daemon's emulator
always recorded a shell's OSC 133 marks for the scrollback browser; it now
turns them into events and facts (see [run](#run)). A pane whose shell sends
no marks is unaffected by all of this. What changes for everyone else:

- A subscriber with no `types` filter now also receives the new event types
  `prompt`, `command-started` and `command-finished`, from every pane whose
  shell marks its commands. They carry the new fields `cmdline`, `exit_code`,
  `duration_ms` and `command_seq`. A consumer that switches on `type` and
  ignores what it does not know is unaffected; one that treats every type it
  does not know as an error has three more to ignore.
- `list-windows` entries gain `at_prompt`, `command_seq`, `running_cmdline`,
  `last_cmdline`, `last_exit_code` and `last_duration_ms`, only for a window
  whose shell has sent a mark. Other entries keep their shape exactly. Such an
  entry also carries `marks_commands`, true once the shell has sent the C mark
  that starts a command, and `prompt_marks_only: true` once a line `run` typed
  came back to a new prompt with no C: the shell marks its prompts only (bash
  before 4.4 with the bash recipe, which ignores PS0, or a prompt theme that
  sends only A). `at_prompt` is then false, since the daemon cannot tell a
  prompt from a running command there, and `run` refuses the pane with
  `no_shell_integration`. A subscriber sees one more `prompt` event in that
  case: the new prompt that shows it.
- `capture-pane` accepts the new source `last-command-output`, so its
  documented `accepted` set in `list-verbs` has three values. `wait-for`'s
  `source` was documented with the same list and never took the new value; it
  is now documented as `visible` and `recent`, which is what it always used.
- `wait-for` takes the new condition `command-finished` and the new param
  `command_seq`.
- The new hook event `after-command-finished` runs on the daemon with
  `TUIOS_COMMAND`, `TUIOS_EXIT_CODE` and `TUIOS_DURATION_MS`. Every hook now
  gets those three variables, empty for the other events.
- The new error codes `no_shell_integration` and `not_at_prompt` come only from
  the new verb `run` and the new capture source.

**The Inbox has a seventh kind, `ask`.** The new verb `ask-human` puts a
question to the person as an Inbox item, and the new verb `answer-ask` is how
the person's client answers it (see [ask-human](#ask-human)). What changes for
existing callers:

- `list-attention` can return items of kind `ask`, and its `counts` object has
  an `ask` key. The kinds sort approval, ask, question, mail, errored, resume,
  finished; `ask` is new between the first two. `kinds` accepts `ask`.
- `attention` events carry `ask` items, and the close reason `superseded` is
  new: the pane asked a newer question.
- An `ask` item from a pane closes when the pane closes (`window_closed`), like
  a blocking item.
- `popup` takes `wait`, `capture_stdout` and `timeout`. Without them it answers
  exactly as before; with `wait` it answers `popup_result` instead of
  `popup_opened`, when the command exits.
- In the TUI's Inbox, the digit keys 1 to 9 pick an answer on an `ask` item.
  On everything else, 1, 2 and 3 do what they did, and 4 to 9 do nothing, as
  before.

**Selectors address many panes.** A new param `select` takes a selector (see
[Selectors](#selectors)) on `list-agents`, `list-host-agents`,
`list-attention`, `wait-for`, `send-agent-message` and `ask-agent`. A call that
sends none of the new params is answered as before. What changes:

- Every `list-agents` row gains `group`, the fan-out group of the pane's
  session, empty outside one. `list-host-agents` rows carry it from a host that
  sends it.
- `list-agents` with `select` and no `session` lists every session, as
  `all_sessions` does, and answers with `select` and, without `all`, `confirm`.
  With `session` it narrows that session and carries no `confirm`, since a
  write by the same selector reaches every session.
- `send-agent-message` and `ask-agent` with `select` answer with a new result
  shape, `agent_messages_sent` with `results`, or `agent_replies` with
  `replies`. Without `confirm`, or with a `confirm` for a different set of
  panes, they send nothing and fail with the new code `confirm_required`, whose
  hint carries the new field `confirm`. `ask-agent` no longer marks `window` as
  required in `list-verbs`, since `select` replaces it; a call with neither is
  still `invalid_params`.
- `wait-for` takes `select` and `every` for `agent-state`. With `every` the
  result carries `panes` and `total` instead of one `window`.
- A pane on another machine that sends its calls through its owner is refused
  with `forbidden` when a call names `select`.

**fan starts any program, several at once, from the caller's PATH.** `fan`
takes the new params `agents`, `prompts` and `env`, and the new verb
`start-agent` starts one agent beside the caller. What changes for a caller of
`fan`:

- `agent` is an argv string, split the way a shell splits words. `agent`
  `"claude"` means what it meant. A name no manifest recognises used to be
  refused with `invalid_params`; it is now started if it is on the `PATH`, and
  refused as not installed otherwise, with the harness ids in `available`
  instead of `accepted`, since they are no longer the only values.
- `count` and `agent` are no longer marked required in `list-verbs`, since
  `prompts` and `agents` stand in for them. A call with neither is still
  `invalid_params`.
- `prompt_status` has the new value `held`, which a caller that waits for
  `pending` to end should treat the same way. The `tuios fan --wait` of this
  build does. A CLI from before it stops waiting at `held` and reports the
  prompt as not sent.
- A held prompt opens a `question` item in the Inbox for the pane, with the
  summary "waiting at a screen tuios does not recognise: look at the pane and
  answer it". It closes when the prompt is typed or given up on, or when the
  pane's state changes.
- The harness the daemon started stands in for detection while the wait runs,
  so `unknown` is not ready for an agent of a harness that can show idle even
  before the detector has named the pane. It used to be ready until detection
  ran.
- `list-worktrees` rows gain `agent`, the agent as it was named, and
  `prompt_ready_by`. Sessions of `fan_started` gain `agent` and `command`, and
  the top-level `command` is an absolute path when the caller sent a `PATH`.
- The `tuios fan` CLI sends its `PATH` in `env`. Against a daemon from before
  `env` it retries without it, unless `--env` was passed. `tuios fan --host`
  sends no `env`, since a call over a link may not carry any, and refuses an
  explicit `--env`.

**A repository can be named by its origin URL.** `new-worktree`, `fan` and
`start-agent` take the new params `repo_url`, `repos_root` and `clone` (see
[new-worktree](#new-worktree)), so a caller on another machine can name a
repository without a path. What changes:

- `repo` is no longer required when `repo_url` is passed. Passing both is
  `invalid_params`, and so is `repos_root` or `clone` without `repo_url`. A
  call with `repo` alone is answered as before.
- A `repo_url` that matches no checkout is the new code `repo_not_found`.
- `fan`'s result gains `repo_root`, and both results gain `cloned: true` when
  the call cloned the repository.
- With `clone`, `fan` checks its agents before cloning, so a clone is not made
  for a call that fails on an agent. Without `clone` the order is as it was:
  the repository first.
- `start-agent` also takes `repo` and `args`, creates a named session that
  does not exist, and answers with `session_id`, `created_session`,
  `workspace` and `cwd`.

The new verb `bundle-worktree` changes no old one. A daemon from before it,
or from before `start-agent`, answers `unknown_verb`, and one from before
`repo_url` answers `invalid_params` naming it; the CLI turns both into "tuios
on HOST is too old".

**start-agent can run an agent headless over a protocol.** `start-agent`
takes the new param `protocol`, `acp` or `codex` (see
[start-agent](#start-agent)). Without it nothing changes. What changes for an
existing caller:

- `request-approval` holds a permission for a pane `start-agent --protocol`
  opened even when `[agents.approvals]` does not name the harness: choosing
  the protocol is the opt in. Every other rule of the verb applies to it
  unchanged, and every other pane is refused with `disabled` as before.
- `list-agents` rows gain `protocol`: `acp` or `codex` for such a pane, empty
  for every other.
- A pane a protocol names is ready only on a state it reports. `unknown` is
  never ready for it, whatever its harness, since its screen is a transcript
  no manifest rule reads. Without `protocol` the wait is as before.
- A daemon from before `protocol` refuses it with `invalid_params` naming it,
  so an old daemon never starts the agent in its TUI instead.
- The mark is the daemon's own, by window id, and nothing a caller sends sets
  it. It is not saved: after a daemon restart a restored pane's approvals
  follow `[agents.approvals]` like any other pane's.

**Calls from a pane are held to the pane's grants.** Every pane holds grants
(`read`, `write`, `fan`, `respond`, `admin`; see [pane-grants](#pane-grants)),
and the daemon checks every JSON verb and every client protocol message from
a connection placed in a pane against them before the handler runs. With no
`[agents.permissions]` in the config and no pane given grants of its own,
every pane holds `admin`, which is everything a pane could do before, and
every call is answered exactly as before. What changes:

- Every pane is started with `TUIOS_PANE_GRANTS`, the grants it holds as it
  starts, comma separated, or `none`.
- `hello` answers with `pane_grants: true`.
- `new-window`, `start-agent` and `fan` take the new param `grants`. A call
  that sends none is answered as before, except from a pane that does not
  hold `admin`: the new pane then holds the caller's own grants rather than
  the default. A `grants` the calling pane does not hold is `forbidden`.
- `respond` may now be answered for a pane that holds `respond`, without a
  `human_nonce`, on a pane in its reach. Its result then carries the new field
  `by_pane`. A pane without `respond` gets `not_human` as before, whose hint
  now says the grant exists. `admin` does not include `respond`, so no pane
  can answer a prompt unless the person gave it the grant.
- `list-windows` entries gain `grants` for a pane given grants of its own. The
  entries of every other pane keep their shape.
- The session record's windows gain a daemon-owned `grants` field. It is
  additive in JSON and gob, a client sync can neither set nor clear it, and an
  older daemon reads a newer record and drops it, so a pane restored by an
  older daemon holds that daemon's (unchecked) rights.
- For a pane without `admin`: a verb its grants do not cover answers
  `forbidden` with a hint naming `pane-grants`, the pane's grants and the
  config key; a verb that names no session gets the pane's own session, not
  the most recently active one; a subscription carries only the sessions the
  pane may read; and every client protocol message except the hello answers
  an error, so such a pane cannot attach or use `run-command`. The error for
  the command message names `run-command` and points at `get-window`.
- For a pane without `admin`, `send-text`, `send-keys`, `run` and
  `ask-agent` on another pane answer `forbidden` when the target holds a
  grant the caller does not, or when the target is on `needs_input` and the
  caller does not hold `respond` (see [pane-grants](#pane-grants)). A call
  with no window is pinned to the pane focused when it is checked.
  `send-keys` from such a pane is written to the target's terminal even when
  a client is attached, so its keys never reach the window manager. Calls
  from outside every pane, and from a pane holding `admin`, are answered as
  before.
- `tuios get-window` reads with the new verb `get-window` instead of the
  client protocol's `GetWindow` command, so a pane holding `read` may run it
  on its own session. The verb answers as `GetWindow` did, from the attached
  client when there is one, so the `--json` output keeps its shape; with no
  client attached it gains the shell fields `list-windows` gives a window. A
  window that matches nothing is now reported the way `list-windows` reports
  it, with the available windows. Against a daemon from before the verb the
  command falls back to `GetWindow`.
- `restrict-connection` and pane grants share the code that fills in and
  checks a caller's session and window. A restricted connection is answered
  as it was; a refusal of a parameter that reaches every session now reads
  "and the connection is restricted to its own", the words it used before.

The new verbs `pane-grants`, `set-pane-grants` and `get-window` change no
old one.

**send-keys with a window goes to that window.** With a client attached,
`send-keys` used to hand every parsed key to the client, which read them as
the person's keys and ignored `window`: in window-management mode an arrow
moved the selection, in terminal mode it went to the focused window, and the
call answered ok either way. Now:

- With `window`, the keys are written to that window's terminal whether or
  not a client is attached. `PREFIX` with `window` and a client attached is
  `invalid_params`, because the window manager acts on the focused window and
  not the one named. A caller that sent the leader chord with a window leaves
  the window out.
- Without `window`, keys go to the attached client as before, or to the
  focused window's terminal when none is attached. `literal` always writes to
  a terminal: routed to the client it waited out the 10 second timeout and
  answered `command_failed` on a send that had worked.
- Every key is parsed before anything is sent, on both routes. Names are
  case-insensitive and take the spellings of tmux, curses, vim and the DOM:
  `up`, `arrow-up`, `ArrowUp`, `KEY_UP`, `<Up>`, `PgDn`, `BSpace`, `C-c`,
  `M-x`, `^C`. New names: `BTab` (shift+Tab) and `shift+` on named keys.
  A token written as an escape sequence (`\e[A`, `\x1b[A`, `\033[A`, `^[[A`)
  is sent as those bytes. A word that looks like a key name and is not one
  (`Dwon`, `KEY_FOO`, `F13`, `a+b`) used to be typed as its letters; it is now
  `invalid_params` with `param: keys`, the key names in `accepted` and the
  closest name in `did_you_mean`, and nothing is sent. A plain lower-case
  word such as `ls` is still typed.
- Arrows, `Home` and `End` written to a terminal follow the pane's
  application cursor keys mode (DECCKM): `ESC O A` when the program turned it
  on, as `less` and `vim` do, `ESC [ A` otherwise. Modified named keys use
  xterm's form (`ctrl+Up` is `ESC [ 1 ; 5 A`), where `alt+Up` used to be
  `ESC ESC [ A`.
- The new param `repeat` (1 to 1000, default 1) sends the sequence that many
  times.
- The result gains `sent_to` (`window` or `client`), `keys` (how many were
  sent), and for `window` the `window_id` and `window` name it went to.
  `tuios send-keys` prints that as `sent 3 keys to window docs (3a42ab8f)`
  and takes `--repeat` (`-N`) and `--json`.

**A window's name wins over another window's title.** A window target that
is not an id, index or prefix used to match a name or a title alike, so a
program that set its title to another window's name made both ambiguous. A
name given with `new-window` or `set-window --name` is now matched first, and
titles only when no name matches. An ambiguous prefix or name still answers
`window_not_found`; the message now lists the index, short id and name of
each window it matched, and the hint says it matched more than one.

**new-window can print the id alone.** `tuios new-window --print-id` prints
the full window id and nothing else, for `id=$(tuios new-window --print-id)`.

**new-window waits for an attached client to place the window.** With a
client attached, `new-window` now answers once the client has placed the
window and sized its terminal, up to one second, so `unplaced` is `false` in
the usual case. It used to answer at once with the nominal geometry, and a
program started in the pane straight after the call got a resize while it
drew: glow's pager then showed a blank screen and ignored keys. With no client
attached nothing changes. A client that does not place the window within the
second leaves the answer as it was, `unplaced: true`.

**The agent review, triage, queue and approval verbs.** Twelve verbs are
new: `review-diff`, `review-note`, `send-review`, `compare-fan`,
`verify-fan`, `keep-fan`, `mark-attention`, `agent-activity`,
`queue-prompt`, `list-queued`, `cancel-queued` and `get-approval` (see
[Agent review, triage and queue verbs](#agent-review-triage-and-queue-verbs)).
Every one is built; none answers `internal` with "not built yet" any more.
The older verbs change as follows, and a
caller that sends nothing new is answered as before:

- `request-approval` takes `kind` (`approval` or `plan`), `plan`, `tool`,
  `target`, `cwd`, `deny_message` and `edit` (see [Risky approvals and
  plans](#risky-approvals-and-plans)). An unknown `kind` is `invalid_params`.
- `reply-approval` takes `risk_ack`, `plan_sha` and `edit_sha`, and
  `respond` takes `risk_ack`. What changes for a caller that sends neither is under [Risky
  approvals and plans](#risky-approvals-and-plans).
- `set-agent-state` takes `activity`, one hook event for the pane's activity
  ring. Its `event` must be one of `prompt`, `tool`, `tool_done`,
  `tool_failed` or `turn_end`, or the call is `invalid_params` and nothing is
  applied. A valid one is not recorded yet, and the state part of the report
  applies exactly as without it.
- `list-attention` takes `include_snoozed`. Nothing can be snoozed yet, so it
  lists what the plain call lists. `kinds` accepts the new kind `plan`, which
  sorts right after `approval`.
- Attention items gain `snoozed_until`, `marked_unread`, `risk`,
  `deny_message`, `plan_lines`, `plan_sha`, `held_edit` and `edit_lines`,
  each omitted when unset, and a
  close may carry the new reason `snoozed`. An item mirrored from a linked
  host keeps that host's `risk` and `plan_lines`, display only.
- `get-agent-state` and every `list-agents` entry gain `queued`, the length of
  the pane's delivery queue, 0 until the queue is built. The synced window
  state gains `agent_queued`, omitted when zero and taken from the daemon's
  own state on every client push. A row of another machine's agents
  (`list-hosts` with agents) keeps that host's `queued`, held to 0 through
  `[agents.queue]`'s ceiling of 64, display only.
- A worktree's record gains `verify`, the last `verify-fan` check in it,
  omitted when none has run.
- The event type `agent-activity` exists and is opt-in: a subscription
  receives it only when its `types` names it, so a subscriber that names no
  types never sees it. Nothing publishes it yet.
- The error codes `not_repo`, `no_notes`, `queue_full` and
  `risk_unacknowledged` are in the catalog.
- An `approval` item's `risk` can name `cut short`: the line nobody holds was
  clipped, so the rules could not read all of it. An allow acknowledges it in
  `risk_ack` like any rule. A daemon started with no config file at all marks
  approvals with the shipped rules, where it used to mark nothing.

**The activity ring is built.** `agent-activity` answers (see
[agent-activity](#agent-activity)) instead of `internal`, and these older
verbs change:

- `set-agent-state` records `activity` in the pane's activity ring when the
  report passes the identity guard (the nested-session guard behind
  `foreign_session` and `foreign_harness`), whether the state part applies or
  not: a `PostToolUse` refused by `if_state` still records its tool result. A
  report the guard refuses records nothing, even when `if_state` refused it
  first. The answer gains `activity_recorded` (bool), present only when the
  call sent `activity`. The state part is handled exactly as before.
- `set-agent-state` with `activity` also moves the pane's metadata: a `tool`
  sets `now` to `<tool>: <target>`, a `prompt` sets `prompt` to its first line
  and clears `now`, and a `tool_failed` or `turn_end` clears `now`.
- The daemon clears `now` whenever a pane's agent state moves to one other
  than `working` or `needs_input`, however it moved: a report with or without
  `activity`, a screen rule, an OSC sequence, the foreground detector or the
  silence timer. A pane at rest never keeps a stale `now`. A `model` in the activity sets `model` (source `hook`) when
  the pane does not already show that model from any source. These keys ride
  the window state's `agent_meta` like any other, so `get-agent-state`,
  `list-agents` and older clients see them as ordinary metadata.
- `set-agent-meta` refuses the keys `now` and `prompt`, set or removed, with
  `invalid_params`: they are written by tuios from hook activity. `clear`
  leaves them in place, whatever `source` it names.
- `set-agent-meta` no longer pushes state for a call that changes nothing. A
  key set to the value it holds, by the source that wrote it, keeps its
  expiry unless less than half of the TTL is left, and a call where every key
  is like that leaves the session version alone and sends clients nothing. A
  status line that writes the same values several times a second used to push
  state each time. The answer is the same either way.
- The event type `agent-activity` is published, one event per entry, carrying
  the entry as `entry`. It is not kept in the replay ring, like `output`: a
  resume whose `types` names it gets a `not_retained` gap when one was
  published after `after_seq`. Read the ring with `agent-activity` instead.

**tuios now feeds `set-agent-meta` itself.** No verb changes; what changes is
who calls two of them, and a client that draws metadata now has some to draw:

- A protocol pane (`tuios agent-proto`, what `start-agent --protocol` runs)
  calls `set-agent-meta` for its own pane with the source `protocol` and the
  keys `model`, `context`, `cost` and `plan`, each only when its value
  changes, and all of them again at the start of each turn, so values a
  restarted daemon or a clear to `none` lost come back. It also calls
  `set-agent-state` with `activity` for each prompt, tool call and finished
  turn. `state` is the state the pane last reported (`working` during a
  turn, the turn's end state for `turn_end`) and `if_state` is `none`: the
  daemon records the activity and refuses the state part on every pane that
  has a state, so the call restamps no `agent_state_at`, rewrites no
  message and pushes no state. Only a pane whose state was lost mid-turn
  (`none`, after a restart or a clear) gets its state back from it. These
  calls and the metadata go on a connection of their own, off the pane's
  input loop. It sends activity only to a daemon whose `list-verbs` lists
  `activity` for `set-agent-state`, and nothing extra to an older one.
- An ACP protocol pane whose agent names its model in `session/new`
  `models` now says so in the transcript's first line: `connected to
  opencode 1.2 (Claude Sonnet 4)` where it said `connected to opencode 1.2`.
  A Codex pane said it before, and still does.
- `tuios agent-statusline` (Claude Code's status line, opt in, and the
  opencode and Kilo plugin) calls `set-agent-meta` for its own pane with the
  source `statusline` and the keys `model`, `context` and `cost`, at most once
  every 15 seconds per pane while they change, and never with a TTL. What
  the interval held back is sent at the end of the turn: by Claude Code's
  `Stop` hook (`tuios agent-hook claude-code`, which then calls
  `set-agent-meta` for its own pane as well as `set-agent-state`), and by
  the opencode plugin's `--turn-end`.
- The opencode and Kilo plugin is version 3, so `integration status` reads a
  version 2 install as out of date until it is installed again.

**The delivery queue is built.** `queue-prompt`, `list-queued` and
`cancel-queued` now work (see
[The delivery queue](#the-delivery-queue)), and no longer answer "not built
yet". What changes for a caller that uses none of them: nothing, since a pane
has no queue until something is queued. For one that does:

- `queue-prompt` for a pane that runs no agent tuios knows of is
  `invalid_params`, and for `human` it is `no_keyboard`. A `human_nonce` that
  does not verify is `not_human`, not a quiet fall back to the caller's own
  name.
- `list-queued` with no window lists every pane of the session, not the
  focused one, and its entries gain `session`, `window`, `name` and `from`.
  Its result has `type` `queued_prompts` and `session`.
- `cancel-queued` with an `id` and no window finds the entry in any pane of
  the session. `id` together with `all` is `invalid_params`. An entry being
  typed, or one the caller may not drop, is `forbidden`; an id that is not
  queued is `invalid_params`. Its result has `type` `queue_cancelled`.
- `get-agent-state` and `list-agents` report `queued` as the pane's queue
  length, and the synced window state carries a non-zero `agent_queued` while
  something waits. A client that does not know the field drops it.
- If tuios cannot confirm delivery, the Inbox asks the person to check
  the pane before sending the message again. A `notice` says "tuios cannot
  confirm that NAME received the queued message. Check the pane before
  you send it again." If the agent takes the message within ten minutes,
  the notice closes. The message can still be in the input box when a
  turn ends or the agent asks a question.
- An upgrade can interrupt a delivery. If a message may already be in
  the pane, the queue asks the person before it types the message again.
  A pane timestamp alone does not confirm delivery.
  If the conversation changes or the sender loses access, the question
  explains the change. Check the pane before you select "Type it again".
  The queue saves the delivery status separately from the question.
- When a menu, a prompt or a small pane delays delivery, `list-queued`
  gives the reason in `waits`. After ten minutes the Inbox shows
  "A queued message waits because " and the reason. A draft has its own
  notice. The notice closes when the message leaves the queue.
- If a pane closes with unsent messages, the Inbox shows one notice.
  The notice names the sender for one message or gives the count for several messages.
  If the agent leaves an open pane, the Inbox names the sender of each unsent message in a separate notice.
  The Inbox excludes messages with an unknown outcome.
- `[agents.queue] max` is read at start and again when the config file
  changes.
- One message per rest holds across an emptied queue: a message queued just
  after the last one was typed waits for a rest the agent reaches after that
  typing, and `delivering` is false until then. The typing time is the moment
  the Enter went out, so a turn that ends while the daemon is still watching
  for the agent to take the message counts as that rest.
- For a pane whose harness cannot show working (the daemon counts its output
  as taking a message), a rest after a typed message is also output followed
  by 5 seconds of silence, since such a pane may never change state.
- `cancel-queued` of a stalled message closes its notice, and the messages
  behind it are typed at the pane's next rest, not in the rest the stalled one
  was typed into: its text may still sit in the agent's input box.
- A linked machine that gave no name drops, with `cancel-queued`, only what it
  queued on the same connection. `queue-prompt` and `cancel-queued` from a pane
  on another machine, forwarded through its report channel, are `forbidden`.

**The tuios client replies, and reads the recap.** No verb changed; the
client now calls three it did not:

- `queue-prompt` with `human_nonce` when the person sends a reply from the
  Inbox (`r` on a finished or errored item, or on a rail agent row). A reply
  that any key from `send-keys`, `run-command` or a tape touched is not sent
  at all, so every `human` entry the client queues was typed at its keyboard.
- `list-queued` and then `cancel-queued` with `human_nonce` for `x` on a rail
  agent row with messages queued, dropping the newest entry not being typed.
  An undo is a new `queue-prompt` with the same text. Neither is sent for a
  key from `send-keys`, `run-command` or a tape, so every `human` drop and
  undo the client sends was pressed at its keyboard too.
- `agent-activity` with `recap` and `since` (when the person last had the
  pane in front of them) for the Inbox's Finished detail and for the dock
  line when the person comes back to a pane. Nothing polls it.

Against a daemon without `queue-prompt`, the first reply answers
`unknown_verb` and the client stops offering reply; against one without
`agent-activity` the recap falls back to what the client counted itself.

**Fan compare, verify and keep are built.** `compare-fan`, `verify-fan` and
`keep-fan` answer instead of `internal` (see [compare-fan](#compare-fan),
[verify-fan](#verify-fan) and [keep-fan](#keep-fan)). What changes for an
existing caller:

- `verify-fan` takes `env`, with the rules of `fan`'s `env`: a call over a
  link that passes it is refused with `forbidden`.
- A worktree's `verify` record gains `note`, omitted when empty, saying why a
  failed check has no exit status: it timed out, or the daemon restarted
  while it ran. A record saved as `running` by a daemon that has since
  restarted is reported by `compare-fan` as `failed` with that note; the
  saved record itself is not rewritten.
- `verify-fan` opens a window named `verify` in each fan session it reaches.
  An attached client shows it like any other new window, without focusing
  it. It closes when the check passes and stays open when it fails, until
  someone presses enter in it.
- The daemon's shell facts gain the time the last command finished, which
  `compare-fan` reports as `last_command.at`. No other verb reports it.
- `tuios fan keep` calls `keep-fan`, and falls back to the loop over
  `remove-worktree` it ran before when the daemon answers `unknown_verb`.
  Its output and `--json` shape are unchanged, except that a sibling left
  dirty is described by the daemon's refusal plus a sentence naming
  `--stash` and `--force`, and siblings are now matched by the repository's
  main checkout rather than its directory name, so two checkouts that share
  a name no longer count as one fan.

**The Inbox's lifecycle is built** ([mark-attention](#mark-attention)). The
person can snooze an item, wake it, mark a finished pane unread, and restore
an item they dismissed or snoozed in the last 10 seconds. What changes for a
caller of the older verbs and for a subscriber:

- `list-attention` with `include_snoozed` lists the snoozed items after the
  open ones, each with `snoozed_until`. They are not in `counts`, which say
  what is waiting. Without the parameter the listing is as before and leaves
  them out.
- A snooze publishes a `close` with the reason `snoozed`, the closing item
  carrying `snoozed_until`. When the item wakes (its time comes, its fact
  changes, the person wakes or restores it) an `open` follows with the same
  `id` and `since`, so a subscriber that knows nothing of snoozing sees the
  item close and open again.
- When the fact behind a snoozed item ends (the pane leaves `needs_input`, a
  client focuses a finished pane, the pane or session closes, the thread is
  read), a `close` is published for it with that reason. A subscriber that
  took the `snoozed` close as final gets a `close` for an id it no longer
  holds, which changes nothing for it.
- `dismiss-attention` accepts the id of a snoozed item. A dismiss of
  anything but an `outbox` item or an `ask` can be undone for 10 seconds with
  `mark-attention` `restore`, which reopens it with its id and `since`. A
  held approval or plan comes back without `request_id`, since the dismiss
  ended its hold, and a plan comes back as kind `approval`, without
  `plan_sha`, `plan_lines` or `deny_message`, and an edit without
  `held_edit` or `edit_lines`.
- A hold that `request-approval` starts on a pane whose approval the person
  snoozed wakes the approval first, so the Inbox can answer it.
- The saved queue holds snoozed `finished` and `errored` items with
  `snoozed_until`, and they come back asleep after a restart; one whose time
  passed while the daemon was down wakes on start. An older daemon reading
  the file lists them as open.
- `not_human` is raised by `mark-attention` as by `dismiss-attention`.

**Reviewing is built.** `review-diff`, `review-note` and `send-review` answer
instead of `internal` (see [review-diff](#review-diff),
[review-note](#review-note) and [send-review](#send-review)). What changes for
an existing caller:

- `remove-worktree`, and so `keep-fan` and `tuios worktree rm`, drop the
  review notes kept on the worktree they remove, whether or not the directory
  was still there. Their answers are unchanged.
- A window closing drops the review notes kept for that pane. Nothing is
  published for it.
- The daemon keeps a new file, `review/notes.json` under the state directory
  (mode 0600), beside `attention/items.json`. An older daemon ignores it.
- `send-review`'s result, as `list-verbs` described it before it was built,
  named `delivered`. It carries `delivering` instead, with `queue-prompt`'s
  meaning, and gains `ids` and `queued`: the message is typed by the delivery
  queue, so the answer can only say whether it is next and the agent at rest.
- `review-diff`'s result gains `session`, `window`, `uncommitted`,
  `against_tree` and `notes` beyond what `list-verbs` listed before it was
  built, and `review-note`'s gains `session`, `window`, `worktree`, `id`,
  `removed`, and on `clear` `kept`, the count of notes left because the
  caller may not change them.
- A pane without `admin` may `add` or `edit` a note only on a pane it could
  type into itself (one that holds nothing it does not), since a note is typed
  into its pane when it is sent. Elsewhere it is `forbidden`.
- `send-review` labels every note written by someone other than the sender
  with its author ("(written by pane NAME, not by the person)"), and withholds
  a note whose author may not type into the pane now, or whose pane is gone:
  it is not typed and not marked sent, and the result lists it in `withheld`
  with `withheld_reason`. When every note picked is withheld it is
  `forbidden` and nothing is queued. Before this, a pane's note sent by the
  person was typed under the header "from the person" with nothing to tell it
  apart.
- A pane whose process runs on another machine is `not_repo`, and its hint
  now points at `tuios worktree pull` instead of a `HOST:SESSION` review:
  reviewing a session on a linked machine is not supported yet, and
  `tuios review` refuses a `HOST:` target before it dials.
- A message has a state between unread and read: seen. `read-agent-messages`
  with `to` set to a window and `peek: true` stamps `seen_at` (unix
  nanoseconds) on the unread directed messages it returns, and leaves
  `read_at` at zero, but only when the caller is that inbox's reader: the
  caller runs in the pane `to` names. A peek of a pane's inbox from another
  pane, from outside every pane, or over a link stamps nothing, because
  nobody looked as the recipient. For `to: "human"` the reader is a caller
  that may act as the person (the CLI outside every pane, an attached
  client). A peek that gets `peek_forced`, and a read with no `to`, stamp
  nothing. A marking read sets `read_at` and keeps `seen_at`. Messages
  gain `seen_at` and `was_seen` (true when the message was seen, and not read,
  before this call), each omitted when unset. The answer gains `seen` (how
  many of the `unread` messages were already seen), `marked_read` and
  `marked_seen` (how many messages this call changed). `unread` keeps its
  meaning: the returned messages not read before this call, seen ones
  included, and `unread: true` still returns the seen ones. `list-agents`
  entries gain `seen`, the part of `unread` that was seen. Attention items of
  kind `mail` gain `seen`, the part of `count` that was seen. The
  `MsgAgentMail` push gains `seen_ids` and `seen_at`, a receipt for a peek.
  Compatibility: a peer that does not know these fields sees a seen message
  with `read_at` zero, so it counts it as unread, which it still is. A client
  that gets a receipt with only `seen_ids` ignores it. Nothing is required of
  an older peer.

### list-verbs

`list-verbs` is the discovery entry point. It returns every verb with its full
parameter schema and runnable examples, the protocol range, the error-code
catalog, and the envelope shapes, which together are enough to drive the control
plane without reading this document.

Request:

```json
{"id": 1, "verb": "list-verbs"}
```

Response (abridged):

```json
{"id": 1, "result": {
  "type": "verb_list",
  "version": 1,
  "min_version": 1,
  "daemon_version": "1.4.0",
  "verbs": [
    {
      "verb": "capture-pane",
      "description": "Capture a pane's content.",
      "params": [
        {"name": "session", "type": "string", "description": "Session name. Omit from a pane for the pane's own session, and from outside every pane for the most recently active one."},
        {"name": "source", "type": "string", "description": "Which buffer to capture.",
         "accepted": ["visible", "recent"], "default": "visible"}
      ],
      "examples": ["{\"id\":1,\"verb\":\"capture-pane\",\"params\":{\"session\":\"work\",\"source\":\"recent\"}}"]
    }
  ],
  "error_codes": [{"code": "session_not_found", "description": "The named session does not exist. ..."}],
  "envelope": {"request": "{\"id\":<any>,\"verb\":\"<name>\",\"params\":{...}}", "...": "..."}
}}
```

Pass a `verb` param to describe only that verb. Each parameter carries its
`name`, `type` (`string`, `int`, `bool`, `[]string`, `[]int`, or `object` for
a JSON object such as `set-agent-meta`'s `tokens`), `description`, and
optionally `required`, `accepted`, and `default`. The `accepted` lists are the
same lists the handlers enforce, so they cannot drift from the implementation.
A verb's `returns` use the same shape. A returned field that can be `null` as
well as its type carries `"nullable": true`, as `evidence_age_ms` does.

A verb that keeps the connection after its reply, as an event stream, a byte
stream or a connection to something else, carries `stream`. `"stream": {}`
means it always does, as `subscribe` and `stream-pane` do. With `param` it
does only when that param is one of `values`, a bool param as `"true"`:
`speed-test` has `{"param": "mode", "values": ["sink", "source"]}`. A caller
that sends one request and reads one reply, such as `tuios call`, cannot make
such a call.

From the shell, `tuios list-verbs` and `tuios list-verbs --json` render the same
catalog.

## Calling a verb from a command

A program that can start a process but cannot write to the socket uses `tuios call`. It sends one verb and prints the reply as JSON.

```bash
tuios call list-sessions
tuios call list-windows '{"session":"work"}'
```

The daemon checks the call as it checks any request on the socket. `call` refuses the verbs that hold the connection open. See [`call`](CLI_REFERENCE.md#tuios-call) in the CLI reference.

## Verbs by topic

The verbs, grouped by what they do. [protocol-verbs.md](protocol-verbs.md) lists each verb with its parameters, its reply and an example. `tuios list-verbs` lists the verbs of the binary you talk to.

### Discovery

[`hello`](protocol-verbs.md#hello), [`list-verbs`](protocol-verbs.md#list-verbs).

### Sessions

[`list-sessions`](protocol-verbs.md#list-sessions), [`list-clients`](protocol-verbs.md#list-clients), [`new-session`](protocol-verbs.md#new-session), [`switch-session`](protocol-verbs.md#switch-session), [`detach-client`](protocol-verbs.md#detach-client), [`ssh-agent-path`](protocol-verbs.md#ssh-agent-path), [`display-env`](protocol-verbs.md#display-env), [`session-info`](protocol-verbs.md#session-info), [`kill-session`](protocol-verbs.md#kill-session), [`rename-session`](protocol-verbs.md#rename-session), [`set-session-name`](protocol-verbs.md#set-session-name), [`set-session-accent`](protocol-verbs.md#set-session-accent), [`set-session-space`](protocol-verbs.md#set-session-space), [`env-list`](protocol-verbs.md#env-list), [`env-show`](protocol-verbs.md#env-show), [`env-approve`](protocol-verbs.md#env-approve), [`env-revoke`](protocol-verbs.md#env-revoke).

### Windows

[`list-windows`](protocol-verbs.md#list-windows), [`get-window`](protocol-verbs.md#get-window), [`new-window`](protocol-verbs.md#new-window), [`close-window`](protocol-verbs.md#close-window), [`restart-window`](protocol-verbs.md#restart-window), [`close-workspace`](protocol-verbs.md#close-workspace), [`focus-window`](protocol-verbs.md#focus-window), [`move-window`](protocol-verbs.md#move-window), [`set-window`](protocol-verbs.md#set-window), [`split-window`](protocol-verbs.md#split-window), [`resize`](protocol-verbs.md#resize), [`popup`](protocol-verbs.md#popup), [`screenshot`](protocol-verbs.md#screenshot), [`pip`](protocol-verbs.md#pip).

### Workspaces and layout

[`list-workspaces`](protocol-verbs.md#list-workspaces), [`select-workspace`](protocol-verbs.md#select-workspace), [`set-workspace-name`](protocol-verbs.md#set-workspace-name), [`set-workspace-accent`](protocol-verbs.md#set-workspace-accent), [`set-workspace-order`](protocol-verbs.md#set-workspace-order), [`set-layout`](protocol-verbs.md#set-layout), [`layout-template`](protocol-verbs.md#layout-template), [`run-command`](protocol-verbs.md#run-command), [`layout-tree`](protocol-verbs.md#layout-tree), [`set-layout-tree`](protocol-verbs.md#set-layout-tree), [`set-layout-state`](protocol-verbs.md#set-layout-state), [`arrange`](protocol-verbs.md#arrange).

### Input and output

[`send-text`](protocol-verbs.md#send-text), [`paste-image`](protocol-verbs.md#paste-image), [`send-keys`](protocol-verbs.md#send-keys), [`list-keys`](protocol-verbs.md#list-keys), [`capture-pane`](protocol-verbs.md#capture-pane), [`run`](protocol-verbs.md#run), [`prompt`](protocol-verbs.md#prompt), [`answer-prompt`](protocol-verbs.md#answer-prompt), [`pane-history`](protocol-verbs.md#pane-history), [`pane-usage`](protocol-verbs.md#pane-usage), [`list-programs`](protocol-verbs.md#list-programs).

### Search

[`search-panes`](protocol-verbs.md#search-panes), [`command-history`](protocol-verbs.md#command-history), [`time-marks`](protocol-verbs.md#time-marks), [`list-ports`](protocol-verbs.md#list-ports).

Over a link, these verbs need `list`.

### Options, themes and the dock

[`list-options`](protocol-verbs.md#list-options), [`get-option`](protocol-verbs.md#get-option), [`apply-config`](protocol-verbs.md#apply-config), [`apply-pairing`](protocol-verbs.md#apply-pairing), [`set-option`](protocol-verbs.md#set-option), [`list-themes`](protocol-verbs.md#list-themes), [`list-glyphs`](protocol-verbs.md#list-glyphs), [`list-hooks`](protocol-verbs.md#list-hooks), [`list-dock-components`](protocol-verbs.md#list-dock-components), [`refresh-dock`](protocol-verbs.md#refresh-dock).

### Agents and messages

[`list-agents`](protocol-verbs.md#list-agents), [`crew-map`](protocol-verbs.md#crew-map), [`read-agent`](protocol-verbs.md#read-agent), [`get-agent-state`](protocol-verbs.md#get-agent-state), [`set-agent-state`](protocol-verbs.md#set-agent-state), [`explain-agent-detect`](protocol-verbs.md#explain-agent-detect), [`agent-hook-event`](protocol-verbs.md#agent-hook-event), [`agent-statusline-event`](protocol-verbs.md#agent-statusline-event), [`explain-agent-screen`](protocol-verbs.md#explain-agent-screen), [`send-agent-message`](protocol-verbs.md#send-agent-message), [`read-agent-messages`](protocol-verbs.md#read-agent-messages), [`ask-agent`](protocol-verbs.md#ask-agent), [`ask-human`](protocol-verbs.md#ask-human), [`set-agent-meta`](protocol-verbs.md#set-agent-meta), [`set-agent-session`](protocol-verbs.md#set-agent-session), [`report-agent-activity`](protocol-verbs.md#report-agent-activity), [`agent-mail-notice`](protocol-verbs.md#agent-mail-notice), [`artifact-list`](protocol-verbs.md#artifact-list), [`agent-transcript`](protocol-verbs.md#agent-transcript), [`start-agent`](protocol-verbs.md#start-agent), [`resume-agent`](protocol-verbs.md#resume-agent), [`agent-activity`](protocol-verbs.md#agent-activity), [`resolve-pane`](protocol-verbs.md#resolve-pane), [`pane-grants`](protocol-verbs.md#pane-grants), [`set-pane-grants`](protocol-verbs.md#set-pane-grants), [`set-lead-answers`](protocol-verbs.md#set-lead-answers), [`let-lead-answer`](protocol-verbs.md#let-lead-answer), [`request-access`](protocol-verbs.md#request-access), [`access-question`](protocol-verbs.md#access-question), [`list-access`](protocol-verbs.md#list-access), [`remove-access`](protocol-verbs.md#remove-access), [`trusted-repos`](protocol-verbs.md#trusted-repos), [`restrict-connection`](protocol-verbs.md#restrict-connection), [`list-conversations`](protocol-verbs.md#list-conversations), [`forget-conversation`](protocol-verbs.md#forget-conversation).

### The Inbox, the queue and review

[`list-attention`](protocol-verbs.md#list-attention), [`list-slow-commands`](protocol-verbs.md#list-slow-commands), [`peek-prompt`](protocol-verbs.md#peek-prompt), [`respond`](protocol-verbs.md#respond), [`get-approval`](protocol-verbs.md#get-approval), [`request-approval`](protocol-verbs.md#request-approval), [`reply-approval`](protocol-verbs.md#reply-approval), [`answer-ask`](protocol-verbs.md#answer-ask), [`askpass`](protocol-verbs.md#askpass), [`dismiss-attention`](protocol-verbs.md#dismiss-attention), [`mark-attention`](protocol-verbs.md#mark-attention), [`keep-draft`](protocol-verbs.md#keep-draft), [`release-agent-message`](protocol-verbs.md#release-agent-message), [`queue-prompt`](protocol-verbs.md#queue-prompt), [`steer-agent`](protocol-verbs.md#steer-agent), [`stop-turn`](protocol-verbs.md#stop-turn), [`reply-history`](protocol-verbs.md#reply-history), [`add-reply-history`](protocol-verbs.md#add-reply-history), [`list-queued`](protocol-verbs.md#list-queued), [`cancel-queued`](protocol-verbs.md#cancel-queued), [`review-diff`](protocol-verbs.md#review-diff), [`review-stage`](protocol-verbs.md#review-stage), [`review-revert`](protocol-verbs.md#review-revert), [`review-note`](protocol-verbs.md#review-note), [`send-review`](protocol-verbs.md#send-review), [`list-checkpoints`](protocol-verbs.md#list-checkpoints), [`checkpoint-diff`](protocol-verbs.md#checkpoint-diff), [`restore-checkpoint`](protocol-verbs.md#restore-checkpoint).

The verbs that act as the person need the nonce a client receives when it attaches, or the nonce of [`attach-presence`](#attach-presence). They refuse a caller inside a pane even when it has a copy.

### Task cards

The verbs behind `tuios task` and the [task board](https://tuios.dev/docs/task-boards). A pane needs the `task` grant to change a card, and changes only the card it holds unless it holds `admin`.

[`add-task`](protocol-verbs.md#add-task), [`list-tasks`](protocol-verbs.md#list-tasks), [`get-task`](protocol-verbs.md#get-task), [`claim-task`](protocol-verbs.md#claim-task), [`finish-task`](protocol-verbs.md#finish-task), [`set-task-stage`](protocol-verbs.md#set-task-stage), [`block-task`](protocol-verbs.md#block-task), [`release-task`](protocol-verbs.md#release-task), [`remove-task`](protocol-verbs.md#remove-task), [`attach-task`](protocol-verbs.md#attach-task), [`detach-task`](protocol-verbs.md#detach-task), [`get-task-attachment`](protocol-verbs.md#get-task-attachment), [`get-task-dispatch`](protocol-verbs.md#get-task-dispatch).

A pane attaches to the card it holds, and to the card it finished while that card waits in `verify` or `review`. A name already on the card with other content is `invalid_params` unless `replace` is set. With the same content it is left as it is and named in `unchanged`, so a retry succeeds. A state push never carries a card's attachments.

### Files and worktrees

[`stash-put`](protocol-verbs.md#stash-put), [`stash-get`](protocol-verbs.md#stash-get), [`stash-list`](protocol-verbs.md#stash-list), [`file-preview`](protocol-verbs.md#file-preview), [`file-preview-run`](protocol-verbs.md#file-preview-run), [`new-worktree`](protocol-verbs.md#new-worktree), [`list-worktrees`](protocol-verbs.md#list-worktrees), [`remove-worktree`](protocol-verbs.md#remove-worktree), [`unlock-worktree`](protocol-verbs.md#unlock-worktree), [`fan`](protocol-verbs.md#fan), [`compare-fan`](protocol-verbs.md#compare-fan), [`verify-fan`](protocol-verbs.md#verify-fan), [`keep-fan`](protocol-verbs.md#keep-fan), [`bundle-worktree`](protocol-verbs.md#bundle-worktree), [`ship-commit`](protocol-verbs.md#ship-commit), [`ship-merge`](protocol-verbs.md#ship-merge), [`ship-push`](protocol-verbs.md#ship-push), [`ship-pr`](protocol-verbs.md#ship-pr), [`ship-status`](protocol-verbs.md#ship-status).

`ship-push` and `ship-pr` send nothing on the first call. They answer `confirm_required`: the hint's `available` lists what would be sent, and `confirm` carries a token. Call again with that token. A caller inside a pane or on a restricted connection also needs the person's `allow` in the Inbox, and the call waits for it (`wait`, default 120000 ms). See [Ship](https://tuios.dev/docs/ship) and [Checkpoints](https://tuios.dev/docs/checkpoints).

### Other machines

[`list-hosts`](protocol-verbs.md#list-hosts), [`disconnect-host`](protocol-verbs.md#disconnect-host), [`connect-host`](protocol-verbs.md#connect-host), [`mute-host`](protocol-verbs.md#mute-host), [`list-host-sessions`](protocol-verbs.md#list-host-sessions), [`list-host-agents`](protocol-verbs.md#list-host-agents), [`open-host-connection`](protocol-verbs.md#open-host-connection), [`stream-pane`](protocol-verbs.md#stream-pane), [`report-viewer`](protocol-verbs.md#report-viewer), [`attach-presence`](protocol-verbs.md#attach-presence), [`register-push`](protocol-verbs.md#register-push), [`trp-pin`](protocol-verbs.md#trp-pin), [`trp-token-create`](protocol-verbs.md#trp-token-create), [`trp-token-folders`](protocol-verbs.md#trp-token-folders), [`trp-token-list`](protocol-verbs.md#trp-token-list), [`trp-token-revoke`](protocol-verbs.md#trp-token-revoke), [`restrict-to-grants`](protocol-verbs.md#restrict-to-grants).

Rex servers: [`list-rex`](protocol-verbs.md#list-rex), [`rex-pane`](protocol-verbs.md#rex-pane), [`rex-show`](protocol-verbs.md#rex-show), [`rex-close`](protocol-verbs.md#rex-close). See [REX.md](REX.md).

### File transfers

These verbs act on the files of the machine whose daemon answers them. To reach the files of another machine, send them on a connection from `open-host-connection`. That machine's [`files` policy](CONFIGURATION.md#files-over-a-link) then decides. Every path is absolute or starts with `~`. A pane needs the `admin` grant to use them.

[`file-stat`](protocol-verbs.md#file-stat), [`file-list`](protocol-verbs.md#file-list), [`file-read`](protocol-verbs.md#file-read), [`file-hash`](protocol-verbs.md#file-hash), [`file-find`](protocol-verbs.md#file-find), [`file-walk`](protocol-verbs.md#file-walk), [`file-mkdir`](protocol-verbs.md#file-mkdir), [`file-rename`](protocol-verbs.md#file-rename), [`file-remove`](protocol-verbs.md#file-remove), [`file-trash`](protocol-verbs.md#file-trash), [`file-untrash`](protocol-verbs.md#file-untrash), [`open-file-stream`](protocol-verbs.md#open-file-stream), [`file-commit`](protocol-verbs.md#file-commit), [`file-drop-dir`](protocol-verbs.md#file-drop-dir), [`transfer-start`](protocol-verbs.md#transfer-start), [`transfer-list`](protocol-verbs.md#transfer-list), [`transfer-pause`](protocol-verbs.md#transfer-pause).

A copy goes on after the client exits, after a dropped link and after a daemon restart. Each file is checked with sha256 before it is put in place, and keeps the permission bits and modification time of the original. A destination that exists answers `file_exists` unless the call passes `conflict`: `replace`, `keep-both`, `merge` (a folder into a folder) or `fail`. With `move`, the original is removed after every file is checked. A folder copy preserves symbolic links. A move leaves them in place. The row counts skipped links, named pipes, sockets and devices in `skipped`. See [Remote Hosts](https://tuios.dev/docs/remote-hosts#copy-files-between-machines).

More verbs, `open-pane`, `pane-agent`, `pane-cwd`, `pane-ports`, `resize-pane`, `read-dir`, `wait-dir`, `close-pane`, `pane-calls`, `paste-pane-image` and `link-peer`, are what one daemon calls on another to run a window's process on a different machine. You do not normally call them yourself.

With `[agents] enabled = false`, every agent verb fails with `agents_disabled`, and so do the agent conditions of `wait-for`. See [Turn off agent features](https://tuios.dev/docs/agents-off).

### Events and waiting

[`subscribe`](protocol-verbs.md#subscribe), [`unsubscribe`](protocol-verbs.md#unsubscribe), [`wait-for`](protocol-verbs.md#wait-for).

### Holds

Named holds that every session of the daemon sees, such as a quiet window for timing runs. See [Holds](#take-hold-release-hold-check-hold-and-list-holds). Holds on one checkout, file or phone. See [Holds on things](#hold-thing).

[`take-hold`](protocol-verbs.md#take-hold), [`release-hold`](protocol-verbs.md#release-hold), [`check-hold`](protocol-verbs.md#check-hold), [`list-holds`](protocol-verbs.md#list-holds), [`hold-thing`](protocol-verbs.md#hold-thing).

### Other verbs

[`agent-message-receipts`](protocol-verbs.md#agent-message-receipts), [`agent-preset`](protocol-verbs.md#agent-preset), [`agent-readiness`](protocol-verbs.md#agent-readiness), [`clear-history`](protocol-verbs.md#clear-history), [`close-pane`](protocol-verbs.md#close-pane), [`daemon-upgrade`](protocol-verbs.md#daemon-upgrade), [`daemon-upgrade-check`](protocol-verbs.md#daemon-upgrade-check), [`delegate`](protocol-verbs.md#delegate), [`delete-buffer`](protocol-verbs.md#delete-buffer), [`drop-files`](protocol-verbs.md#drop-files), [`exec`](protocol-verbs.md#exec), [`file-abort`](protocol-verbs.md#file-abort), [`file-check`](protocol-verbs.md#file-check), [`get-keep-awake`](protocol-verbs.md#get-keep-awake), [`get-note`](protocol-verbs.md#get-note), [`host-speed-test`](protocol-verbs.md#host-speed-test), [`judge-fan`](protocol-verbs.md#judge-fan), [`link-peer`](protocol-verbs.md#link-peer), [`list-buffers`](protocol-verbs.md#list-buffers), [`list-pipe-panes`](protocol-verbs.md#list-pipe-panes), [`list-push`](protocol-verbs.md#list-push), [`list-recordings`](protocol-verbs.md#list-recordings), [`list-routes`](protocol-verbs.md#list-routes), [`mark-recording`](protocol-verbs.md#mark-recording), [`open-pane`](protocol-verbs.md#open-pane), [`open-tree-stream`](protocol-verbs.md#open-tree-stream), [`pane-agent`](protocol-verbs.md#pane-agent), [`pane-calls`](protocol-verbs.md#pane-calls), [`pane-cwd`](protocol-verbs.md#pane-cwd), [`pane-kitty-medium`](protocol-verbs.md#pane-kitty-medium), [`pane-ports`](protocol-verbs.md#pane-ports), [`paste-buffer`](protocol-verbs.md#paste-buffer), [`paste-pane-image`](protocol-verbs.md#paste-pane-image), [`pipe-pane`](protocol-verbs.md#pipe-pane), [`place-agent`](protocol-verbs.md#place-agent), [`plugin-cell`](protocol-verbs.md#plugin-cell), [`plugin-confirm`](protocol-verbs.md#plugin-confirm), [`plugin-notify`](protocol-verbs.md#plugin-notify), [`port-connect`](protocol-verbs.md#port-connect), [`rail-pane`](protocol-verbs.md#rail-pane), [`read-dir`](protocol-verbs.md#read-dir), [`record-pane`](protocol-verbs.md#record-pane), [`remove-push`](protocol-verbs.md#remove-push), [`report-program-status`](protocol-verbs.md#report-program-status), [`report-result`](protocol-verbs.md#report-result), [`preview-result`](protocol-verbs.md#preview-result), [`resize-pane`](protocol-verbs.md#resize-pane), [`resize-window`](protocol-verbs.md#resize-window), [`retry-host`](protocol-verbs.md#retry-host), [`run-task-verify`](protocol-verbs.md#run-task-verify), [`set-agent-quiet`](protocol-verbs.md#set-agent-quiet), [`set-buffer`](protocol-verbs.md#set-buffer), [`set-fan-verdict`](protocol-verbs.md#set-fan-verdict), [`set-keep-awake`](protocol-verbs.md#set-keep-awake), [`set-note`](protocol-verbs.md#set-note), [`set-session-order`](protocol-verbs.md#set-session-order), [`set-task-dispatch`](protocol-verbs.md#set-task-dispatch), [`show-buffer`](protocol-verbs.md#show-buffer), [`speed-test`](protocol-verbs.md#speed-test), [`stop-pipe-pane`](protocol-verbs.md#stop-pipe-pane), [`stop-recording`](protocol-verbs.md#stop-recording), [`swap-window`](protocol-verbs.md#swap-window), [`tml-close`](protocol-verbs.md#tml-close), [`tml-get`](protocol-verbs.md#tml-get), [`tml-input`](protocol-verbs.md#tml-input), [`tml-list`](protocol-verbs.md#tml-list), [`tml-open`](protocol-verbs.md#tml-open), [`tml-patch`](protocol-verbs.md#tml-patch), [`tml-place`](protocol-verbs.md#tml-place), [`tml-replace`](protocol-verbs.md#tml-replace), [`tml-validate`](protocol-verbs.md#tml-validate), [`transfer-answer`](protocol-verbs.md#transfer-answer), [`transfer-cancel`](protocol-verbs.md#transfer-cancel), [`transfer-clear`](protocol-verbs.md#transfer-clear), [`transfer-resume`](protocol-verbs.md#transfer-resume), [`wait-dir`](protocol-verbs.md#wait-dir), [`zoom-window`](protocol-verbs.md#zoom-window).

## Examples

```bash
# Create a headless session and run a build in it
printf '{"verb":"new-session","params":{"name":"ci"}}\n' | nc -U "$SOCK"
printf '{"verb":"send-text","params":{"session":"ci","text":"make test\\n"}}\n' | nc -U "$SOCK"

# Block until it finishes, then read the last 20 lines
printf '{"verb":"wait-for","params":{"condition":"window-output","session":"ci","pattern":"(PASS|FAIL)","timeout":600000}}\n' | nc -U "$SOCK"
printf '{"verb":"capture-pane","params":{"session":"ci","source":"recent","lines":20}}\n' \
  | nc -U "$SOCK" | jq -r .result.content

# Watch for bells and exits in every session
printf '{"verb":"subscribe","params":{"types":["bell","window-exit"]}}\n' | nc -U "$SOCK" | jq -c .
```

## Error codes

| Code | Meaning |
| --- | --- |
| `invalid_request` | The line was not a valid request envelope (bad JSON, or missing verb). |
| `unknown_verb` | No verb by that name. |
| `invalid_params` | The params failed to decode, or a required field was missing. |
| `session_not_found` | The named session does not exist (or no sessions exist). |
| `session_exists` | new-session was given a name the daemon already holds. |
| `fan_exists` | fan was given the name of a fan that exists in the repository, with no `join`. The hint lists the fan's sessions that the caller reaches. |
| `window_not_found` | The window target did not resolve to a window. |
| `no_windows` | The session has no windows to act on. |
| `pty_not_found` | The target window has no live PTY. |
| `lease_expired` | On a `stream-pane` connection, as an E frame: no L frame came within the lease time, so the lease on the pane's size was released. |
| `plugin_needs_approval` | In a plugin's error (`tuios plugins list` and `tuios plugins info`): the plugin waits for the person's approval on this machine. |
| `plugin_admin_not_approved` | In a plugin's error: the approval on this machine does not cover the plugin's admin grant. |
| `plugin_id_shadowed` | In a plugin's error: another plugin with the same id was found first, so this copy does not run. |
| `needs_client` | The verb needs a live renderer that is not attached. |
| `option_not_found` | No option by that path exists. The hint carries the closest match. |
| `command_failed` | A verb routed to the attached client came back failed or timed out. |
| `timeout` | A wait-for condition did not match before its timeout elapsed. |
| `not_ready` | The target agent was mid-turn, so the call declined to type at it. `resume-agent` raises it for a pane whose shell is not at its prompt. |
| `not_resumable` | `resume-agent` found no conversation it can resume in the pane: none recorded, a harness with no `[resume]` command, an id that is not one plain shell token, or a pane on another machine. Nothing was typed. |
| `no_shell_integration` | The pane's shell has sent no OSC 133 marks, or marks its prompts and not its commands, so `run` cannot tell where a command starts and ends, and `capture-pane` with `last-command-output` has no finished command to read. Nothing was typed, except by a `run` that found out after typing, which says so. |
| `not_at_prompt` | `run` typed nothing because a command is running in the pane. The message names it; the hint names the `wait-for command-finished` call that waits for it. |
| `agent_blocked` | ask-agent declined to type at an agent on `needs_input`, because the text would answer its prompt. Nothing was typed. The hint names `capture-pane`. |
| `prompt_stalled` | ask-agent typed the question and sent Enter, and within `stall_timeout` the pane did not show that it took it. The question was typed; look at the pane before sending it again. The hint names `capture-pane`. |
| `loop_refused` | The call would loop: a pane addressing itself, or an ask that closes a cycle with one in flight. |
| `rate_limited` | The sender is over the cross-agent message rate cap. |
| `not_human` | Only the person at an attached client may make this call, and it carried no nonce from a live attach. `dismiss-attention`, `mark-attention`, `respond`, `reply-approval` and `agent-transcript` raise it. |
| `prompt_changed` | `respond` pressed nothing: the pane is not on `needs_input`, no rule reads its prompt now, the prompt is not the one `prompt_id` names, or another client already answered it. Read it again with `peek-prompt`. |
| `condition_failed` | An `if_` parameter or `expect` names a condition that does not hold now: another session has the name, another pane holds the card, the card moved, another agent is in the pane, or the agent works or asks a question. Nothing was changed, unless the hint says that text is in the input box. The hint names the parameter. |
| `no_keyboard` | The target is the person's inbox, `human`, which has no pane to type into. |
| `confirm_required` | A write by `select`, or a `ship-push` or `ship-pr`, sent nothing: it carried no `confirm` token, or a token for something other than what would be sent now. The hint lists the panes, or what the push would send, in `available`, and carries the token in `confirm`. |
| `no_transcript` | `agent-transcript` found no transcript for the pane: it is not joined to one, or the file is gone. `read-agent` found no conversation of the agent in the pane. Nothing was read. |
| `unsupported_harness` | `agent-transcript` cannot read the transcript of the pane's harness. Supported readers are listed under [agent-transcript](#agent-transcript). |
| `forbidden` | The caller may not do what it asked. A process inside a pane of this daemon cannot send or ask as `human`, and a machine linked to this one cannot call what its link policy does not grant; the hint names the capability and the `[hosts]` table that grants it. Nothing was done. |
| `protocol_mismatch` | The caller's protocol version is outside the range this daemon serves. Only `hello` produces it. |
| `unknown_host` | No host by that name is configured. Host names are matched exactly. |
| `host_unreachable` | The host is configured and is not answering: its link is down, or the far side does not reply. Check the remote queue before retrying. Only `send-agent-message` with `host` keeps a message for a host that is down, and it answers `queued` instead of this. A write to a window on another machine whose link is being restored also answers it. |
| `host_refused` | The host's link is up and cannot take another connection. |
| `unknown_pane` | This daemon is not running a pane with that id. |
| `upgrade_refused` | `daemon-upgrade` did not start: the new binary failed the preflight, the daemon holds something a live upgrade cannot hand over (a pane on another machine, a running fan check, a capturing popup, a hook or a plugin command), or this platform cannot hand off. Nothing was changed. The message says which. |
| `upgrade_not_answered` | `daemon-upgrade` from a pane got no answer: nobody answered the dialog at an attached client within 60 seconds, or it closed with no answer. Nothing was changed. Call again and ask the person to choose Yes, or run the upgrade from a terminal outside tuios. |
| `daemon_upgrading` | A live upgrade replaced the daemon's image while it worked on, or waited in, this call. The connection closes after it. A call that reads or waits can be made again: the new image answers, with the same panes. A call that changes something, such as `fan` or `send-text`, may have partly run, so check what it did before calling again. |
| `upgrade_try_again` | A live upgrade was under way when this call came, and the daemon did not run it. Nothing was done. The connection closes after it. Make the call again on a new connection: the upgraded daemon answers it. A `tuios` command does this by itself. |
| `internal` | An unexpected server side failure. |
| `not_worktree` | The session is not in a git worktree, so there is nothing to remove or diff. |
| `worktree_dirty` | remove-worktree refused: the worktree holds uncommitted changes and neither `stash` nor `force` was passed. Nothing was removed. |
| `git_failed` | A git command failed. The message is git's own. The repository is as it was. |
| `repo_not_found` | No checkout on this machine has the origin `repo_url` names, and `clone` was not passed. Pass `clone`, a `repos_root`, or `repo` with the directory. |
| `not_repo` | No git repository is under the pane or session named, so there is nothing to review. Nothing was read. |
| `no_notes` | `send-review` found no unsent review notes for the pane. Nothing was typed. |
| `hunk_changed` | `review-stage` or `review-revert` did not find the file or the hunk in the diff now. Nothing was changed. Read the diff again with the same `index` and `context`. |
| `index_changed` | `review-stage` did not undo the call: the index changed after it. Nothing was changed. |
| `whole_file_only` | `review-stage` stages a rename, a binary file, a file that became a link or a submodule (or the reverse), or a file past the diff caps only whole, and `review-revert` does not revert one. Nothing was changed. Leave `hunk` and `lines` out to stage it. |
| `agent_writing` | `review-revert` refused: an agent that made a line of the hunk works now. Nothing was changed. Revert it once the agent is at rest, or send it a note. |
| `revert_changed` | `review-revert` did not undo a revert: the file changed since, or the daemon no longer keeps that revert. Nothing was changed. |
| `no_checkpoint` | The pane has no checkpoint by that number, or none at all. Nothing was read or changed. The hint lists the numbers it has. |
| `nothing_to_commit` | `ship-commit` found no change in the work tree. `ship-push` and `ship-pr` raise it for a branch with no commit. Nothing was changed. |
| `merge_conflict` | `ship-merge` stopped on conflicts and undid the merge. The main checkout is as it was. The hint lists the files in `available`. |
| `checkout_dirty` | `ship-merge` refused: the main checkout has uncommitted changes to tracked files, a merge or rebase in progress, is not on the branch to merge into, or the branch cannot be fast-forwarded under `ff-only`. Nothing was merged. |
| `no_remote` | `ship-push` or `ship-pr` found no remote to push to, or not the one named. Nothing was pushed. |
| `gh_unavailable` | `ship-pr` or `ship-status` with `refresh` needs the gh CLI, and it is not installed or not logged in. Nothing was pushed or opened. |
| `queue_full` | The pane's delivery queue holds `[agents.queue] max` messages. Nothing was queued. |
| `no_buffer` | No paste buffer has the name given, or there are no buffers when none was named. Nothing was read, pasted or deleted. |
| `edit_unreviewed` | An allow for a held edit came without `edit_sha` naming the digest of the body the hold serves. Nothing was answered and the hold runs on. |
| `risk_unacknowledged` | An allow for an approval that matched risk rules came without `risk_ack` naming exactly those rules. Nothing was answered. |
| `agents_disabled` | The verb is an agent feature, and `[agents] enabled = false` turned the agent features off. Nothing was done. |
| `no_file` | A file verb was given a path that does not exist on that machine. Nothing was read or changed. |
| `file_exists` | The destination exists, and the call was not told what to do with it (`conflict`, or `replace` for `file-rename`). Nothing was changed. |
| `no_permission` | The user the daemon runs as may not read or change that path. Nothing was changed. |
| `hash_mismatch` | A part's bytes did not match the sender's sha256, so the part was removed and nothing was put in place. A transfer copies that file once more by itself. |
| `source_changed` | A file changed on its machine while it was copied: its size or modification time is not what the copy started from. Nothing was put in place for that file. |
| `cross_device` | `file-rename` cannot move a path to another disk. Nothing was moved. |
| `disk_full` | The disk had no room for the write. What was written stays in the part. |
| `no_transfer` | No transfer has that id. A finished one leaves the list 30 minutes after it ends. |
| `busy` | The daemon had no room for the request now, (`transfer-start`) another copy writes that destination now, or (`daemon-upgrade`) a live upgrade is already running. Nothing was done. |
| `invalid_tml` | The TML document does not parse or does not validate. Nothing was opened or changed. The error carries `problems`: each one has `at` (a JSON Pointer to the node), `code`, `message`, and where it helps `did_you_mean`, `accepted` or `available`. |
| `no_surface` | No open TML surface has that id. It closed, or the id is wrong. `list-windows` names the surface of each TML window. |
| `too_many_surfaces` | The caller holds as many open TML surfaces as it may: one caller holds 8, and the person 32 per session. Nothing was opened. |
| `too_many_connections` | The daemon already serves its maximum number of connections and closed this one. Close some clients or commands and try again. |
| `attachment_limit` | `attach-task` refused because the card already holds `[tasks] attachments_per_card` attachments. Detach one with `detach-task` first. |
| `attachment_too_large` | `attach-task` refused a file over `[tasks] attachment_max_mib`, or one that would push the session over `attachment_session_mib`. |
| `no_attachment` | The task card has no attachment with that name. Call `get-task` to list attachments. |
| `no_task` | The named task card does not exist in the session, or `claim-task next` found no open, unheld, unblocked card. |
| `task_held` | `claim-task` named a card that another pane holds. |
| `task_done` | `block-task` named a card that is already done. Move the card to another stage first. |
| `held` | Another holder owns the hold named by `take-hold`, `check-hold`, or `release-hold` without `force`. Or a thing that `hold-thing`, `file-commit` or `open-file-stream` names is held. |
| `stale_hold` | The hold on a thing ended, or the number is not its number. Nothing changed. |
| `branch_exists` | `new-worktree` with `new_branch` named a branch, worktree folder, or session that already exists. |
| `worktree_detached` | `remove-worktree` refused because the worktree sits on a detached HEAD with commits not on any branch. |
| `worktree_nested` | `remove-worktree` refused because an ignored or untracked path holds a nested git repository. |
| `worktree_not_locked` | `unlock-worktree` refused because git does not hold the worktree locked. |
| `worktree_lock_live` | `unlock-worktree` refused because a live process holds the lock and `force` was not passed. |
| `cannot_render` | The verb must render, and this daemon was built without rendering code (`tuios-server`). Run the daemon with `tuios`. |
| `full_screen` | `clear-history` refused because a full-screen program uses the pane's alternate screen. Quit the program and try again. |
| `no_machine` | No machine can start the agent now. The message gives each machine's reason. |
| `no_pipe` | `stop-pipe-pane` named a pane that has no active pipe. |
| `no_recording` | `stop-recording` or `mark-recording` named a pane that is not being recorded. |
| `no_row_ids` | `pane-history` ran on a pane whose emulator gives history rows no IDs. |
| `no_trash` | `file-trash` ran on a system with no supported trash (such as Windows). `file-remove` deletes the file permanently. |
| `pane_ended` | The window's pane ran on another machine and can no longer return. Close the window or open a new one there. |
| `same_session` | `move-window` received a `to_session` that matches the window's current session. |
| `pane_not_movable` | `move-window` cannot move a popup, scratch pane, TML pane, or remote pane to another session. |
| `port_closed` | `port-connect` found nothing listening on that loopback port on this machine. |
| `port_unreachable` | `port-connect` could not reach the port because the connection timed out or a policy refused it. |

Codes are stable and additive: existing codes never change meaning, and a new
code is only ever introduced for a condition that previously had none. A client
should treat an unrecognized code as a generic failure and fall back to
`message`. The live catalog with descriptions is in the `list-verbs` result.

## How verbs interact with an attached client

Read verbs (`list-sessions`, `session-info`, `list-windows`, `get-option`) and
input verbs (`send-text`, `capture-pane`, `resize`) always answer from daemon
owned state and the daemon owned PTYs, so they work with or without an attached
TUI.

`new-window`, `close-window` and the `RenameWindow` command always act on daemon
owned state, attached or not. Adding a window to the window set with a PTY under
it, removing one and killing its PTY, and naming a window are the daemon's to do;
an attached client is told what happened and re-renders. There is no second
implementation for these and no round trip to a client that can time out. This is
also the path a keystroke takes: pressing the create or close chord in an
attached TUI sends the same command the CLI would.

The one thing the daemon cannot decide about a window it creates is where the
window goes, because it has no viewport and attached clients may have different
ones. Rather than guess, it sets `unplaced` on the window it hands out. A client
that receives an unplaced window puts it where it would have put a window of its
own and clears the flag by pushing the geometry it chose. A window state without
the field is placed, so state written before this existed is read exactly as
before.

The keymap actions that only change the focus, a pane's workspace or whether
it is minimized run in the daemon too, attached or not: `select_window_N`,
`send_to_workspace_N`, `move_and_follow_N`, `break_pane`, `close_workspace`,
`move_workspace_left`, `move_workspace_right`, `minimize_window` (and the
`MinimizeWindow` and `RestoreWindow` commands) and `restore_all`. `run-command`
answers `routed: false` for them, and the TUI's own key for one sends it to
the daemon instead of changing its copy and pushing it, so two clients that
press one at once both land. A client says it does this with `daemon_actions`
in its hello, and the daemon offers it in its welcome. While a client that did
not say so is attached, the daemon routes these actions to a client as
before, because that client runs its key in its own state. `last_pane` stays
the client's: it goes back across workspaces from the client's own record.

The swap and resize steps (`swap_left`, `swap_right`, `swap_up`, `swap_down`,
`resize_pane_DIR_5` and `_20`) and the focus moves (`focus_up`, `focus_down`,
`terminal_focus_DIR`) run in the daemon the same way, but only on a tiled
workspace in the split layout, where the daemon arranges the panes from its
tree. In the scrolling and master-stack layouts, and with tiling off, they are
routed to a client as before. The TUI's swap and resize keys in the split layout
go to the daemon. Its focus keys stay in the client, because a focus key can
leave or enter the rail or go to an editor in the pane.

The layout shape actions run in the daemon too, in any layout, through the
`arrange` verb's engine, one op per session at a time: `toggle_tiling`,
`cycle_layout`, `rotate_split`, `equalize_splits`, `cycle_master_position`,
`set_master_position_SIDE`, `add_master`, `remove_master` and
`swap_with_master`, and the tape commands of the same names (`RotateSplit`,
`AddMaster` and the rest). `resize_master_grow` and `resize_master_shrink` run
there in the split layout only. The TUI's keys for them go to the daemon and
show their dock message from the client's own state, except the keys for
`toggle_tiling` and `cycle_layout`, which the client runs itself: its switch
settles the panes' sizes and borders in one step. `resize_height_grow` and
`resize_height_shrink` run in the daemon in the split layout, as the width
steps do. The scrolling layout's strip actions (`scroll_consume`,
`scroll_expel`, `scroll_move_*`, `scroll_cycle_width`, `scroll_maximize`, and
`scroll_focus_*` by run-command) run in the daemon too, through the `arrange`
verb's engine, while every attached TUI takes the columns as ops (below). The
TUI's strip keys go to the daemon; its scroll focus keys stay in the client.

The size and scheme actions of the split layout run in the daemon in the same
way, on a tiled workspace in the split layout: `resize_width_N` and
`resize_height_N` (N from 10 to 90, the focused pane's share of the layout in
percent), the left and top edge steps (`resize_master_grow_left`,
`resize_master_shrink_left`, `resize_height_grow_top`,
`resize_height_shrink_top`, which do nothing for a pane at that edge),
`set_tiling_scheme_SCHEME` and `cycle_tiling_scheme`. A scheme action
answers `tiling_scheme` with the scheme the workspace's tree has now, and
refuses when tiling is off or the workspace has no tiled pane. The TUI's keys
for them go to the daemon in the split layout. The layout mode actions
`layout_bsp`, `layout_master_stack`, `layout_scrolling` and `layout_off` run
in the daemon through the `arrange` verb's `mode` op; the TUI runs its own
keys for them, as for `cycle_layout`.

The pane mark is the session's: `marked_pane` in the state, which only the
daemon writes. `mark_pane` marks the focused pane, or clears the mark when it
is the marked one, and `list-windows` sets `marked` on that pane.
`join_marked_SIDE` moves the marked pane to that side of the focused one, as
`move-window --beside` does, in the BSP layout only, and clears the mark. The
TUI's keys for both go to the daemon. `preselect_SIDE` makes the next window
the daemon opens with no client attached split the focused pane on that side,
once. `new_window_ssh`, `split_ssh_horizontal` and `split_ssh_vertical`
open a pane that follows the focused pane's ssh, and answer `ssh` false when
there is none to follow. `next_saved_layout` and `prev_saved_layout` load the
next or the previous layout that `layout-template` lists, and answer its
`name`. `session.RunsHeadless` names every keymap action the daemon runs for
a client with no keymap of its own.

The files section's actions take their paths after the action name, as in
`run-command file_rename ~/notes/a.txt b.txt`, or `args` in the JSON verb. The
daemon runs them with or without a TUI attached, through the same code the TUI's
files sidebar uses on the row under its cursor. A path is absolute or starts
with `~`. A linked machine is refused: it uses the file verbs, which check what
the link may change.

| Action | Arguments | Answer |
| --- | --- | --- |
| `file_create` | a folder and a name; a name that ends in `/` makes a folder | `path` |
| `file_rename` | a path and its new name | `from`, `to` |
| `file_delete` | one or more paths; they go to the trash, or are deleted for good when `appearance.sidebar.file_delete` is `permanent` | `trashed` or `deleted` |
| `file_delete_forever` | one or more paths | `deleted` |
| `file_copy`, `file_cut` | one or more paths, kept for the session's next `file_paste` | `paths`, `move` |
| `file_paste` | the folder to paste into; a name in use gets a free `name (N)` | `done`, `renamed` |
| `file_edit` | a text file, opened in a new pane with `appearance.sidebar.editor` | `window_id` |

The other files actions act on what a client shows, so a client runs them with
the verbs it already has: `file_open` with `file-list` or `file-stat`,
`file_copy_path` with `file-stat` and its own clipboard, `file_quick_look`
with `file-preview`, `file_search` with `file-walk`, `file_send` with
`transfer-start`, `file_insert_path` with `send-text`, and
`file_open_system` with the opener of the machine the client runs on.

These session, dispatch and screenshot actions run through the verb that does
the same work, so the caller's scope and link apply as they do to the verb:
`reorder_up` and `reorder_down` move the session one place in the list
(`set-session-order`), `set_session_accent ACCENT` (`set-session-accent`),
`dispatch_pause` and `dispatch_resume` (`set-task-dispatch`),
`screenshot_window` of the focused pane (`screenshot`), and
`kill_session_next` and `kill_session_quit` (`kill-session`). With no TUI
attached, `kill_session_next` answers `next`, the session after the killed
one, for the client to show. With a TUI attached, the TUI runs them on what it
shows, except `set_session_accent` with an accent.

The actions left change only what one client shows, or the client's own
settings, so each client runs them itself:

| Actions | Why the client runs them | Verbs a client can use |
| --- | --- | --- |
| `last_session`, `switch_session_N`, `next_host`, `prev_host` | which session or machine this client shows | `list-sessions`, `list-hosts`, `attach` |
| `new_window_on_host`, `add_machine` | they ask which machine in a sheet | `new-window` with `host`, `list-hosts` |
| `selection_copy`, `selection_copy_markdown`, `selection_search`, `copy_selection`, `clear_selection`, `hints_all_panes`, `multi_copy_mode`, `paste_clipboard` | the selection and the clipboard are the client's | `capture-pane`, `search-panes`, `send-text` |
| `screenshot_screen` | it draws the client's whole screen | `screenshot` for one pane |
| `record_screen`, `record_mark` | a screen recording takes the frames of one client | `record-pane`, `mark-recording` for a pane's output |
| `tape_prefix_record`, `tape_prefix_stop`, `tape_prefix_review`, `stop_recording`, `toggle_tape_manager` | a tape records the keys of one client | `record-pane`, `stop-recording` for a pane's output |
| `set_accent` | a pane's own accent is held by the client | `set-session-accent`, `set-workspace-accent` |
| `theme_picker`, `look_picker`, `edit_theme`, `share_look`, `open_keybind_presets`, `use_simple_controls`, `use_keyboard_controls`, `toggle_shared_borders`, `toggle_focus_follows_mouse` | the client's look, keys and config file | `list-themes`, `get-option`, `set-option` |
| `open_mailbox`, `new_agent`, `prefix_new_task` | they open a view or a form | `read-agent-messages`, `start-agent`, `add-task` |
| `toggle_pip`, `toggle_multifocus_active`, `toggle_multifocus_all`, `clear_multifocus` | picture in picture and multifocus are views of one client | none |
| `debug_prefix_logs`, `debug_prefix_cache`, `debug_prefix_animations`, `debug_prefix_showkeys`, `toggle_logs`, `toggle_cache_stats`, `start_screensaver`, `command_line`, `all_windows`, `focus_rail_pane`, `prefix_cancel`, `rex_detach` | overlays, prompts and key states of one client | none |

The scrolling layout's columns (`workspace_scroll_columns`) travel as their own
op, MsgScrollColumns, one workspace's columns whole, for a client whose hello
sets `scroll_column_ops` and a daemon whose welcome does. Such a client's
pushes do not move the columns, and it takes the session's columns from every
state for each workspace that holds no change of its own not yet sent. A
client that predates the op sends the columns in its pushes, which the daemon
takes as before. While a TUI is attached, the `arrange` verb writes no pane
rectangles for a change in the scrolling layout: the TUI lays the strip out
from the columns and moves the panes there as for a change of its own. `kill_session` with no client attached runs as the
`kill-session` verb; with a TUI attached it is routed to it, whose close
dialog asks the person first.

The verbs a live renderer still has to own to stay in sync (`send-keys` with
no window, and the live apply half of `set-option`) route to the attached TUI
when one is present and act on daemon owned state otherwise. `send-keys` with
a window writes to that window's terminal either way. The routing is transparent to the
caller: it is still one request and one response.

A verb that genuinely cannot run without a renderer (tiling geometry, animation,
theming) fails with `needs_client`, whose hint names the `tuios attach` command
for that session. Everything else works headless.

### Who owns session state

The daemon owns session state. An attached client keeps its own copy and pushes
it back as it renders, but that push does not replace what the daemon holds.

Every state the daemon hands out carries a `version`, which counts the mutations
the daemon has made itself. A client echoes the version it last saw back as
`base_version` on the state it pushes. When the two match, the client has seen
everything the daemon did and its snapshot is applied as sent. When
`base_version` is behind, the client built its snapshot before a daemon side
mutation it has never seen, and the fields the daemon owns are restored on top of
it: which windows exist, their names, workspaces and minimized flags, the focused
window, and the current workspace. The client keeps the fields it owns, which are
the ones derived from its own viewport: pixel geometry, z order, the shell
reported title, pre restore geometry, and alt screen state. The daemon then sends
the merged state back to that client so it converges rather than pushing the same
stale view again.

The daemon does not wait to be asked. Every mutation it makes itself is pushed to
the attached clients as a state sync the moment it lands, so a change made by a
headless verb, a script, or another client shows up in a live TUI rather than
waiting for that client's next push to reveal the disagreement. Pushes are
ordered by `version`, and one overtaken by a newer state is dropped, so a client
is never handed a state older than one it has already applied.

Layout is split the same way, along the line between intent and pixels. The
daemon carries the layout intent: `layout_mode` (`bsp`, `master-stack` or
`scrolling`), the BSP tree per workspace, the split ratios, the master and stack ratios and splits, the
tiling scheme, and `num_workspaces`. It does not carry the pixel rectangles for
tiled windows, because those depend on the viewport of whichever client is
rendering, and two clients attached at different sizes must derive different
rectangles from the same topology. So intent persists across a detach and each
client re-tiles from it.

`layout_mode` and `num_workspaces` are both additive and both mean "unstated"
when absent: a client that receives a state without `layout_mode` leaves its own
layout alone rather than resetting to a default, and the daemon falls back to
nine workspaces when no client has told it otherwise. Before `layout_mode`
existed the BSP tree survived a reattach but the mode selecting between layouts
did not, so a scrolling session came back as a BSP one.

A `base_version` of `0` means a client that predates state versioning. It cannot
say what it saw, so its pushes are applied as sent, exactly as before. Input mode
is not part of session state at all: it is per viewer, so one client switching to
terminal mode no longer switches every other client with it.

`kill-session` destroys the session for every client, not just the caller. Each
attached client is told the session ended and exits with a non-zero status, so a
script that kills a session does not leave a user staring at a dead UI. The
`session-closed` event fires on the event stream at the same time.

## herdr compatibility

A second socket beside the daemon socket, `<daemon socket>.herdr`, answers
herdr's socket API, so tools built for herdr work with tuios. Each herdr
method runs the tuios verb that does the same work, with the same pane grants
and checks. [AGENT_STATE.md](AGENT_STATE.md#herdr-compatibility) has the
mapping, the method table and the event table.

## Verbs

This catalog documents the verbs that need prose.
[protocol-verbs.md](protocol-verbs.md) lists every verb, with its params,
its result fields and an example. A test writes that page from the verb
registry, so it always matches the code. `tuios list-verbs` prints the same
data from the running daemon.

### hello

Handshake: report the protocol range this daemon serves. Params: `client`,
`version`, `protocol`. Result type: `hello`. See the versioning section above.

### daemon-upgrade-check

Say what a live upgrade would do now, and change nothing. It takes no params. `live` is true when `daemon-upgrade` would start. When it is false, `reason` says why, and `blocked` names each pane on another machine that keeps it from starting, as `session: name (id) on host`. `close_exited` names the exited panes on another machine that an upgrade closes. `panes` counts the panes the daemon holds. `tuios daemon upgrade --check` is the CLI over this verb. A client asks it before it offers an upgrade, so the person sees the blocking panes first. A daemon that predates the verb answers `unknown_verb`. Refused over a link.

```json
{"id": 1, "result": {"type": "daemon_upgrade_check", "live": false, "reason": "1 pane runs on another machine, and a pane there cannot be handed over. Close it first: work: build (3f2a9c1e) on buildbox",
 "blocked": ["work: build (3f2a9c1e) on buildbox"], "close_exited": [], "panes": 4, "from": "v0.14.0", "handoff": 4}}
```

### daemon-upgrade

Upgrade the daemon live to another tuios binary. Every pane's process keeps running with the same pid, terminal and screen, and the daemon keeps its pid. `tuios daemon upgrade` is the CLI over this verb; see [CLI_REFERENCE.md](CLI_REFERENCE.md#tuios-daemon-upgrade).

Params:

- `binary` (required): the absolute path of the tuios binary to run the daemon as.

The daemon first runs `<binary> daemon handoff-accepts`, which prints the handoff manifest versions the binary reads, and refuses a binary that does not run or reads another version. It then stops every pane and writes down what each holds. The call answers once that is done:

```json
{"id": 1, "result": {"type": "daemon_upgrading", "pid": 8615, "instance": "5b0e9c1f2a7d4e83",
 "from": "v0.10.0", "to": "v0.10.1", "binary": "/usr/local/bin/tuios", "handoff": 3,
 "panes": 4, "manifest_bytes": 35123, "clients": 2, "preflight_ms": 41}}
```

`handoff` is the manifest version, and `clients` the attached TUI clients that will be dropped. After the answer, every TUI client is sent `MsgDaemonUpgrading` (the binary message after `MsgPluginApprovals`, payload `{Version}`, the build the daemon is becoming; a client that does not know it ignores it) and dropped; a client then dials again and attaches to its session on the new image, and a client whose wire protocol the new image does not serve is refused at its hello as on any connection, every other call still running or waiting ends with `daemon_upgrading`, a call that came after the daemon stopped taking requests ends with `upgrade_try_again` and did not run, and the daemon execs the binary. The socket stays open: a call made during the swap waits in its backlog and the new image answers it. Call `hello` until `instance` changes; its `upgrade` field says what the handoff measured, `fallback` is set when the new binary could not take the panes over and the binary that was running took them back, and `recovered` too when the new image died first and the handoff's keeper started that binary under a new pid. The keeper is a process the daemon starts before it pauses the panes, holding a copy of their descriptors until the new image is up.

Refused with `upgrade_refused`, and nothing changed, on Windows, in a daemon embedded in another program (`tuios-web`, the SSH server), in `tuios-server`, while a pane runs here for another machine or a window's process runs on another machine, and while a `fan verify` check or a popup with `capture_stdout` runs. A second call while an upgrade runs answers `busy`. Refused with `forbidden` over a link, on a restricted connection, and to a plugin, whatever its grants: the binary named runs as the daemon, which holds every pane's terminal and the key that signs every pane's token. A caller inside a pane of this daemon waits for the person instead. With no attached client that could answer, or the agent features off, it is refused at once and the binary is never run. Otherwise the file is pinned, and after the preflight, which must have run that same file, the daemon opens an ask with the answers `No` and `Yes`, whose attention item carries `upgrade` (`binary`, the full path, and `version`), and every attached client shows it as a dialog. Only `answer-ask` with a live attach nonce and `upgrade_dialog: true`, from outside every pane and not over a link, answers it: a client sends `upgrade_dialog` only from its dialog, and `gui-bridge` drops it. `Yes` goes on with the upgrade of that very file: one replaced or written to since, by its device, inode, size, modification time and, on Linux and macOS, change time, is refused; 60 seconds without an answer, or a dialog that closes with no answer, refuses with `upgrade_not_answered`. Anything else, no attached client that could answer, or the agent features off refuses with `forbidden`. The message says which and what to do next, and nothing changes. The call blocks while it waits.

### restrict-connection

Give up authority on this connection for as long as it is open. It is how a
caller that drives tuios for an agent, `tuios mcp` above all, makes the daemon
hold every later call on the connection to what the agent was granted, so a
prompt-injected agent cannot reach further through that caller than the grant.

Params:

- `scope`: `own` (the default) or `all`. Under `own` the connection reaches
  only the caller's own session, the sessions in its fan group (sessions a
  single `fan` started together, in the same repository) and the sessions a
  `fan` run from its session started. `all` leaves the sessions alone, for
  `read_only` by itself.
- `read_only`: refuse every verb that types into a pane, starts sessions,
  changes the task cards or changes the paste buffers: the rows marked
  `forbidden` under `read_only` in the table below. The caller may still
  read, report its own pane's state and meta, and leave mail.
- `pane_id`, `pane_token`: the caller's `$TUIOS_PANE_ID` and
  `$TUIOS_PANE_TOKEN`, for when the kernel cannot place the caller.

The caller's pane is found first from the kernel's record of the process that
connected (`SO_PEERCRED` on Linux, `LOCAL_PEERPID` on macOS), walked up to a
pane's shell or matched by its controlling terminal, the same way
`request-approval` places its caller. Only when that places the caller in no
pane is `pane_id` checked against `pane_token`, an HMAC of the window id under
a key the daemon picks at start and never writes down. A `pane_id` that
disagrees with the kernel's answer is refused with `forbidden`, and so is a
token that does not match. A caller placed in no pane gets an empty `window`
and no error; under `own` it then reaches no session at all. Over a link the
kernel's answer is the local proxy's, and tokens are never good there, so a
restricted link connection reaches nothing under `own`.

A connection that proves a pane also has only the grants of that pane, for as
long as it is open. A verb that the pane may not call is refused with
`forbidden`, also for a client that runs outside every pane.

A later call may narrow further (turn on `read_only`, or go from `all` to
`own`) and never widen: lifting `read_only`, going back to `all`, or naming
another pane is refused with `forbidden`, and the connection keeps the
restriction it had.

Result:

```json
{"result": {"type": "connection_restricted", "scope": "own", "read_only": true,
 "window": "7f3c...", "session": "work", "via": "pid", "sessions": ["work", "work-fan-retry"]}}
```

`via` is `pid`, `token`, or empty when no pane was found. `sessions` is
present under `own` and lists what the connection reaches now; sessions a
`fan` starts later join it.

What a restricted connection may call:

| Class | Verbs | Under `own` | Under `read_only` |
|---|---|---|---|
| open | `hello`, `list-verbs`, `unsubscribe`, `restrict-connection`, `artifact-list`, `list-keys`, `pane-grants`, `tml-get`, `tml-validate`, `check-hold`, `list-holds`, `trp-pin`, `rex-pane`, `request-access`, `restrict-to-grants` (refused once the connection is restricted) | allowed | allowed |
| across sessions | `list-sessions`, `list-clients`, `list-attention`, `list-slow-commands`, `list-conversations`, `list-worktrees`, `list-hosts`, `list-host-sessions`, `list-host-agents`, `list-rex`, `list-themes`, `list-glyphs`, `list-hooks`, `get-keep-awake`, `list-recordings`, `list-pipe-panes`, `list-routes`, `search-panes` | `forbidden` | allowed |
| read one session | `session-info`, `list-windows`, `get-window`, `list-workspaces`, `layout-tree`, `capture-pane`, `get-agent-state`, `list-agents`, `crew-map`, `wait-for`, `subscribe`, `peek-prompt`, `read-agent`, `read-agent-messages`, `explain-agent-screen`, `list-options`, `get-option`, `stash-list`, `stash-get`, `ssh-agent-path`, `display-env`, `agent-activity`, `agent-message-receipts`, `checkpoint-diff`, `command-history`, `time-marks`, `compare-fan`, `get-approval`, `get-note`, `get-task`, `get-task-attachment`, `get-task-dispatch`, `list-checkpoints`, `list-ports`, `list-queued`, `list-tasks`, `review-diff`, `ship-status`, `stream-pane`, `report-viewer`, `tml-list`, `list-programs`, `pane-history`, `pane-usage` | session in reach | allowed |
| own pane's record | `set-agent-state`, `set-agent-meta`, `set-agent-session`, `report-agent-activity`, `agent-hook-event`, `agent-statusline-event`, `report-program-status`, `report-result`, `agent-mail-notice`, `ask-human`, `askpass`, `prompt`, `mark-recording` | own pane only | allowed |
| mail and stash | `send-agent-message`, `stash-put`, `take-hold`, `release-hold`, `hold-thing` | session in reach, sent as the own pane | allowed |
| type into a pane | `send-text`, `send-keys`, `steer-agent`, `stop-turn`, `ask-agent`, `respond`, `run`, `cancel-queued`, `clear-history`, `queue-prompt`, `restore-checkpoint`, `review-note`, `send-review`, `set-note`, `ship-commit`, `ship-merge`, `ship-pr`, `ship-push`, `tml-close`, `tml-open`, `tml-patch`, `tml-replace` | session in reach | `forbidden` |
| start sessions | `fan`, `start-agent`, `agent-preset`, `agent-readiness`, `delegate`, `judge-fan`, `place-agent`, `run-task-verify`, `set-fan-verdict`, `verify-fan` | needs a pane; `start-agent` opens its pane in a session in reach | `forbidden` |
| read the paste buffers | `list-buffers`, `show-buffer` | `forbidden` | allowed |
| change the paste buffers | `set-buffer`, `delete-buffer` | `forbidden` | `forbidden` |
| paste a buffer | `paste-buffer` | `forbidden`: it reads the buffers | `forbidden` |
| task cards | `add-task`, `attach-task`, `block-task`, `claim-task`, `detach-task`, `finish-task`, `release-task`, `remove-task`, `set-task-dispatch`, `set-task-stage` | session in reach | `forbidden` |
| everything else | | `forbidden` | `forbidden` |

Under `own`:

- A verb that takes `session` and names none gets the caller's own session.
  `subscribe` with no session streams every session in reach, and each event
  is checked as it is written, so a session that joins the reach later is
  streamed from then on. Events that name no session, and events relayed
  from linked hosts, are not written.
- `all_sessions` on `list-agents`, `crew-map` and `list-tasks`, `any_session` on
  `wait-for` and `hosts` on `subscribe` are refused.
- `select` is refused on every verb but `list-agents`, where it reads only the
  caller's own session: a selector reaches every session.
- A `host` naming another machine, such as `send-agent-message`'s outbox
  delivery, is refused: no session on another machine is in reach.
- `set-agent-state`, `set-agent-meta`, `set-agent-session`,
  `report-agent-activity` and `report-program-status` with no `window` land on
  the caller's own pane, and naming another pane is refused.
- `send-agent-message` and `ask-agent` in the caller's own session get `from`
  set to the caller's pane, and a different `from` is refused.
  `read-agent-messages` may name only the caller's own inbox in `to`.

- `artifact-list` gives only what was shown in a session in reach.
- `get-task-dispatch` gives the boards of the sessions in reach, and the board
  of the project of the caller's folder without `verify`, `preset` and `note`.
- `set-task-dispatch` changes only the board of a session in reach. `project`,
  `resume`, `quiet` and `cap` are refused. `pause` is allowed.

This scopes what goes through a restricted connection. A process in a pane can
still open a connection of its own with the tuios CLI and not restrict it; a
harness's shell tool can do that. What the restriction bounds is the MCP
surface, which is what an agent reaches without writing a shell command, and
the one a harness can offer without a shell tool at all. Pane grants, below,
bound that connection too.

### pane-grants

Say what the caller may do through tuios. Every pane holds a set of grants,
and the daemon holds every JSON verb and every client protocol message from a
connection placed in a pane to them, before the handler runs and before
`restrict-connection` is applied. A connection placed in no pane (the
person's own CLI, the attached client, the hooks and dock components the
person configured) is held to nothing new.

| Grant | Allows |
|---|---|
| `read` | Read the pane's own session and the sessions of its fan group (the reach `restrict-connection` calls `own`): listings, captures, agent state, waits, the event stream, mail and stash reads |
| `write` | Type into the panes of its own session (`send-text`, `send-keys`, `ask-agent`, `run`) that hold nothing it does not, and leave mail and stashed files there |
| `fan` | What `write` allows, in the sessions of its fan group and the sessions it launched, and start agents with `fan` and `start-agent` |
| `respond` | Answer an on-screen prompt with `respond`, without the person's `human_nonce`, and type into a pane on `needs_input`. It reaches the panes of the pane's own session. With `fan` it also reaches the sessions of its fan group, and with `admin` every session |
| `files` | The transfer verbs, held to two rules. `transfer-start`: each end on this machine is inside the pane's folder (its session's worktree when tuios made it, else the folder the pane started in; a `cd` or an OSC 7 does not move it, and the home folder, a folder above it or a folder another user owns is never one. The folder is resolved through its links once, when it is recorded), and every file the copy reads or writes here goes through an os.Root at that folder, and each end on a host is under that host's home or is its receive folder (no `path`). The other transfer verbs see and act on only the copies the pane started. A pane without admin starts windows (new-window, new-session, popup, start-agent, a plugin pane) only inside its folder, and types only into panes whose files folder is inside its own |
| `task` | The task verbs that change a card (`add-task`, `claim-task`, `finish-task`, `set-task-stage`, `block-task`, `release-task`) in the pane's own session. A pane claims only for itself and changes only the card it holds. See [Task verbs](#task-verbs) |
| `admin` | Everything else, as every pane could before grants: every session, the listings across sessions, windows, layouts, options, `kill-session`, any task card and `remove-task`, and the client protocol (attach, and `run-command`, which sends a client protocol message). Implies `read`, `write`, `fan`, `files` and `task`, never `respond` |

Whatever it holds, a pane may call `hello`, `list-verbs`, `unsubscribe`,
`restrict-connection`, `pane-grants` and `resolve-pane`, and report about
itself: `set-agent-state`, `set-agent-meta`, `set-agent-session`,
`report-agent-activity`, `ask-human` and `request-approval`, on its own pane
only.

A pane holds the grants it was given: `new-window`, `start-agent` and `fan`
take `grants`, and `set-pane-grants` changes them later. A pane given none
holds the default of `[agents.permissions]` in config.toml: `admin` under
`mode = "open"`, which is the default mode, and the `grants` list under
`mode = "strict"` (default `read`, `write`, `fan`). A mode the daemon does not
know is read as strict, and an unknown grant name is dropped.

A pane can never hand out more than it holds. From a pane that does not hold
`admin`, a launch that names no `grants` gives the new pane the caller's own,
and a `grants` the caller does not hold is `forbidden`. `admin` cannot give
`respond`. A link or a pane run for another machine cannot give `respond`.

An agent that another agent started, with the grants that tuios gives it, may
also call `new-window` for a terminal in its own session. So may a pane that it
opened this way. The new pane holds the caller's own grants and folder limit,
never access that the person gave on request. `[agents] max_depth` counts it.
The pane opens at the cap too, but tuios starts no agent there.
This does not apply under `mode = "strict"`, or to grants that the person set.

tuios reads what the caller holds when the new pane starts, not when the call
arrives. A caller that lost a grant in between gives only what is left. When a pane
loses grants, the panes that it opened, the agents that report to it, and the
ones that they opened, lose them too. This also goes past a pane that closed:
what it opened holds no more than that pane held last. tuios keeps this over a
restart and a crash, as long as a saved session has a pane that it opened. A task card follows the
pane that added it in the same way. When the pane gets grants back, or the
default gets wider, the panes below it get no more than before.

When the person gives a pane more than the pane above it holds, it keeps
that. It then does not follow the panes above it.

Over a link, a pane gets no more than the link allows here, also with `grants`
in the call and under `mode = "open"`. `list` gives `read`. `write` gives
`write` and `task`. `mail`, `open` and `files` give `mail`, `fan` and
`files`. All five together give `admin`. A pane that an agent on the other
machine starts gets no more than an agent here gives its own child.
When the person allows a link less, or pairs its machine again, each pane that
was opened over that link is cut to the new policy at once. A pane that the
person gave more loses only what the link lost. It keeps the grants that did not
come from the link. The answer of the command and the log name the panes that
lost grants. If the person allows the link more later, those panes get nothing
back. `set-pane-grants` gives a pane more.

When `[hosts]` becomes empty in config.toml, each link loses at once what the
default policy does not give. When the file does not load, the links keep their
policies and no pane loses grants.

From a pane without `admin`, `start-agent`, `new-worktree` and `fan` take
only a repository in the folder of that pane, or the repository of its
session's tuios worktree. A `.git` that is a link counts where the real repository is.

A pane cannot gain grants by typing either. What is typed into a pane runs
with that pane's grants, so a pane without `admin` that calls `send-text`,
`send-keys`, `run` or `ask-agent` on any pane but its own is also held to the
target pane:

- The target must hold nothing the caller does not, counting what `admin`
  implies. Otherwise the call is `forbidden`, and the message names what the
  target holds.
- A target on `needs_input` is `forbidden` unless the caller holds `respond`,
  since keys typed there answer its prompt. `ask-agent` without
  `allow_blocked` answers `agent_blocked` first, as before.
- A call that names no window is pinned to the pane focused when it is
  checked, and both checks run again right before anything is written.
- `send-keys` from such a pane is written to the target's terminal, never
  routed through an attached client, where the prefix key drives the window
  manager.

`respond` is not held to the first rule: the `respond` grant is the person's
consent to answer prompts on the panes in the pane's reach.

A pane that holds `admin` is held to the second rule for `send-text`,
`send-keys`, `run`, `ask-agent` and client protocol input: into another pane
on `needs_input` it is `forbidden` unless it also holds `respond`. A pane
without `respond`, `admin` included, never types through the attached client:
`send-keys` with no window goes to the focused pane's terminal, `PREFIX` is
refused, and `run-command` may not press keys or type.

How a connection is placed in a pane, strongest first:

1. The kernel's record of the peer's pid (`SO_PEERCRED`, `LOCAL_PEERPID`),
   walked up to a pane's shell or matched by its controlling terminal, as
   `request-approval` does. A process does not change panes, so the answer is
   kept for the connection once it names one.
   A pane that is still being created counts too. Every local pane is entered
   in the grant table before its process starts, so a process never runs
   before its grants hold.
2. For a process that the kernel places in no pane, and where the daemon
   cannot read the peer's pid (Windows, the BSDs), the pane id and token the
   connection presents with `pane-grants`. The `tuios` CLI does this on every
   connection it opens from a pane there, and on Linux and macOS when it does
   not run on the terminal of the pane, as in tmux. It first calls
   `pane-grants` with `prove_pane` and sends the token only when `proof`
   matches it. On Linux and macOS the daemon also reads the id and the token from
   the environment of the process that connects. The token is the
   `restrict-connection` token: an HMAC of the window id under a key picked at
   daemon start, so it names one pane and cannot be made for another. The saved
   session holds hashes of the last eight tokens of each pane, and no token.

The daemon places a connection when it accepts it, and pins the process with
its start time. A connection holds nothing, also not `read`, when its process
has exited, when its pid now names another process or cannot be read, and when
its pane is closed. This is the same under `open` and `strict`. A process that
the daemon starts outside every pane shell, such as git or what ssh runs, holds
nothing too. A hook, a herdr plugin and a line of `exec` hold the default in no
session.

`TUIOS_PANE_ID` in the environment is a hint, because any process can set it.
It places a process in no pane. `TUIOS_WINDOW_ID` is the same. A process that
names an open pane and has no valid token of it holds nothing. A token from
before a daemon restart stays valid when the restart brings the pane back. When
the variables point to no open pane, they say nothing, and the process counts as
one outside every pane.

A connection speaks for one pane for as long as it is open. A token of
another pane on it is `forbidden`.

A connection on a link socket whose process runs inside a pane of this
daemon, or was started by the daemon, is refused with `forbidden` for every
verb and message: those sockets are for the link proxy, which sshd starts.

A connection over a link is held to that link's policy instead (see
[What a linked machine may do here](#what-a-linked-machine-may-do-here)), and
a report from a pane run for another machine is held on the machine that owns
the pane. A call such a process makes to this machine's daemon directly holds
this machine's default and reaches no session here, so under `strict` it may
call only the verbs every pane may.

Params:

- `prove_pane`: ask for `proof` that this daemon gave the token of the pane
  with this id. It is the SHA-256, in hex, of `tuios-pane-proof`, a zero byte
  and the token. It is absent when no such pane is open.
- `proof_start`: with `prove_pane`, the first 16 or more characters of the
  proof that the caller expects. The daemon answers with that proof when it
  belongs to a token of the pane, also one from before a daemon restart. Else
  the answer has no proof. Without `proof_start`, the proof is that of the
  token the pane has now.
- `pane_id`, `pane_token`: the caller's `$TUIOS_PANE_ID` and
  `$TUIOS_PANE_TOKEN`. Used only where the kernel places the caller in no
  pane; a `pane_id` that disagrees with the kernel is `forbidden`, and so is a
  token that does not match. A connection placed by token stays in that pane
  for as long as it is open, and a second pane's token is `forbidden`.

Result, from a pane:

```json
{"result": {"type": "pane_grants", "pane": true, "window": "7f3c...", "session": "work",
 "via": "pid", "grants": ["read", "write", "fan"], "explicit": false,
 "mode": "strict", "default_grants": ["read", "write", "fan"]}}
```

From outside every pane, `pane` is false and only `mode` and
`default_grants` are set. `via` is `pid`, `env` or `token`. `explicit` is true
for a pane given grants of its own.

A refusal:

```json
{"error": {"code": "forbidden",
 "message": "send-text is refused for this pane: writing into the pane's own session needs the write grant",
 "hint": {"verb": "request-access", "command": "tuios request-access write --reason '<why you need it>'",
  "detail": "Pane 7f3c1a2b holds read, the grants it got at its start. Nothing was done. To ask the person for it, run tuios request-access write --reason '<why you need it>'. They see your reason and answer in tuios. Do not try another verb or another process to do the same thing. The person can also run tuios set-pane-grants -w 7f3c1a2b --grants <names> in a terminal outside tuios."}}}
```

The daemon log records every refusal. For a pane without `admin`, a verb that
takes `session` and names none gets the pane's own session, and a subscription
carries only the sessions the pane may read, as they stood at its subscribe.

This scopes accidents and prompt-injected agents that use tuios the ordinary
way, not a determined local attacker: a process that leaves its pane on
purpose (a double fork with a cleaned environment, a service manager) is not
placed in it, and is then treated as the person, as the human checks are. See
[AGENT_STATE.md](AGENT_STATE.md#what-a-pane-may-do).

### set-pane-grants

Give a pane grants, or with `reset` the default of `[agents.permissions]`.

Params: `session` and `window` (omit either from a pane for its own; from
outside every pane `session` defaults to the most recently active one),
`grants` (names, or `["none"]`), `reset`. Pass `grants` or `reset`, not both.

From outside every pane anything may be given. From a pane, the target must be
its own pane unless it holds `admin`, and what it gives, or the default for
`reset`, must be something it holds, so a pane can narrow itself and never
widen itself. Refused over a link and for a window on another machine. The
change applies to the pane's next call; `TUIOS_PANE_GRANTS` in the running
process is not rewritten. The grants are saved with the window and hold again
after a restore.

A limit is on the disk before the result comes, for this pane and for each pane
below it. When tuios cannot save it, the result carries `warning`. It names the
sessions that are saved and the ones that are not.

Result:

```json
{"result": {"type": "pane_grants_set", "session": "work", "window": "7f3c...",
 "grants": ["read"], "explicit": true, "previous": ["read", "write", "fan"], "previous_explicit": false}}
```

### set-lead-answers

Let a lead pane answer prompts of the agents it started itself. See
[A lead that answers for its agents](AGENT_STATE.md#a-lead-that-answers-for-its-agents).

Params: `session`, `window`, `allow` (`startup`, `tools` or both, or
`["none"]`), `add` (add to what the pane may answer, instead of replacing it),
`human_nonce`. With `session` and no `window`, it applies to each pane that is
in the session now and that no agent started.

Only the person calls it: a process outside every pane, or a client attached now
that passes its nonce. A pane is refused with `forbidden`, whatever grants it
holds. The setting is saved with the window and holds again after a restore. A
child does not inherit it.

Result:

```json
{"result": {"type": "lead_answers_set", "session": "work", "panes": [
  {"window": "7f3c...", "name": "lead", "allow": ["startup"], "previous": []}]}}
```

### let-lead-answer

Let the agent that started a pane answer the prompt that the pane shows now, and
no other. See [A lead that answers for its agents](AGENT_STATE.md#a-lead-that-answers-for-its-agents).

Params: `session`, `window` (the pane that waits), `prompt_id` (the id that
`peek-prompt` gave for the prompt the person saw), `human_nonce`.

Only the person calls it, by the rules of [set-lead-answers](#set-lead-answers).
`prompt_changed` means that the pane shows another prompt now, and nothing is
handed over. `peek-prompt` names the agent in `lead` when there is one to hand
the prompt to.

Result:

```json
{"result": {"type": "lead_answer_let", "session": "work", "window": "a1b2c3d4...",
 "lead": "7f3c...", "lead_name": "lead", "prompt_id": "75f8b9fadb5b5dfc"}}
```

### request-access

Ask the person for access that the caller lacks. See
[An agent asks you for access](AGENT_STATE.md#an-agent-asks-you-for-access).

Params: `access`, `reason` (one line of printable text, at most 160 bytes),
`wait` (default true), `timeout` (milliseconds, default 2 minutes),
`human_nonce`, `instance`.

From a pane, `access` is a grant other than `admin`, or `startup` or `tools` of
[set-lead-answers](#set-lead-answers), and `reason` is required. A pane that an
agent started asks for no more than that agent holds. Over a link, `access` is a
link capability, and the call needs the nonce of the person's client on the
machine that asks. That call does not wait. A process outside every pane is
refused.

Over a link, `instance` is the id that the asking daemon gives in its own
`hello`. When exactly one link of this machine reaches a daemon with that id, and
the config has another name for it, the question says so. The id is a claim. It
changes the words of the question and gives no access.

Over a link, a request for `respond` also returns `question_id`. See
[access-question](#access-question).

A pane has one open request for each access, and at most three in all. A fourth
is `rate_limited`. One link connection has at most three, machines without a
checked key have 8 in all, and all machines have 16. After a No, `status` is `refused` at once, and the person
sees nothing. A machine with no checked key has a request for each connection. A
machine with a checked key has one request, also after it connects again.

Result, where `status` is `open`, `allowed` or `refused`:

```json
{"result": {"type": "access_request", "access": "write", "status": "open",
 "request_id": "8cb1056fa8d7955f", "note": "The request waits for the person, and stays open. Go on with other work. The answer also comes as a message."}}
```

### access-question

Show the request for access that a pressed answer on another machine just made.
Params: `id`, the `question_id` of [request-access](#request-access), and
`here`, the name of this machine to show in the question.

The other machine runs `tuios access answer` on this machine over ssh, and that
command calls this verb. The id works one time, for two minutes. A new request
replaces it. A wrong, used or old id is `invalid_params`, and no call lists the
ids. A pane and a link are refused with `forbidden`. The verb gives no access:
the person answers with `answer-ask` and the nonce of
[attach-presence](protocol-verbs.md#attach-presence).

An agent that can use ssh to this machine can give itself this access. It needs
no terminal for that.

Result:

```json
{"result": {"type": "access_question", "request_id": "8cb1056fa8d7955f",
 "question": "Let laptop answer agents here?", "here": "alpha",
 "item": {"summary": "Let laptop answer agents on alpha?", "options": ["No", "Yes"],
  "access": {"kind": "machine", "access": "respond", "machine": "laptop", "listed": "macbook",
   "wants": "answer agents on alpha", "meaning": ["You, and the agents on laptop, can then do this on alpha:", "..."],
   "name_warnings": ["Each machine that calls itself laptop gets this."],
   "warning": "Say Yes only if you just pressed an answer on that machine."}}}}
```

### list-access

List what the person allowed and refused, and what waits for an answer. Params:
`session`, `human_nonce`. Only the person calls it: a process outside every pane,
or a client attached now that passes its nonce.

Result:

```json
{"result": {"type": "access_list", "entries": [
  {"id": "8cb1056fa8d7955f", "state": "allowed", "kind": "pane", "access": "write",
   "who": "codex in pane 7f3c1a2b", "name": "web", "what": "type in other panes", "scope": "always",
   "since": 1766400000000000000, "session": "work", "window": "7f3c..."}]}}
```

`kind` is `pane`, `lead` or `machine`. `scope` is `once`, `agent` or `always`.
`with_key` is true for a machine that has the access only with its paired key,
and for a request or a No that is only for that key.
Yes to a machine with a checked key gives that kind. See
[`allow_with_key`](CONFIGURATION.md#the-hosts-table).

### remove-access

Remove one entry of [list-access](#list-access). Params: `id`, `session`,
`human_nonce`. An allowed access ends at once. A refused one can be asked for
again. The callers are those of `list-access`, without a caller over a link. The
result is `access_removed`, with the entry in `removed` and the rest in
`entries`.

### trusted-repos

List, add or remove the repositories whose work folders start trusted in an
agent that tuios starts. See
[Trusted repositories](AGENT_STATE.md#trusted-repositories).

Params: `action` (`list`, which is the default, `add` or `remove`), `repo` (an
absolute path in the repository), `session`, `window`, `human_nonce`. `add`
takes a `window` in place of `repo`: the repository is then the one its agent
runs in, and the trust prompt on its screen is answered too. With both, the call
is refused when they name different repositories.

Only the person calls it: a process outside every pane, or a client attached now
that passes its nonce. A pane is refused with `forbidden`, whatever grants it
holds. A caller over a link cannot add or remove.

Result, with `answered` only for a call with a `window`:

```json
{"result": {"type": "trusted_repos", "repo": "/home/me/src/app", "answered": true,
 "repos": [{"path": "/home/me/src/app", "added_at": 1766400000000000000}]}}
```

### list-verbs

List every verb with its parameter schema and examples, plus the protocol range,
the error-code catalog, and the envelope shapes. Params: `verb` (optional, to
describe just one).

Request:

```json
{"verb": "list-verbs"}
```

Result type: `verb_list`. See the introspection section above.

### list-sessions

List all sessions the daemon holds. No params.

Request:

```json
{"verb": "list-sessions"}
```

Response:

```json
{"result": {"type": "session_list", "sessions": [
  {"name": "work", "id": "5f...", "window_count": 3, "attached": true, "width": 120, "height": 40}
]}}
```

A session filed under a space also carries `space`. See [set-session-space](#set-session-space).

A window with `agent_state` set to `done` carries `done_seen: true` when a
viewer has seen the turn that `completion_seq` identifies. A new turn or
an explicit mark as unread clears `done_seen`. Older daemons omit the field.
Treat a missing mark as unread.

A window that rests after a turn carries `finished_unread: true` until a viewer
sees that turn, also when its `agent_state` is `idle`. `list-host-sessions`
shows such a pane as `done`. Older daemons omit the field.

`list-host-sessions` includes the same mark on each agent and on the
session for its most urgent pane. A working pane takes priority over a
finished turn that a viewer has seen. An unread turn takes priority over
a working pane.

### list-clients

List every connection to the daemon. No params. Each row carries the daemon's
client id, the peer pid recorded by the kernel, and the current session name.
The session is empty while the connection is detached. The pid is zero on
Windows and the BSDs. For SSH and web clients it names the local server process,
not the remote SSH process or browser.

Request:

```json
{"verb": "list-clients"}
```

Response:

```json
{"result": {"type": "client_list", "clients": [
  {"client_id": "client-1790941960197517900", "pid": 4242, "session": "work"}
]}}
```

`client-session-changed` carries the session a client entered or left and sets
`attached` to `true` or `false`. A session rename sends one with the new name
and `attached: true` for each client in the session.

### switch-session

Switch an attached client to a different session, in place, as the session
switcher does.

Params: `name` (required), `host`, `create`, `cwd`, `session`, `client`,
`window`.

- `name` is the session to show. `host` is a machine from the client's
  `[hosts]` table. Omit it for this daemon. `local` is the machine that the
  client runs on. For a client on this machine, that is this daemon.
- `create` makes the session when it is missing. On this daemon it is made as
  `new-session` makes one, with `cwd` as its directory. On a host, the client
  makes it there and opens its first window. `cwd` needs `create`.
- `window` is a pane of the session to go to, by ID or name. It does not go
  with `create`.
- The client to switch is the one `client` names, else the one that shows
  `session`, else the one that shows the caller's session when the caller
  runs in a pane, else the only TUI client attached. With more than one
  attached and nothing to choose by, the call fails with `invalid_params`.

Request:

```json
{"verb": "switch-session", "params": {"name": "api", "create": true, "cwd": "/src/api", "session": "work"}}
```

Response:

```json
{"result": {"type": "session_switched", "session": "api", "client_id": "client-1790941960197517900", "created": true}}
```

On this daemon the answer comes when the client shows the session. A missing
session without `create` fails with `session_not_found`. No client to switch
fails with `needs_client`. `already: true` says the client showed the session
already. A pane needs the `admin` grant. Over a link the verb needs `write`.

A client that shows a session of this daemon through a host link does not
switch by itself. It asks the person, and the answer comes at once with
`type: switch_asked` and `asked: true`. The client finds `host` in its own
`[hosts]` table. It does not tell this daemon if the session exists or what
the person answered. A client that only watches refuses the question.

### detach-client

Detach attached clients from their sessions, as tmux `detach-client` does.
The sessions continue to run.

Params: `client`, `session`, `all_other`.

- `client` names one client from `list-clients`. `session` names a session,
  and every client of it detaches. Give one of the two, or neither.
- With neither, the verb acts on the client used last in the caller's
  pane's session, else in the only session with a client.
- `all_other` keeps the named client, or the client used last, and detaches
  every other client of its session.

Each detached client gets `MsgSessionEnded` with `detached` set and a
`reason`, and exits with status 0. An attach with `detach_others` set
(`tuios attach -d`), or any attach while `[daemon] single_client` is on,
detaches the other clients of the session in the same way.

Request:

```json
{"verb": "detach-client", "params": {"session": "work", "all_other": true}}
```

Response:

```json
{"result": {"type": "clients_detached", "detached": ["client-1790941960197517900"]}}
```

An unknown `client` fails with `invalid_params`. A pane needs the `admin`
grant. Over a link the verb needs `write`.

### ssh-agent-path

Report the ssh agent link of a session. With `[daemon] ssh_agent = "follow"`,
the link points at the agent socket of the client that attached to the
session or used it last, and new panes get `SSH_AUTH_SOCK` set to it.

Params: `session` (required).

The client sends its socket as `ssh_auth_sock` in its hello. Only `tuios
attach` and `tuios new` send it. The daemon follows it only for a client that
may act as the person. The path is resolved once with its symbolic links,
and the result must be a Unix socket that the user owns. Every folder above it
must be owned by the user or by root, and no other user may write to it unless
it is sticky. The link points at the resolved path. When the client leaves,
the link moves to the client before it. With none left, it points at the
daemon's own `SSH_AUTH_SOCK` when that passes the same checks, or is removed.
The daemon removes its links at start, at stop and when the option is off.

Request:

```json
{"verb": "ssh-agent-path", "params": {"session": "work"}}
```

Response:

```json
{"result": {"type": "ssh_agent_path", "session": "work", "path": "/run/user/1000/tuios/agent-3f2a9c1d.sock", "follow": true, "target": "/tmp/ssh-XXXXabc/agent.4242"}}
```

`target` is absent when there is no link. The verb reads one session: a pane
needs `read` and the session in reach. Over a link it needs `list`.

The hub side: `open-host-connection` takes `ssh_auth_sock`, the caller's
socket, because the caller's hello goes to the host and not to this daemon.
While `ssh_agent` is `"follow"`, this daemon keeps one link for each host
whose link forwards the agent, `agent-link-<host>-<hash>.sock`. It points at the
socket of the client that opened a connection to that host, or sent input
through one, last. Input is the keys, pastes and mouse events a client sends. A state push or a pane resize that a client sends on its own is not input. Input counts at most once a second. The link ssh to such a
host starts with `SSH_AUTH_SOCK` naming that host's link. The link ssh to any
other host starts with the daemon's environment, unchanged. A daemon too old to know `ssh_auth_sock` refuses it with
`invalid_params`, and the client asks again without it.

### display-env

Report the display a new pane of a session gets now. With `[daemon] display =
"follow"`, the default, a daemon with no `WAYLAND_DISPLAY` or `DISPLAY` of its
own gives new panes the display of the local client that attached to the
session or used it last.

Params: `session` (required).

The client sends `display` in its hello: `wayland_display`,
`xdg_runtime_dir`, `display` and `xauthority`, each as the client has it.
Only `tuios attach` and `tuios new` send it, and never through a host. A
daemon that predates the field ignores it. The daemon follows a client only
when the client is on its own socket, not over a link, has the daemon's uid
by peer credentials, and may act as the person. A `wayland_display` name is
looked up in the client's `xdg_runtime_dir`, then the daemon's, then
`/run/user/<uid>`. The resolved path must be a Unix socket the user owns,
with every folder above it owned by the user or root and not writable by
another user unless sticky. `display` must be `:N` or `:N.S`, with a socket
in `/tmp/.X11-unix` owned by the user or root. `xauthority` must be a file the
user owns. The session's link, `wayland-<session id>.sock` beside the daemon
socket, points at the newest client's Wayland socket. When the client leaves,
the session uses the client before it, and with none left the link is
removed.

Request:

```json
{"verb": "display-env", "params": {"session": "work"}}
```

Response:

```json
{"result": {"type": "display_env", "session": "work", "follow": true, "own": false, "link": "/tmp/tuios-1000/wayland-3f2a9c1d.sock", "target": "/run/user/1000/wayland-1", "env": {"WAYLAND_DISPLAY": "/tmp/tuios-1000/wayland-3f2a9c1d.sock", "DISPLAY": ":1"}}}
```

`target` is absent when there is no link, and `env` is empty when the session
has no display to give. The verb reads one session: a pane needs `read` and
the session in reach. Over a link it needs `list`.

### get-keep-awake

Report whether the daemon holds the machine awake. `[daemon] keep_awake` is
`off` (the default), `on`, which holds the machine awake while the daemon
runs, or `agents`, which holds it while an agent pane of this machine has
the state `working`. A pane whose program runs on another machine
(`host` set) does not count, and with the agent features off no pane works.

Params: none.

Request:

```json
{"verb": "get-keep-awake"}
```

Response:

```json
{"result": {"type": "keep_awake", "mode": "agents", "held": true, "working": 2, "method": "systemd-inhibit"}}
```

`method` is how the daemon holds the machine: `systemd-inhibit` (an inhibitor
lock on idle and sleep) on Linux, `caffeinate` on macOS,
`SetThreadExecutionState` on Windows, and `none` elsewhere. `error` says why
the machine could not be held awake, when it could not: for example, logind
refused the lock. The daemon does not try again until the mode changes.
`working` counts the working agent panes in every mode. The verb reads no
session and is allowed under `read_only`. Over a link it needs `list`.

### take-hold, release-hold, check-hold and list-holds

A hold is a named lock that the daemon keeps for all of its sessions. Use it
for shared machine state: a quiet window for timing runs, a shared tool that
must not restart, or a pull request that a landing train owns. A build script
calls `check-hold` first and stops when it fails. A pane that must wait calls
`wait-for` with `hold-released`. The wait uses the `hold-changed` event, so
nothing polls.

A hold ends in three ways: its holder releases it, its `ttl` ends, or the
holder pane closes. A caller in no pane has no pane that closes, so it must
pass `ttl`. Every caller in no pane on this machine counts as one holder: a
hold taken from one shell is released from another. A live upgrade, a restart
and a crash of the daemon keep the holds.

Params of `take-hold`: `name` (required: 1 to 64 letters, digits and
`. _ : -`), `reason` (required, at most 200 characters), `ttl`
(milliseconds, at most 7 days). A take of a hold the caller has renews it with
the new reason and ttl. A take of another holder's hold fails with `held`.

```json
{"verb": "take-hold", "params": {"name": "quiet-window", "reason": "timing gates run", "ttl": 14400000}}
```

```json
{"result": {"type": "hold", "renewed": false, "hold": {"name": "quiet-window", "reason": "timing gates run", "holder": "4ebed147-...", "holder_name": "lead", "holder_session": "session-0", "holder_pid": 4242, "label": "pane lead (4ebed147) in session session-0", "taken_at": 1764200000000000000, "expires_at": 1764214400000000000}}}
```

`release-hold` takes `name` and `force`. A name no one holds answers with
`released` false. Another holder's hold needs `force` and the admin grant. A
caller in no pane has admin, unless its connection is restricted.

`check-hold` takes `name`. A free name answers with `held` false. A held
name fails with `held`, and the message names the holder, the reason, the age
and the time left on the ttl.

`list-holds` takes nothing and answers with `holds`, oldest first.
`list-agents` gives the same rows in `holds` when there are any.

A pane needs the grant that `send-agent-message` needs to take or release a
hold. `check-hold` and `list-holds` read no session, so every pane may call
them. Over a link, `take-hold` and `release-hold` need `mail`, and
`check-hold` and `list-holds` need `list`.

### hold-thing

This verb holds one real thing on this machine while a command changes it.
`tuios hold run` calls it. A thing is `checkout:PATH`, `file:PATH` or
`phone:SERIAL`. The daemon resolves links in a path, and a path in a checkout
names the checkout. Two things overlap when one path is inside the other.

A hold on a thing ends when its `ttl` passes and the holder did not call. It
also ends when the holder releases it, or when the holder pane closes. The
time that this machine sleeps does not count.

To take a hold, send `id` (8 to 64 characters that the caller chooses at
random), `things` (1 to 8) and `reason`. The `ttl` is 10 seconds to 5
minutes, in milliseconds, and 2 minutes by default. The caller gets all of the
things or none. When a thing is held, the call fails with `held`. With `wait`
true, the caller waits in line.

```json
{"verb": "hold-thing", "params": {"id": "J7KQ2M4X", "things": ["checkout:~/dev/app"], "reason": "rebase on main", "wait": true}}
```

```json
{"result": {"type": "thing_hold", "hold": {"name": "checkout:/home/me/dev/app", "reason": "rebase on main", "label": "worker in session api", "number": 1767139200000}}}
```

With `number` in the answer, the caller has the hold. With `waits_for`, the
caller is in line. Send the same request again to keep the place. That call
answers after 20 seconds at most, or when the line changes. When an answer is
lost, or has neither of the two, send the same request again. The daemon never
gives a second hold for one `id`. Each hold has a higher `number` than the
holds before it.

To renew the hold, send `id` and `number`. To release it, add `release`.
`id` and `release` without `number` also leave the line. A hold that ended
answers `stale_hold`.

`exec` takes the `id` as `hold` too. The daemon renews the hold while the
command runs, so the hold does not end when the caller goes silent.

`file-commit`, `open-file-stream` and `transfer-start` take the `id` as
`hold`. While a thing is held, a file goes into it only with that `id`. The
daemon does not stop an editor or git from writing to a held thing.

`file-remove`, `file-rename`, `file-trash` and `file-untrash` take `hold` too.
A move checks its source and its target. When two different holds have them,
the daemon refuses the move with `held` and names both holders. A move with
`transfer-start` checks both ends before it copies. When `src` and `dst` are
on different machines, send the hold on `src` as `src_hold`.

`list-holds` gives the holds on things too, with `number` or `waits_for`. The
`hold-changed` event has the action `waiting` when a caller joins the line.
The verb needs the same grants as `take-hold`. After a restart, each hold gets
its full ttl again.

### set-keep-awake

Set `[daemon] keep_awake` and apply it at once. The daemon also writes the
key to config.toml, so the settings page, the file and every client show one
value. A client that offers a keep awake switch, such as the desktop app,
calls this verb and listens for the `keep-awake` event.

Params: `mode` (required): `off`, `on` or `agents`.

Request:

```json
{"verb": "set-keep-awake", "params": {"mode": "agents"}}
```

Response:

```json
{"result": {"type": "keep_awake", "mode": "agents", "held": false, "working": 0, "method": "systemd-inhibit", "saved": true}}
```

The response says the hold after the change. `saved` is false, with
`save_error`, when config.toml could not be written. The mode then applies
until the daemon stops. The verb is refused on a restricted connection. Over
a link it needs `write`.

### session-info

Report details about one session.

Params: `session` (optional).

Request:

```json
{"verb": "session-info", "params": {"session": "work"}}
```

Response:

```json
{"result": {
  "type": "session_info",
  "session_name": "work",
  "session_id": "5f...",
  "current_workspace": 1,
  "num_workspaces": 9,
  "window_count": 3,
  "tiling_mode": "tiling",
  "layout_mode": "bsp",
  "width": 120,
  "height": 40,
  "tui_attached": true,
  "host_focus": "focused",
  "window_size": "latest",
  "session_width": 120,
  "session_height": 40
}}
```

`window_size` is the size policy in use for the session: `smallest`,
`largest` or `latest` (see [SESSIONS.md](SESSIONS.md#session-size-with-more-than-one-client)).
It is `smallest` while a client from before the option is attached, whatever
the session is set to. `session_width` and `session_height` are the size the
daemon gave the session under that policy. `width` and `height` are the size
the last client sent with its state. A daemon that predates the option omits
all three.

`host_focus` is whether the person can be looking at the session. Each TUI
client asks its terminal for focus events (DECSET 1004) and reports every
change to the daemon. It is `focused` when any attached client's terminal has
focus, `unfocused` when every attached client's terminal reported losing it,
and `unknown` when no client is attached or a terminal never reports focus. A
daemon that predates the field omits it.

`tiling_mode` says only whether tiling is on (`tiling` or `floating`) and keeps
doing so, because callers already dispatch on those two values. `layout_mode`
says which tiling layout is in use (`bsp`, `master-stack`, `scrolling`, or
`unknown` when no client has reported one yet).

### list-windows

List the windows in a session.

Params: `session` (optional).

Request:

```json
{"verb": "list-windows", "params": {"session": "work"}}
```

Response:

```json
{"result": {
  "type": "window_list",
  "total": 2,
  "focused_index": 0,
  "focused_window_id": "7e02...",
  "current_workspace": 1,
  "workspace_windows": [2, 0, 0, 0, 0, 0, 0, 0, 0],
  "windows": [
    {"window_id": "7e02...", "index": 0, "title": "zsh", "display_name": "editor",
     "workspace": 1, "focused": true, "minimized": false, "x": 0, "y": 0,
     "width": 80, "height": 24, "pty_id": "4bff..."}
  ]
}}
```

A window that runs a program other than its shell has `foreground_cmd`, the
program's name. It is omitted at a shell prompt. A window with an agent in it
has `agent_harness`, the harness id (`claude-code`), which names the agent
even when `foreground_cmd` names a wrapper that started it, such as a sandbox.

A window whose process runs on another machine also has `host`. While the link
to it is lost and the pane is being reattached, it has `host_link:
"reconnecting"` and `host_link_until`, the unix time the far machine stops
keeping the process (see [A pane that outlives its link](#a-pane-that-outlives-its-link)).

A window with a pane on this daemon also has `history_rows` and `revision`,
the numbers [capture-pane](#capture-pane) reports. A reader can compare
`revision` with the one it last captured and skip the panes that did not
change.

A window whose process runs on this machine also has `pid`, the process the
pane started, and `tty`, the path of its terminal device. A zoomed window has
`zoomed: true`. A floating window has `floating: true`. It sits over the tiled
windows at its own rectangle.

A window whose process exited has `exited: true` and `exit_code`. It also has
`signal` when a signal ended the process. A window opened with `keep_open` has
`keep_open: true`, before and after the exit. A client that was not attached
when the process exited reads these fields to decide what to do with the
window: close it, or keep it open with its exit status.

A window that a process in another pane opened has `started_by`, that pane
as `{"session", "window"}`. See
[Which pane started a pane](#which-pane-started-a-pane).

With `foreground: true`, each window also has `foreground_state`, which says
what holds the pane's terminal:

- `shell`: the pane's own shell does, and it runs nothing in its process
  group. That is a pane at its prompt. A job the shell runs in the background
  has a group of its own and is not counted.
- `program`: another process group does, the shell runs a process in its own
  group (a script's commands), or the process the pane started is not a shell.
- `unknown`: the kernel did not say. The pane's process is on another machine
  or has exited, or the platform does not tell which group holds a terminal.
  It is not an idle pane.

The state is read from the kernel for the call. It needs no attached client
and no shell integration, and it is never a value left from an earlier read,
as an empty `foreground_cmd` can be. The read costs a few process reads a
pane, so it is made only when asked for.

`foreground_process_group_id` and `foreground_processes` come with it: the
leader of that group and the members behind it, each with `pid` and `name`.
A caller that may type into the pane (the person, the pane itself, a pane
that holds `write` on the pane's session, or `admin`) also gets each
process's `argv`, `argv0`, `cmdline` and `cwd`. A pane with `read` only does
not, because arguments can carry secrets that never show on the screen. The
herdr API's `pane.process_info` gives the same processes under the same rule.

### get-window

Describe one window, as the client protocol's `GetWindow` command does. With
a client attached the client answers, with its cursor and process fields;
with none, the daemon answers with the window's `list-windows` entry. The
window is resolved by the daemon either way, so a target that matches nothing
is `window_not_found`. A client that does not answer in time is not waited on
twice: the daemon's entry follows.

Either answer has `foreground_state`, `foreground_process_group_id` and
`foreground_processes`, as [list-windows](#list-windows) gives them with
`foreground: true`. The daemon reads them, so they are the same with a client
attached and with none.

Params: `session` and `window` (both optional; `window` omitted means the
focused window).

It is a read, like `list-windows`: a pane holding `read` may call it on its
own session and its fan group, and a restricted connection on a session in
reach. `tuios get-window` uses it.

Request:

```json
{"verb": "get-window", "params": {"session": "work", "window": "build"}}
```

Response:

```json
{"result": {"type": "window", "window_id": "7e02...", "index": 1, "title": "zsh",
 "display_name": "build", "workspace": 1, "focused": false, "minimized": false,
 "agent_state": "idle", "width": 80, "height": 24, "pty_id": "4bff..."}}
```

### new-window

Create a new window in a session.

Params, all optional: `session`, `name` (window name; omit to use the shell's
title), `workspace` (workspace number; omit for the calling pane's workspace,
else the one the session shows), `cwd`
(directory to start in; omit for the caller's directory when the caller runs
in a pane, else the focused pane's), `focus` (default true;
pass false to leave the focus where it is), `command` (argv to exec instead of a
shell, not parsed by any shell; with a client attached, the window closes when
it exits), `host` (run the window's process on a machine from the `[hosts]`
table; omit or pass `local` for this machine), and `close_on_exit` (default
false; close the window when its process exits, also with no client attached.
Without it, a detached session keeps the window until something closes it),
`keep_open` (default false; keep the window after its process exits, with a
line that shows the exit status under the last output; not with
`close_on_exit`), `wait` (default false; answer when the process exits, with
`exit_code` and, when a signal stopped it, `signal`; not for a window on
another machine), `timeout` (with `wait`, milliseconds before the
`timeout` error; 0 waits with no limit), and `env` (an object of variables
to set in the process; checked as `start-agent` checks its `env`; not for a
window on another machine, and refused from another machine), `cols` with
`rows` (the size in cells the caller will give the pane, at most the
session's, so that its program starts at that size), and
`shell_integration` (`auto` or `off`: whether the pane's bash or zsh starts
with OSC 133 prompt marks on; omit it for `[shell] integration`; no effect on
a window that runs a command). `new-session`
takes the same `env` for its first window, and refuses it with `window` false.

A daemon that does not know `keep_open` and `wait` refuses them with
`invalid_params`, as it refuses any parameter it does not know. A daemon from
before that refusal ignores them: the result has no `keep_open` and no
`exit_code`. A caller checks for those fields.

Request:

```json
{"verb": "new-window", "params": {"session": "work", "name": "build"}}
```

Response:

```json
{"result": {"type": "window_created", "window_id": "9a3c...", "name": "build"}}
```

### split-window, zoom-window, swap-window, resize-window

The layout verbs. Each one names a pane with `window`. Without `window`, a
caller in a pane of the session acts on its own pane, and any other caller on
the focused pane. The daemon changes the layout itself, so these work with no
client attached. An attached client lays its panes out again from the result,
and a client that attaches later shows it.

`split-window` cuts a pane in two and opens a new window in the new half. Params:
`side` (`left`, `right`, `up` or `down`: the side of the pane the new pane
takes) or `direction` (`vertical` for right, `horizontal` for below), `ratio`
(the new pane's share in percent, 1 to 99; omit for half), and `name`,
`command`, `cwd`, `focus`, `keep_open`, `close_on_exit`, `env`, `host`,
`shell_integration` and `grants` as for `new-window`. Without `cwd`, the pane starts in the caller's
directory when the caller runs in a pane. The new pane is on the workspace of
the pane it cuts. A floating, minimized or popup pane cannot be split
(`invalid_params`). The verb turns tiling on when it is off. The result is
new-window's, with `type` `window_split`, `side` and `direction`.

`zoom-window` zooms a pane to fill its workspace. Params: `zoom` (true or false;
omit to toggle). Zooming a pane on the workspace the session shows focuses it.
The result has `window_id`, `zoomed` and `changed`.

`swap-window` swaps two tiled panes. Params: `with` (required, the other pane).
The panes must be on one workspace. The focus does not move.

`resize-window` moves one border of a tiled pane. Params: `direction` (required:
`right` and `down` move a border right or down, `left` and `up` move it left
or up) and `amount` (percent of the layout's width or height, 1 to 50;
default 5). The border is the one on that side of the pane, or the one on the
other side when the pane is at the edge there. The result has `changed`,
false when no border could move.

`move-window` takes `beside` (a pane), `side` (default `right`) and `ratio`:
the window leaves its place and splits that pane, on that pane's workspace.

In the master-stack and scrolling layouts, which place panes by order, an
attached client does the swap and the resize.

```json
{"verb": "split-window", "params": {"session": "work", "window": "build", "side": "down", "ratio": 30, "focus": false, "command": ["tail", "-f", "app.log"]}}
{"verb": "swap-window", "params": {"session": "work", "window": "build", "with": "logs"}}
{"verb": "resize-window", "params": {"session": "work", "window": "logs", "direction": "up", "amount": 10}}
{"verb": "zoom-window", "params": {"session": "work", "window": "build", "zoom": true}}
```

### popup

Open a popup: a floating pane that runs one command and closes when the command
exits. Needs an attached client, and fails with `needs_client` when there is
none.

Params: `command` (required argv), `session` (optional), `width` and `height`
(optional, cells such as `"60"` or a share of the pane region such as `"60%"`,
default `"80%"` and `"60%"`), `name`, `cwd`, `workspace` and `dim` (all optional),
`wait`, `capture_stdout` and `timeout` (optional, below), and `scratch` and
`scratch_name` (optional). `scratch` starts a scratch group, the layout a key
shows and hides, with its first pane. The pane is not a popup: it is a tiled
window on the group's own workspace, numbered from 1000 up, which is never
the session's current workspace. `scratch_name` names the group: empty is the
built-in scratch terminal of `toggle_scratch`, and a `[[keybindings.command]]`
entry of type scratch uses its own name. With `scratch`, `command` is optional
and defaults to the shell. A session has one group per name, so a second call
with the same name fails with `invalid_params`. A `new-window` with the
group's workspace adds a pane to the group, and one with a scratch workspace
no group is on fails. `list-windows` marks each pane of a group with
`"scratch": true` and its `"scratch_name"`. Every group survives a daemon
restart, hidden, each pane with a new shell and its saved history.

`dim` is `0` to `90`. Omitted, it inherits `appearance.popup_dim`
(`appearance.modal_dim` for a TML popup); explicit `0` turns it off. Dimming
applies only while the popup has focus.

The popup's command starts at the size the popup has on the screen: the size
the caller asked for, in the session's pane region.

With `wait` the call stays open until the command exits, and answers with
`{"type": "popup_result", "window_id", "name", "exit_code"}`. `exit_code` is
-1 when a signal ended the command, which is how closing the popup by hand
ends it. `capture_stdout` (which needs `wait`) gives the command a pipe the
daemon owns as its standard output instead of the popup, and adds `stdout`
(at most 1 MiB) and `stdout_truncated` to the answer. A picker such as fzf
draws on the terminal and prints only the choice, so the choice is what comes
back. It is refused on Windows. `timeout` bounds the wait in milliseconds; 0,
the default, waits as long as the popup is open, and a wait that runs out
fails with `timeout` and leaves the popup open. None of this grants anything:
the caller picked the command, and what comes back is what it printed.

The size the caller asks for is session state and the rectangle it resolves to
is not. Each attached client centres the popup in its own pane region, the way
each client computes its own zoom box.

Request:

```json
{"verb": "popup", "params": {"session": "work", "command": ["fzf"], "width": "60%"}}
```

Response:

```json
{"result": {"type": "popup_opened", "window_id": "9a3c...", "name": "fzf",
            "workspace": 1, "pty_id": "4bff...", "width": "60%", "height": "60%"}}
```

### tml-open

Show a TML document as a popup or a pane. TML is a markup for terminal
surfaces: a tree of known components with a JSON state. The daemon keeps the
surface: its tree, its state and a version. Every attached client draws it in
the window with its own theme colours, and keeps its own view state (focus,
the cursor row, the open tab, sort and scroll). The surface stays while nobody
is attached, and ends with the daemon.

Params: `doc` (required: TML text or TML JSON as a string, or a TML JSON
object), `target` (`popup`, the default, or `pane`), `session`, `name`
(default: the document's title), `width` and `height` (popup only, as for
`popup`), `workspace`, `wait` and `timeout`.

The document is checked as `tuios tml validate` checks it. A document with
errors fails with `invalid_tml`, and the error carries `problems`, each with a
JSON Pointer to the node and the fix. A caller in no pane may send up to 1 MiB,
and a caller in a pane up to 256 KiB. One caller (see who may change a
surface, below) may hold 8 open surfaces, and the person 32 per session; one
more fails with `too_many_surfaces`. A popup needs an attached client and fails with
`needs_client` without one. Control characters are dropped from `name`.

The window is of kind `tml`, and `list-windows` reports it with `kind`, `uri`
(`tuios://tml/<surface>`) and `surface`. Like a `view` window it has a PTY,
whose program prints one line for a client that does not draw TML. A popup
closes on an esc the document does not use. Focus, close-window and the
layout treat it as any window, but it cannot move to another session.

A client attached through a host draws the far daemon's surfaces too. The far
daemon holds them and pushes them over the link, as to any client, and the
client sends `tml-input`, `tml-get` and `tml-place` back over the link. The
far daemon's welcome sets `tml_link` when it takes them. Over a link,
`tml-get` and `tml-list` need the `list` capability, and `tml-input` and
`tml-place` need `write` and the attach nonce of a client on the link-human
socket. A `pane()` action in a `tml-input` also needs what its verb needs over
the link, so `new-window` needs `open`. `tml-open`, `tml-patch`,
`tml-replace` and `tml-close` still need every relay capability. A client of a
far daemon without `tml_link` says in the window that the daemon is too old.
After a dropped link the client attaches again and takes each surface whole
from the far daemon.

The surface's local actions run in the client: tabs, sorting, the cursor,
folding, scrolling, `set` and `toggle`. A change to the state goes back to the
daemon, so another client and a later attach see it. `close(value)` closes the
surface with that value. `copy(value)` copies through the client.
`emit('name', value)` sends a `tml-event` to the owner.
`pane('send-text', params)`, `pane('focus', params)` and
`pane('new-window', params)` run that verb (`send-text`, `focus-window`,
`new-window`) with the grants of the pane that opened the surface, never the
person's: a surface an agent opened cannot type into a pane that holds more
than the agent's pane. The first `send-text` into a pane, and each
`new-window` command, asks the person under the surface, and nothing happens
until they press `y`. A send-text yes covers one pane, which the client
resolves to its id in the surface's session before it asks; a number or a
pane of another session is refused. A new-window yes covers one exact
command, folder, window name and session, and the question shows each of
them, quoted with any control or invisible character escaped; a command too
long to show in the window is not run. The question is drawn whole or not at
all: when the window is too small for it, it asks for room, and y and n do
nothing until it fits. The client sends the session by name. A `new-window` from a surface takes only `session`, `name`, `workspace`,
`cwd`, `focus` and `command`. A refusal shows as a message. Only a surface
a pane of this machine opened runs a pane action.
`open` and links do nothing yet.

Who may change a surface: the person's own commands, and the client's hooks
and dock components, may act on any surface. Every other caller may patch,
replace and close only the surfaces it opened: a pane, a plugin, a linked
machine, the daemon's hooks together, each herdr plugin, and the other
processes tuios starts outside every pane together. Any other caller fails
with `forbidden`. A caller in a pane needs the `write` grant for `tml-open`,
`tml-patch`, `tml-replace` and `tml-close`. A surface takes at most 100 patches and replaces a second, and
one more fails with `rate_limited`. The window's name is the owner, then the
title, such as `from api · Deploy`, which the document cannot change. The
owner is the opening pane's name when no other window has that name and it
does not read like `pane 3f2a91c0`. Otherwise it is the window id with the
name in brackets, `pane 3f2a91c0 (api)`, or the id alone when the pane has no
name. It is never the pane's title or the program's name. The title drops the
separator dot and brackets and is cut to 48 runes. A client cuts the title,
never the owner: a popup's frame and the rail read the owner first, and a
pane's title bar shows the title, then the owner. A surface a pane opened does not take the focus: the person clicks
it or focuses it, and the first click on a TML window only focuses it. One
`tml-input` carries at most 4 pane actions. A surface the person
opened takes the focus. The pane that opened a surface reads it with
`tml-get` with the `write` grant alone. A
binding that calls `ago()` is evaluated again once a minute while its surface
is shown; no other surface arms a timer. A paste into a surface is dropped, with a message: no
component takes text yet.

With `wait` the call stays open until the surface closes, and answers
`{"type": "tml_result", "surface", "window_id", "value", "reason"}`. `reason`
says who gave the value. `closed` is a `close()` action the person ran, so the
value is the person's answer. `program` is a `tml-close`: a program gave the
value, not the person. `dismissed` is the window closing without a value
(esc, close-window, the session ending); `value` is then null.
`timeout` bounds the wait in milliseconds and leaves the surface open when it
runs out.

With `events` the connection becomes the surface's owner stream: the answer
carries `seq` and `boot_id` as a `subscribe` ack does, and each `tml-event` of
this surface follows on the same connection, one JSON line each. The close is
the last one. A `tml-event` value is at most 64 KiB, and the events are not
kept for a later `subscribe` to replay. `events` cannot be used with `wait`,
and a connection that has
an event stream already is refused. The owner answers on another connection
with `tml-patch` or `tml-replace`. Anyone may also `subscribe` with
`types: ["tml-event"]`.

A client that draws surfaces from verbs, with no attach, subscribes with
`types: ["tml-surface"]`. Each change of a surface of the session is one
event with the surface's `version` and `doc_version`, the state patch that
made the version when it is small, and the close. It applies the patch to the
version it holds, and otherwise reads the surface with `tml-get`.

Request:

```json
{"verb": "tml-open", "params": {"doc": "<tml version=\"1\" title=\"Hi\"><text>Hello</text></tml>", "wait": true}}
```

Response:

```json
{"result": {"type": "tml_opened", "surface": "tml-4f1a9c02", "window_id": "9a3c...",
            "target": "popup", "workspace": 1}}
```

### tml-close

Close a TML surface and its window. Params: `surface` (required) and `value`
(any JSON, optional). A `tml-open` that waits on the surface answers with the
value and reason `program`. An unknown or closed surface fails with
`no_surface`.

### tml-input

What the person did on a TML surface, sent by the attached client that drew
it: `ops`, a JSON Patch on the state from its local actions, `events`, the
`emit` actions it ran (`[{"name", "value"}]`, each published as a
`tml-event`), and `close` with an optional `value`. It needs `human_nonce`,
the client's attach nonce, and fails with `not_human` without one. A program
uses `tml-patch`, `tml-replace` and `tml-close` instead.

A client also sends `view`, its loom view state (open tabs, cursor rows,
scroll places, sorts, filters and folds, without typed text), when it
changed, at most once every 250 ms. The daemon keeps the last one, up to
16 KiB, and `capture-pane` on the surface's window draws the surface with it.
A `capture-pane` on a TML window draws the surface with loom at the window's
size, whatever `source` asks for, and adds `surface` and `surface_version`
to the result.

### tml-patch

Change a surface's state with a JSON Patch (RFC 6902). Params: `surface` and
`ops`. A patch is at most 64 KiB, and the state stays within the document's
limits. It applies whole or not at all: a `test` that does not match refuses
it with `invalid_params`, and the hint says to read the state again with
`tml-get`. Answers `{"type": "tml_patched", "version", "changed"}`. Each
client then draws again only what reads the changed paths.

### tml-replace

Swap a surface's tree. Params: `surface`, `doc` (as `tml-open` takes it) and
`keep_state` (keep the state the surface has now). Each client keeps its view
state for the nodes whose ids stay. Answers `{"type": "tml_replaced",
"version"}`.

### tml-get

Read a surface. Params: `surface`. Answers `doc` (the tree as TML JSON),
`state`, `version`, `doc_version`, `window_id`, `title` and `owner`.

`tml-get`, `tml-patch`, `tml-replace` and `tml-close` check the surface's
session against the caller: a pane reaches its own session and its fan group,
a read needs the `read` grant, and a connection restricted to its own session
reaches only that session. Each refusal is `forbidden`.

### tml-list

List the open surfaces of a session. Params: `session`. Answers `surfaces`,
each with `surface`, `window_id`, `title`, `owner` and `version`.

### tml-place

Move a surface between a popup and a tiled pane, as the person chose.
Params: `surface`, `target` (`popup` or `pane`) and `human_nonce`, the
client's attach nonce. The window and its surface stay, so the state does
too. A `tml-patch` or `tml-replace` from the owner does not move it back.
Answers `{"type": "tml_placed", "surface", "window_id", "target"}`.

### artifact-list

List what one pane has shown the person, newest first. Params: `window`, the
pane's window id. Each artifact has `id`, `kind` (`tml` or `screenshot`),
`title`, `at` (Unix nanoseconds) and `window_id`. A `tml` artifact adds
`surface`, `target`, `open`, `doc` and `state`; a closed one adds `reason`
and `value`. A `screenshot` adds `path` and `format`. The daemon keeps the
last 20 of each pane, for the last 128 panes that showed something, until it
restarts. A pane reads its own list with no grant. Another pane's list needs
the `read` grant, and gives only the artifacts that the pane showed while it
was in a session in scope.

### tml-validate

Check a document as `tml-open` would, with no session. Params: `doc`. Answers
`{"type": "tml_valid", "warnings": [...]}`, or fails with `invalid_tml`.

The daemon sends each surface to a TUI client whose hello sets
`tml_surfaces`, as a `MsgTMLSurface` frame: when it opens, when it changes,
when it closes, and for every open surface right after the attach reply.
`Caller` in the frame is the window id of the pane that opened the surface,
empty for the person's own. The agents view lists the surface under that
pane's agent. A
push carries the tree only when the client may not have it: on open, on attach
and after a replace. A push that a patch made carries the patch and no state:
a client one version behind applies it, and a client further behind reads the
surface with `tml-get`. Each client has at most one push waiting per surface:
a newer one folds into it, and the folded push goes out as the whole surface.
A client that reads slowly costs the daemon one push per surface.

### close-window

Close a window.

Params: `session` (optional), `window` (optional target; defaults to the focused
window). A window target matches, in order, an exact window ID, a unique ID
prefix, an exact custom name, then an exact title.

Request:

```json
{"verb": "close-window", "params": {"session": "work", "window": "build"}}
```

Response:

```json
{"result": {"type": "ok"}}
```

### close-workspace

Close every pane on a workspace, like tmux `kill-window`. A scratch pane stays
unless the workspace named is its scratch workspace. A pane that calls it needs
the `admin` grant.

Params: `session` (optional), `workspace` (optional; defaults to the current
workspace).

Request:

```json
{"verb": "close-workspace", "params": {"session": "work", "workspace": 2}}
```

Response:

```json
{"result": {"type": "workspace_closed", "workspace": 2, "closed": ["a6e55709-...", "75684348-..."]}}
```

### pip

Pin a pane as the attached client's picture-in-picture view, or unpin it. The
view is a small live copy of the pane in a corner of the client's screen. It
shows while another pane has the focus.

Params: `session` (optional), `window` (optional; a window ID or name),
`off` (optional bool). Omit `window` to pin the client's focused pane. Naming
the pinned pane again unpins it. `off` unpins whatever is pinned and takes no
`window`.

The view belongs to the client, not to the session. It is not in session
state, so the verb needs an attached client and fails with `needs_client`
without one. The verb reaches one client: with more than one attached, the
client that `run-command` reaches. A client attached to a session on another
machine refuses the command from that machine's daemon, because the view is
part of the person's own screen.

Request:

```json
{"verb": "pip", "params": {"session": "work", "window": "agent"}}
```

Response:

```json
{"result": {"type": "pip", "pinned": true, "window_id": "6a7ad980-..."}}
```

### rail-pane

Start, keep or close the session's rail pane: the pane a client draws in its
rail's pane section. The attached client calls it from its
`[appearance.sidebar.pane]` table. A session has one rail pane. It sits on a
workspace no client shows, so it is in no layout. `list-windows` leaves it
out unless you pass `rail: true`, and then it carries `rail`, its command
line. The daemon closes it when its program exits.

Params: `session` (optional), `key` (the command line, as configured),
`command` (the argv), `cwd`, `width` and `height` (the size it starts at),
`off` (bool; close it, and take no key or command). A pane with the same key
is kept. A pane with another key is closed and replaced.

Request:

```json
{"verb": "rail-pane", "params": {"session": "work", "key": "htop", "command": ["sh", "-c", "htop"], "width": 27, "height": 12}}
```

Response:

```json
{"result": {"type": "rail_pane", "window_id": "6a7ad980-...", "created": true}}
```

### What the caller saw

An agent can leave a pane between the time a client shows it and the time
the client sends a command. Use `expect` to give the daemon the conditions
that must still hold when it acts.

```json
{"verb": "send-keys", "params": {"session": "work", "window": "api", "keys": "Enter", "expect": {"harness": "claude-code", "agent_session_id": "5f0c", "no_question": true}}}
```

| Condition | Holds when |
| --- | --- |
| `harness` | The harness matches the agent in the pane record. |
| `agent_session_id` | The conversation IDs match. If either side lacks the ID, the daemon skips this check. |
| `no_question` | The agent asks no question. |
| `at_rest` | The agent is idle or done and asks no question. In a pane without an agent, the shell must be in front. |

For a pane with an agent, `harness` and `at_rest` also check the program in front.
Both checks fail at a shell prompt, when no program runs or when tuios identifies a different harness.
An unknown program passes this check. For example, SSH can run the recorded agent on another machine.

Use `expect` with `window` on `send-keys`, `send-text`, `paste-buffer`,
`queue-prompt`, `cancel-queued`, `respond` or `close-window`.

- If a check fails, the daemon stops the action. It returns
  `condition_failed`. The field `hint.param` names the condition, such as
  `expect.at_rest`.
- With `submit`, `send-text` checks again before Enter. If a condition
  changes after the paste, the text stays in the input box.
- The queue checks the agent and conversation before it types and before
  it sends Enter again. If the check fails before delivery, the message
  waits in the queue with the state `asks`. The Inbox asks the person
  what to do. If the pane closes, the Inbox reports all unsent messages in one notice.
  If the agent leaves an open pane, the Inbox reports each unsent message separately.
- `respond` accepts only `harness` and `agent_session_id`. Use `prompt_id`
  to identify the question.

A daemon that supports `expect` reports `"expect": true` in [hello](#hello).
An older daemon returns `invalid_params` and takes no action.
An unknown condition also returns `invalid_params`.

### send-keys

Send keys to a window's program: arrows, page keys, Enter, `ctrl+c`. Tokens
are split on spaces and commas, and every token is parsed before anything is
sent. A token is a key name (`Enter` `Tab` `BTab` `Space` `Comma` `Escape`
`Backspace` `Up` `Down` `Right` `Left` `Home` `End` `PageUp` `PageDown`
`Insert` `Delete` `F1` to `F12`, case-insensitive, also spelled `arrow-up`,
`ArrowUp`, `KEY_UP`, `<Up>`, `PgDn`, `Esc`, `Return`, `BSpace` and the like),
a single character, either of those after `ctrl+`, `alt+` or `shift+` (or
tmux's `C-`, `M-`, `S-`, or `^C`), an escape sequence written `\e[A`,
`\x1b[A`, `\033[A` or `^[[A`, or `PREFIX` for the leader key. A word that
looks like a key name and is not one is `invalid_params` and nothing is
sent; any other word is typed as its letters.

Where the keys go:

- With `window`, to that window's terminal, attached or not. Arrows, `Home`
  and `End` follow the pane's application cursor keys mode. `PREFIX` with a
  window and a client attached is `invalid_params`.
- Without `window` and with a client attached, to the client, which reads
  them as the person's keys: the window manager or the focused window.
- Otherwise, and always for `literal` or a pane without `admin`, to the
  terminal of the window named or the focused one.

Params: `session` (optional), `window` (optional), `keys` (required), `literal`
(optional bool, send the text through unchanged), `raw` (optional bool, treat
each character as its own key), `repeat` (optional int, 1 to 1000, send the
sequence that many times).

Request:

```json
{"verb": "send-keys", "params": {"session": "work", "window": "docs", "keys": "Down", "repeat": 5}}
```

Response:

```json
{"result": {"type": "ok", "sent_to": "window", "window_id": "3a42ab8f-9eca-4738-8991-5f21aeb206f3", "window": "docs", "keys": 5}}
```

`sent_to` is `client` when the attached client took the keys; there is no
window then.

#### Key grammar

The key grammar is stable and closed. A key name or a modifier that is not in
this list is refused with `invalid_params`, and nothing is sent. `list-keys`
returns the same list, so an adapter can build its key table from it.

Named keys, with the other spellings each one takes:

| Key | Also accepted |
|-----|---------------|
| `Enter` | `Return`, `Ret`, `CR`, `KPEnter` |
| `Tab` | |
| `BTab` | `BackTab`, `STab`, `shift+Tab` |
| `Space` | `Spc` |
| `Comma` | the `,` character, which cannot be a key by itself because keys are split on commas |
| `Escape` | `Esc` |
| `Backspace` | `BSpace`, `BS`, `BkSp` |
| `Up`, `Down`, `Right`, `Left` | |
| `Home`, `End` | |
| `PageUp` | `PgUp`, `PPage`, `Prior`, `PrevPage` |
| `PageDown` | `PgDn`, `PgDown`, `PageDn`, `NPage`, `Next`, `NextPage` |
| `Insert` | `Ins`, `IC` |
| `Delete` | `Del`, `DC` |
| `F1` to `F12` | |

A name matches without case, and without `-`, `_` or spaces. These wrappers
are also taken: `<Up>`, `KEY_UP`, `ArrowUp`, `arrow-up` and `up-arrow`.

Modifiers go in front of a named key or of one character:

| Modifier | Spellings |
|----------|-----------|
| ctrl | `ctrl+`, `control+`, `ctl+`, `C-`, and `^` before one character (`^C`) |
| alt | `alt+`, `opt+`, `option+`, `meta+`, `M-` |
| shift | `shift+`, `S-` |
| super | `super+`, `cmd+`, `command+`, `win+`. Only the window manager of an attached client takes it. A pane refuses it |

The spellings are the ones config.toml, herdr keys and a tape take too. `meta`
is Alt everywhere, as it is to tmux, emacs and readline.

ctrl combines with a letter, and with `@`, `[`, `\`, `]`, `^`, `_`, `?`,
`Space`, `2`, `6` and `-`. Modifiers on a named key are sent the xterm way,
for example `ctrl+Up` is `ESC [1;5A`.

The other tokens:

- One character is that character.
- `PREFIX` is the leader key. It goes only to an attached client.
- A token that starts with `\e`, `\E`, `\x1b`, `\033`, `\u001b`, `^[` or
  the ESC byte is an escape sequence. It is sent as it is.
- Any other word is typed as its characters. A word that looks like a key
  name and is not one (`Dwon`, `F13`) is refused.

Keys are split on spaces and commas. To send a comma, use `Comma`. To send a
space, use `Space`. `repeat` is 1 to 1000.

### list-keys

Return the send-keys key grammar: every named key with its aliases, the
modifiers with their spellings, and the other kinds of token. The list is the
one in [Key grammar](#key-grammar). It reads no session, and any connection may
call it.

Request:

```json
{"verb": "list-keys"}
```

Response (shortened):

```json
{"result": {"type": "key_list",
  "keys": [{"name": "Enter", "aliases": ["cr", "kpenter", "ret", "return"]}, {"name": "Tab", "aliases": []}],
  "modifiers": [{"name": "ctrl", "spellings": ["ctrl+", "control+", "ctl+", "C-", "^"]}],
  "ctrl_characters": ["@", "[", "\\", "]", "^", "_", "?", "space", "2", "6", "-"],
  "escape_prefixes": ["\\e", "\\E", "\\x1b", "\\033", "\\u001b", "^[", "ESC byte"],
  "prefix_token": "PREFIX", "separators": [" ", ","], "max_repeat": 1000,
  "leader": "ctrl+b", "prefix_keys": {"new_window": ["c"], "split_vertical": ["|", "\\"]}}}
```

### send-text

By default, the daemon writes `text` to the window's PTY without parsing
keys. Include a trailing newline to submit a line.

Use `session` and `window` to select the pane. Use `expect` to set conditions
on the pane. The optional flags `paste`, `submit`, `wait` and `allow_blocked`
default to false.

With `paste`, the text goes in as a paste. Control characters other than tab,
line feed and carriage return are removed. The text is wrapped in the
bracketed paste delimiters when the program in the pane turned bracketed
paste on. The tmux shim's `paste-buffer` uses it.

With `submit: true`, the daemon pastes the text once. It uses bracketed
paste when the program enables it. After a short pause, the daemon presses
the program's Enter key. By default, it returns without waiting for the
agent to take the prompt. The result includes a prompt `id` only for
nonblank text sent to an agent. Pass the `id` to [`read-agent`](#read-agent)
as `answer_to`.

Set `wait: true` with `submit: true` to wait for the agent to take the
prompt. Omit `paste` and `allow_blocked`. The agent must be `idle` or
`done` with an empty input box. The daemon rejects a prompt that is blank
after it filters the paste. Multiline prompts require bracketed paste.
The daemon returns `taken: true` when the agent takes the prompt.
If the daemon cannot confirm delivery, it returns `prompt_stalled`.
Check the pane before you send the prompt again.

The CLI sets both `submit` and `wait` with `--submit` and checks for
`taken: true`. With `--enter`, it sets `submit` and omits `wait`.

Request:

```json
{"verb": "send-text", "params": {"session": "work", "text": "echo hello\n"}}
```

Response, with the id of the window that got the text:

```json
{"result": {"type": "ok", "window": "3f2a91c0-0000-4000-8000-000000000000"}}
```

### list-programs

The programs on the PATH of the machine the session runs on, by name, for a
launcher: guios's "Run a program" lists them, and opens the one chosen with
`new-window` and its path as `command`. A session on a linked host is answered
by that host's daemon, so the list is the host's. Desktop entries are not
listed: they start a desktop program, not a pane. Read scope; a link needs
`list`.

```json
{"id":1,"verb":"list-programs","params":{"session":"work"}}
{"id":1,"result":{"programs":[{"name":"htop","path":"/usr/bin/htop"}],"truncated":false}}
```

`truncated` is true when the PATH holds more programs than the answer carries
(10000).

### list-buffers, show-buffer, set-buffer, delete-buffer, paste-buffer

The paste buffers, after tmux's. The daemon keeps one list of buffers, newest
first, that every client and session shares. A client adds a buffer for each
yank in copy mode. The rules are tmux's: a buffer the daemon names
(`bufferN`) is automatic, `[paste_buffers]` `limit` counts and removes only
automatic buffers, and a call with no `name` means the newest automatic
buffer. `max_kb` bounds all buffers together; past it the oldest automatic
buffer goes first. Nothing is written to disk.

A buffer holds bytes, not only text. `data` carries the content as text, where
a byte that is not UTF-8 reads as U+FFFD. `data_b64` carries every byte as
base64: send it, and read it, to keep a binary buffer whole. Each set gives a
buffer a new `version`, a random number under 2^53; pass it back to act only
on the content read.

A buffer is the person's or one pane's. A set from outside every pane, or from
a pane that holds `admin`, makes the person's buffer. A set from a pane
without `admin` makes that pane's own. A pane without `admin` sees, reads,
changes, appends to, deletes and pastes only its own buffers; every other
buffer, the person's or another pane's, in its session or not, is as if it
were not there, and every total it gets counts only its own. It may not make
a named buffer, and `set-buffer` with a name it may not change answers
`no_buffer`, the same as a missing name. With no `name`, the person's calls
take the newest of the person's own buffers, so a buffer a pane set never
becomes the person's newest. With a `name`, the person reaches any buffer.
Names are unique across all owners. Automatic names come from one counter that
only goes up, and a name of the form `bufferN` may not be made by hand.

- `list-buffers`: `sample_width` (optional). Returns `buffers` (each with
  `name`, `bytes`, `created` in Unix nanoseconds, `version`, `automatic`,
  `sample`, and `pane`, the window name of the owner, on a pane's buffer),
  `total`, `bytes`, `limit` and `max_bytes`. `sample` is escaped already, the
  way tmux escapes it: `\n`, `\t`, `\r` and `\\`, and any other byte that is
  not part of a printable character in octal, such as `\001` and `\377`. It
  never cuts a character. `sample_width` is at most 200, and 60 when left out.
- `show-buffer`: `name`, `version`, `encoding` (all optional). Returns the
  row, `data` and `data_b64`. With `encoding` set to `base64`, `data` is left
  out, so the reply is not doubled.
- `set-buffer`: `data` or `data_b64`, `name`, `append`, `upload` and `more`
  (all optional but the content). With no name a new automatic buffer is
  made, with `append` or without, as in tmux. The buffer goes on top. A
  request line is capped at 12 MiB, so a larger content goes as an upload:
  every part carries the same `upload` id on one connection, every part but
  the last has `more`, and the buffer is set once, from all parts, when the
  last arrives. Cut the parts from the bytes before they are encoded; the
  CLI and the shim send 768 KiB a part. A connection has one unfinished upload
  at a time, of at most `max_bytes`. The person's unfinished uploads together
  hold at most `max_bytes`, and every other caller's together at most
  `max_bytes` more, so no pane can use up the person's share. An upload goes
  when its connection closes, and a refusal does not say what other uploads
  hold. Empty content stores nothing and is
  no error, and the result then has `stored` false. A name makes the buffer a
  named one, also a name that was automatic.
- `delete-buffer`: `name`, `version` (both optional). With `version`, the
  buffer is deleted only while it holds that content.
- `paste-buffer`: `session`, `window`, `name`, `delete`, `raw` and `version`
  (all optional). Each line feed becomes a carriage return unless `raw`, as in
  tmux. Then the text goes as `send-text` with `paste` does: sanitized, and
  bracketed when the pane's program turned bracketed paste on. Returns
  `bracketed`.

A pane's automatic buffers take their numbers from the one counter that
every buffer uses, so a gap between a pane's own buffer numbers tells it that
other buffers were made meanwhile, such as the person's yanks. It tells how
often, never what, and tuios accepts that as low.

A name that no buffer has, or the newest when there is none, answers
`no_buffer`. From a pane, `list-buffers` and `show-buffer` need the `read`
grant, `set-buffer` and `delete-buffer` need `write`, and `paste-buffer` needs
both and is held to the same target rules as `send-text`. A connection over a
link is held as a pane of its own: reading needs the `list` capability and
the rest need `write`.

```json
{"verb": "set-buffer", "params": {"name": "deploy", "data": "make deploy"}}
{"verb": "paste-buffer", "params": {"session": "work", "window": "ops", "name": "deploy"}}
```

### paste-image

Writes an image to a file on the machine where a window's process runs, and
returns the path of the file there. The client calls it when the person pastes
an image. Then the client pastes the path into the window as text. For a
window whose process runs on a host, the daemon sends the image to that host
with `paste-pane-image` on a new link connection. The host writes the file.

A window of this daemon with an `ssh` or `mosh` client in its foreground gets
the file on the machine of that client. The daemon reads the command line from
the process, never from what the pane prints. It resolves the line and each
`[hosts]` entry (`ssh_options` and `addr`) with `ssh -G`, through the same
program the links use. An entry matches only when the host name, the user, the
port, `proxyjump` and `proxycommand` are the same. A remote command, such as
`ssh -t host tmux`, is a session over there. With exactly one match, the daemon
asks the host for a drop folder (`file-drop-dir`), copies the image there with
a transfer, and answers with the host and the path there.

The paste is refused with `unknown_host`, and the sentence for the person in
`hint.detail`, when no entry matches, when more than one does, when the line
cannot be read (`-F`, an `-o` the daemon does not know), or when the shell
over there reports, with OSC 7, a folder on another `[hosts]` machine (ssh
inside ssh). Nothing is written then. A tunnel (`-N`, or `-f`, `-n` or `-W`
without `-t`) reads no keys, and its image is written here.

Params: `session` (optional), `window` (optional, the focused window when
empty), `content` (required), `human_nonce` (required).

`content` is the image, base64. The image is PNG, JPEG, GIF, WebP, BMP or
TIFF, and 8 MB or less when decoded. The daemon reads the type from the bytes
and gives the file the matching extension. Other content is `invalid_params`.

`human_nonce` is the attach nonce of the person's client, attached to the same
session. A call without it, with a nonce of another session, or from a process
inside a pane is `not_human`, and nothing is written.

The file is mode 0600, in the `paste` directory next to the socket, which is
mode 0700. The daemon deletes it after one hour, and deletes the files it wrote
when it stops. A daemon that starts deletes the expired files in the directory.
The directory keeps at most 50 images and 100 MB, and the oldest go first. A
`paste` directory that is a symbolic link is refused with `internal`.

Request:

```json
{"id": 1, "verb": "paste-image", "params": {"session": "work", "window": "a1b2", "content": "iVBORw0KGgo...", "human_nonce": "..."}}
```

Response:

```json
{"id": 1, "result": {"type": "pasted_image", "session": "work", "window": "a1b2", "host": "build", "path": "/run/user/1000/tuios/paste/tuios-paste-20261001-101500-3f2a9c0d1e2b.png", "bytes": 48213}}
```

`host` is present only when the file is on another machine. A host that
cannot take the image is `host_unreachable`. Over a link, `paste-image` needs
`write` and `files`, and the nonce must come from an attach on the
`link-human` socket. A host whose policy refuses the image gives `forbidden`.
The daemon passes that refusal on with the host's hint and sets `hint.host` to
the host's name here.

### run

Type one command line at a pane's shell prompt, wait for the shell to report
that it finished, and return its exit status and what it printed.

It rests on the shell's OSC 133 marks: A where the prompt starts, B where the
input starts, C when the command runs and `D;<status>` when it finishes. fish
and zsh send them with prompt integration on, bash with a setup, and every
shell a terminal like Ghostty, kitty or WezTerm injects its script into. The
daemon reads them from the pane's own output, so nothing needs installing in
tuios.

Params:

- `session` (optional), `window` (optional; the focused window when omitted).
- `command` (required string): one line, with no control characters. It is
  typed as a bracketed paste when the shell has asked for one, then submitted
  with Enter. Several commands are joined with `;` or `&&`.
- `timeout` (optional int): milliseconds to wait for the command. Default
  30000. The command keeps running after a timeout.
- `lines` (optional int): keep only the last N lines of the output.

What it refuses, with nothing typed:

- `no_shell_integration`: the shell has sent no mark. A pane that has not
  sent one yet gets three seconds to draw its first prompt, so a window
  opened a moment ago is not refused for being slow to start. The same code,
  with a message that says "prompt marks only", refuses a pane whose shell
  has run a command without the C mark (`prompt_marks_only` in
  `list-windows`). A fresh pane cannot show that before a command runs, so the
  first `run` there types; when the shell draws a new prompt with no C first,
  that `run` returns this error at once rather than at its timeout, and says
  the command was typed. bash needs 4.4 or newer for the bash recipe's C mark.
- `not_at_prompt`: a command is running in the pane. The message names it, and
  the hint gives `wait-for command-finished` with `command_id` when the shell
  marks the start. Otherwise it gives `command_seq`. Another `run` in the same pane that has not ended yet is
  refused the same way, with the message "another run is typing or running",
  so two callers sharing a pane never type into one line: a pane runs one
  `run` at a time.
- `invalid_params`: the command holds a newline or another control
  character. A newline at a prompt is Enter, so a second line would run as a
  second command the result says nothing about.

Response:

```json
{"result": {"type": "command_result", "session": "work", "window": "4f1c...", "cmdline": "go test ./...", "exit_code": 1, "duration_ms": 8123, "command_seq": 5, "command_id": "pty-id:5", "output": "--- FAIL: TestX ...", "truncated": false}}
```

`exit_code` is omitted when the shell sent no status, which bash integrations
do for a command ended with ctrl+c. `output` is plain text read out of the
pane between the C and D marks, at most its last 256 KiB; `truncated` says it
was cut or its start had already left the scrollback. `cmdline` is the command
line as the shell showed it, cut to 512 bytes, with likely secrets masked the
way an Inbox summary is.

After a timeout, use the wait in the hint. A start mark gives an exact
`command_id`. Without a start mark, the hint gives the earlier count
`command_seq`. Check the pane before you run the command again.
If a later command replaces the output, `run` returns `condition_failed`.
If the shell omits the finish mark, `run` returns empty output with `truncated`.

`run` grants nothing that `send-text` and `capture-pane` do not: a caller that
can type into a pane and read it back can already do all of it. What it adds is
the refusal to type into a running program.

### stream-pane

Stream one pane as bytes. A client that is not tuios uses it to show a pane in
its own terminal emulator, such as a phone app.

Params:

- `session` (optional).
- `window` (required): the window id or name of the pane.
- `from_seq` (optional int): the `seq` that the client got to on an earlier
  stream of this pane.
- `boot_id` (optional): the `boot_id` of the stream that `from_seq` came from.
- `lease_cols`, `lease_rows` (optional ints): hold a size lease from the
  start. See [The size lease](#the-size-lease).
- `session_id` (optional): the session by its id, which a rename does not
  change. It wins over `session`. The reply carries it.
- `fit` (optional bool): make the lease a viewer's. See
  [The size lease](#the-size-lease).
- `yield` (optional bool): make the lease a viewer's lease that yields. See
  [The size lease](#the-size-lease).
- `repaint_on_resize` (optional bool): where the pane changes size, send an
  `S` snapshot of the daemon's screen at the new size in place of the `R`
  frame. The client then reflows nothing itself, so its screen stays the
  daemon's: a prompt the daemon keeps whole on a resize stays whole there.
- `row_ids` (optional bool): send the `H` frame before each `S` frame. A
  client that does not ask gets no `H` frame.
- `images` (optional bool): send the pane's pictures in `G` frames after each
  `S` frame. A client that does not ask gets no `G` frame. In the `O` frames,
  a kitty graphics command that names a file or a shared memory object then
  carries the bytes of the picture (`t=d`), because the client cannot read
  the file. Such a command is longer than its span in the pane's output, so
  do not compute `seq` from the length of a frame.
- `cell_width`, `cell_height` (optional ints): the cell of the client in
  pixels. See [The size lease](#the-size-lease).
- `viewer` (optional object): the terminal the stream shows the pane in:
  `bg`, `fg` (`#rrggbb`), `palette` (sixteen comma-separated `#rrggbb`),
  `kitty` and `sixel` (bool). While no TUI client shows the session, the
  daemon answers the pane's OSC 10, 11 and 4 queries from the newest viewer's
  report. A client that attaches pushes its own. The daemon answers DA1 and
  kitty graphics queries with yes when at least one TUI client or one viewer
  of the session can show the images.

Request:

```json
{"id": 1, "verb": "stream-pane", "params": {"session": "work", "window": "3f2a9c1e", "from_seq": 48211, "boot_id": "9f2c41d07a3e8b65"}}
```

Response, one line:

```json
{"id": 1, "result": {"type": "pane_stream", "mode": "resume", "seq": 48211, "cols": 80, "rows": 24, "boot_id": "9f2c41d07a3e8b65", "session": "work", "window": "3f2a9c1e-...", "title": "zsh"}}
```

- `mode` is `resume` or `snapshot`. It is `resume` only when `boot_id` is this
  daemon's and the daemon still holds the output after `from_seq`. Then the
  first frames are output from `from_seq`. Otherwise it is `snapshot`, and
  the first frame is `S`.
- `seq` is the stream position where the first frame starts.
- `cols` and `rows` are the size of the pane at `seq`. In `resume` mode,
  resize your emulator to them when they are different.
- `window` is the window id.
- `input_offsets` is true when the daemon takes `J` frames. An older daemon
  leaves it out.
- `activity` is true when the daemon takes `A` frames. An older daemon leaves
  it out.

After the response line, the connection carries binary frames in both
directions. A frame is one type byte, a 4-byte payload length (big-endian),
and the payload. All numbers are big-endian. The connection does not take
JSON again.

Skip a frame type that you do not know. Read its length, then read and drop
that many bytes. The daemon can add a frame type in a later release, and a
client that stops on an unknown type breaks then. The daemon sends a new frame
type only when the client can ignore it safely.

The daemon charges each snapshot to its memory budget for client reads, until
the `S` frame is sent. The charge is 160 bytes for each cell of the screen and
of 500 rows of history, and at most the whole budget. When the budget has no
room for 2 seconds, `stream-pane` fails with `busy`. When the stream needs a
new snapshot and the budget has no room, the stream ends with an `X` frame
that starts with `busy:`. Connect again with `from_seq`.

Frames from the daemon:

| Type | Payload | Meaning |
| --- | --- | --- |
| `H` (0x48) | u64 id | The id of the first history row that the next `S` frame carries. Use it with `pane-history` to read the rows above. The daemon sends it only to a stream opened with `row_ids`, and not when the pane's emulator gives no row ids. |
| `S` (0x53) | u64 seq, u16 cols, u16 rows, bytes | A snapshot. Reset the emulator to cols by rows and write the bytes into it. |
| `G` (0x47) | JSON | The pictures of the `S` frame before it, or a new cell size. Only for a stream opened with `images`. See [Pictures in a stream](#pictures-in-a-stream). |
| `O` (0x4F) | u64 seq, bytes | Output. Write the bytes into the emulator. `seq` is the stream position after the last byte. |
| `R` (0x52) | u64 seq, u16 cols, u16 rows | The pane changed size at `seq`. Resize the emulator. |
| `E` (0x45) | JSON `{"code", "message"}`, and `accepted` on `busy` | The daemon refused a frame from the client, or released a lease that the client did not renew (code `lease_expired`). The other codes are the verb error codes. The stream continues. |
| `X` (0x58) | UTF-8 text | The stream ended: `exited N` when the pane's program exited with status N, `killed N` when signal N ended it, `closed` when its window closed first, `the daemon stopped`, or `refused: ...` when the caller may no longer read the pane. The daemon then closes the connection. |

Frames from the client:

| Type | Payload | Meaning |
| --- | --- | --- |
| `I` (0x49) | bytes | Input for the pane, as typed. The client encodes the keys. |
| `L` (0x4C) | u16 cols, u16 rows, optional u16 cell width, u16 cell height | Hold a size lease. `0 0` releases it. The 8-byte form also gives the cell of the client in pixels. |
| `J` (0x4A) | u64 offset, bytes | Input, as `I`, that starts at this stream's input byte `offset`. Typed only when `offset` is the number of input bytes the stream took. |
| `V` (0x56) | JSON viewer object | Replace the `viewer` report of the stream, as after a theme change. The object is the `viewer` param. |
| `F` (0x46) | one byte | How the client shows the pane: 0 hidden, 1 on screen, 2 on screen and focused in a focused window. See [The shown frame](#the-shown-frame). |
| `A` (0x41) | empty | The client's window gained focus. It counts as the viewer's activity for `window_size` latest. See [A viewer as the latest client](#a-viewer-as-the-latest-client). Send it only when the reply has `activity: true`. |

The snapshot bytes paint the pane on a fresh xterm-compatible emulator: up to
500 rows of history above the screen, every cell with its colours and
attributes, soft wraps, and the cursor with its position, shape and
visibility. A palette colour stays a palette index, and a truecolour stays a
truecolour. When a program uses the alternate screen, the bytes paint the
shell's screen first and then switch to the alternate screen. The bytes also
set the scroll region, the character sets, the pen, the kitty keyboard flags,
modifyOtherKeys, and the DEC modes that change the input a client must send:
application cursor keys, the keypad mode, bracketed paste, focus reports,
mouse tracking and its encodings, and alternate scroll. They do not set left
and right margins, origin mode, insert mode (IRM), newline mode (LNM), the
saved cursor or protected cells.

The daemon takes the snapshot from its own emulator under the lock that reads
the emulator's position. So the snapshot shows exactly the stream up to its
`seq`, and the output frames continue from that `seq`.

Every `O` frame starts where the one before it ended. A client keeps the last
`seq` it wrote into its emulator and sends it as `from_seq` when it connects
again. The daemon keeps the last 64 KiB of each pane's output. When the client
is too slow and the daemon cannot keep its output, the daemon continues from
those 64 KiB, or sends a new `S` frame when they do not reach back far enough.
The `seq` also moves past some bytes that the daemon does not send: a kitty
graphics frame that a newer frame of the same image replaced while the client
was behind.

An `I` frame passes the checks that `send-text` passes: the link policy needs
`write`, the pane grants of the caller, and a restricted connection. An `L`
frame passes the checks that `resize` passes. A refused frame gets an `E`
frame, and the stream continues. A frame from the client larger than 64 KiB
ends the stream. Send a longer paste as more than one `I` frame.

The daemon writes `I` frames into the pane in order, on its own goroutine. A
pane that does not read its input does not delay `L` frames. Up to 256 KiB of
input, in up to 4096 frames, waits for the pane, so a client may send one
frame per key and a burst is never refused while the pane reads. When the
pane has not read that much, the next `I` frame gets an `E` frame with code
`busy` and `accepted`, the number of input bytes this stream took so far, all
typed or waiting, in order. Every `I` frame after it is refused the same way
until the pane has read what waits, so nothing is typed out of order. Send
again from byte `accepted`. The daemon logs each run of refusals.

A frame the client sent before it saw the refusal can reach the daemon after
the pane has read what waited, and an `I` frame then is typed, after the bytes
that were refused. A client that resends uses `J` frames instead, when the
reply has `input_offsets: true`: each one names the input byte it starts at,
and the daemon types it only at the offset it expects, `accepted`. A `J`
frame at any other offset gets `E` with `busy` and `accepted`, nothing of it
is typed, and the refusals of a full queue are not changed by it. So a resend
from `accepted` is typed once, and a frame from before the resend never is.
`I` and `J` frames count toward the same offset, and a stream may send both.
A daemon without `input_offsets` refuses a `J` frame as an unknown type: send
`I` frames to it.

The daemon checks the caller again each second, as it checks a new
`stream-pane`. When a pane loses its read grant, or the link policy no longer
allows `list`, the stream ends with an `X` frame.

#### Pictures in a stream

The bytes of an `S` frame hold no pictures. A stream opened with `images`
gets them in `G` frames, right after each `S` frame. The payload is JSON:

- `cell_width`, `cell_height`: the size in pixels of the cell that the pane's
  programs and its pictures are laid out with. A `G` frame with only these
  comes when the size changes.
- `kitty` (base64): a part of a kitty graphics command, from the `G` to the
  byte before `ESC \`. `row` and `col` are the cell of the cursor when the
  command came. `row` counts from the top of the screen, so a row in the
  history is negative. The command carries the bytes of its picture.
- `sixel` (base64): a part of a sixel picture, which is its parameters, the
  `q` and the data. `id` is the number of the picture. In the snapshot, its
  cells carry that number.
- `more`: true when the next `G` frame continues this `kitty` or `sixel` value.
  Join the parts first, and then read the result.
- `numbers`: the ids that the pane's kitty image numbers (`I=`) stand for.
- `refused`: the daemon does not send this picture. `kitty` is then the keys of
  the command with no data, and `s` and `v` when the daemon knows the size.
  Show the reason in the place of the picture.
- `at_cursor`: true when a refused command came in the output, at the cursor.
  `row` and `col` are then absent.

| `refused` | Meaning |
| --- | --- |
| `no_right` | This viewer may not read the file that the command names. |
| `gone` | The daemon could not read the file. |
| `not_a_picture` | The file does not hold the picture that the command describes. |
| `too_much` | More pictures came at once than the daemon sends. The limit is 32 MiB for each read of a pane. |

A viewer on a link needs the `files` right to get a picture that a command names
by its file (`t=f`), and the file must be one that `file-read` gives. An agent
token needs the `admin` grant. A picture in shared memory (`t=s`) or in a
temporary file (`t=t`) goes to every viewer of the pane.

Run the kitty commands in order after you paint the snapshot. A `G` frame
answers nothing: do not send a reply to the pane for its commands.

#### The shown frame

An `F` frame tells the daemon how the client shows the pane. At 2 the daemon
counts the stream as an attached TUI client whose terminal has focus, with the
pane of the stream focused:

- `session-info` reports `host_focus` as `focused`.
- The daemon sends a focus report (`CSI I`, `CSI O`) to a pane whose focus
  changes, when its program turned on focus reports.
- An agent hook with `suppress_focused` stays quiet for the pane.
- The finished turn of the pane is seen, as when a client focuses the pane.
  Each `F 2` frame marks it seen again. A change to 2 also ends an approval
  hold on the pane. A caller that may not act as the person (a pane, a plugin,
  or a link that the hub did not vouch for) does not mark the turn seen.

The stream stops to count when it sends 0 or 1, or when it closes.

Link capability: `list` for the verb. `write` for `I` and `L` frames.

Errors: `invalid_params` when `window` is missing or a lease size is not
between 1 and 4096. `window_not_found` and `session_not_found` as for every
verb.

#### The size lease

The stream does not change the size of the pane or of the session. The client
shows the pane at the size that the pane has.

A lease holds one pane at a size, while the stream is open. Each dimension is
the smaller of the lease and the size that the session's clients ask for. So
a lease never makes a pane larger. While the lease is held, a resize from any
client is limited to the lease. When the stream releases the lease with
`L 0 0`, or the connection closes, the pane goes back to the size that the
clients asked for last. Other panes and the session size do not change. An
attached tuios client shows the smaller pane in the same rectangle.

A stream that came over a link is the exception. When the link drops, its
lease stays for 15 seconds after the connection closes. A viewer that opens
the stream again in that time holds the pane at the same size, so the program
in the pane does not redraw twice. When the far side closes the stream on
purpose, `tuios stdio-proxy` tells the daemon first (see `closes` under
[What a linked machine may do here](#what-a-linked-machine-may-do-here)), and the lease ends at once.

When two streams hold a lease on one pane, the smaller lease applies in each
dimension.

A stream opened with `fit` holds a viewer's lease. While no TUI client shows
the session, the pane takes the size of the largest viewer's lease, which can
make it larger than the size its clients asked for. When the last viewer's
lease ends, the pane goes back to the size its clients asked for. While a
client shows the session, a viewer's lease only holds the pane smaller, as any
lease does. The daemon decides under the pane's lock, and decides again on
every attach, detach and disconnect.

A stream opened with `yield` holds a viewer's lease that yields. While no TUI
client shows the session, it sizes the pane as a viewer's lease does. While a
client shows the session, it has no effect: it does not hold the pane smaller.
A desktop app that shows the same session as a TUI client uses it, so the
panes of the TUI client keep their size. When the last client leaves, the
lease sizes the pane again. When a client attaches, the pane goes back to the
size that the clients ask for.

#### A viewer as the latest client

Under `window_size` latest a viewer with a `yield` lease is a contender for
the latest client, as a TUI client is. The viewer is the process that opened
the stream, so all its streams count as one, and every pane it shows follows.
Its `I` and `J` frames are its input, and an `A` frame says its window gained
focus. A click on a pane is not activity: send `A` for the focus-in of the
window only. When the viewer had activity after every TUI client of the
session, its `yield` leases size their panes as they do with no client, and
each TUI client draws those panes smaller in its own rectangles. Input at a
TUI client takes it back. Each side keeps it for one second after its own
last activity, so two people who type at the same time do not resize the
panes on each key. Only a caller that may act as the person contends: a
stream from a process inside a pane, or from a link the hub did not vouch
for, never does. Under `smallest` and `largest`, and while a client too old
for `window_size` is attached, a viewer does not contend.

While a viewer's lease sizes the pane, the pane takes the cell of that client:
`cell_width` and `cell_height`, or the last 8-byte `L` frame. The pixel size of
the pane (the `TIOCSWINSZ` pixels, and the answers to `CSI 14 t` and
`CSI 16 t`) then follows the lease. When a client attaches, the pane takes the
cell of that client again.

Leases resize a pane at most once every 100 ms. A lease that comes sooner
applies when the 100 ms end, and the pane takes the newest lease.

A lease lasts 30 seconds. To keep it, send the same `L` frame again every 10
seconds. A `yield` lease over the daemon socket of this machine is the
exception. It does not expire, and needs no renewal. It ends when the stream
closes. Over a host link, a `yield` lease expires as any other lease does. When the client sends no `L` frame for 30 seconds, the daemon
releases the lease within one more second. It then sends an `E` frame with
code `lease_expired`, and the pane goes back to the size that the clients
asked for. A new `L` frame sets the lease again.

The renewal bounds a lease that a lost client holds. A phone that drops off
the network sends nothing, and ssh and TCP can keep its connection open for
hours. A ping from the daemon does not find that sooner: its write goes into
the buffers of the proxy, ssh and TCP, and does not fail until they are full.
The stream itself ends when the connection closes, or when a write to the
client blocks for 10 seconds. Until then, the stream holds only its place in
the pane output. It never holds back the pane.

### pane-history

`pane-history` reads the history rows of a pane above the rows the caller
holds. A viewer that streams a pane gets 500 rows of history with the
snapshot. When the person scrolls to the top of those rows, the viewer asks
for the rows before them.

Each history row has an id. The id stays the same while output adds rows
below and the history drops rows above, and when the pane is resized. A clear
of the history removes the rows. The `H` frame of `stream-pane` gives the id of
the first history row of the snapshot.

```json
{"id": 1, "verb": "pane-history", "params": {"session": "work", "window": "build", "before": 10500, "count": 500}}
```

| Param | Type | Meaning |
| --- | --- | --- |
| `before` | int | The id of the oldest history row the caller holds. Required. |
| `count` | int | How many rows to return at most, 1 to 2000. The default is 500. |

The reply holds `rows`, the rows oldest first as bytes that print them, each
row ended by CR LF. A row that the next row continues runs to its last column
without CR LF. `first` is the id of the first row returned: ask before it for
the rows above. `count` is how many rows the reply holds, 0 when the caller
holds the oldest row already. `oldest` is the id of the oldest row of the
pane.

A pane whose emulator gives no row IDs gets no `H` frame. `pane-history` refuses it with `no_row_ids`.

### attach-presence

Give this connection the person's `human_nonce` without an attach. A phone
that only answers the Inbox uses it.

Params: `session` (optional). Without `session`, the nonce is for all
sessions.

Request:

```json
{"id": 1, "verb": "attach-presence"}
```

Response:

```json
{"id": 1, "result": {"type": "presence", "human_nonce": "294e0a278581acd0f07ff40561c52bf7", "client_id": "client-1791531791506586672"}}
```

`respond`, `reply-approval`, `answer-ask`, `dismiss-attention` and every other
verb that takes `human_nonce` accept this nonce. A presence made with
`session` acts only in that session, and a presence made with no session acts
in every session. See [Nonce scope](#nonce-scope). The other rules are the
same as for the nonce of an attach:

- The caller must be outside every pane of this daemon. Over a link, the
  stream must come on the link-human socket, so the hub must open it with
  `{"human":true}`. Otherwise the call fails with `forbidden`.
- A verb that uses the nonce must come over the same kind of connection: a
  local socket, a plain link or a link-human stream.
- When the kernel gives the process ids, the verb must come from the same
  process. All streams of one `tuios stdio-proxy` come from the same process,
  so a phone can send the nonce on any stream of that link.

The presence is not an attach. It does not change the session size, it does
not count as a client that shows or focuses a pane, and it gets no
broadcasts. So `request-approval` holds a prompt for the Inbox and does not
answer `viewed`. The connection continues to take verbs. The presence ends
when the connection closes, or when the connection calls
`restrict-connection`. A second call replaces the nonce.

Link capability: `list`. The verbs that use the nonce need their own
capability, for example `respond` for `reply-approval`.

### list-routes

List the addresses this machine has now. A phone asks after it connects and
keeps them as more routes to the same machine, so it can reach the machine from
another network. The phone still checks the ssh host key on every route.

Takes no params. Over a link it needs `list`.

```json
{"id": 1, "result": {"type": "route_list", "routes": [{"host": "studio.example.ts.net", "kind": "tailnet"}, {"host": "192.168.1.20", "kind": "lan"}]}}
```

`kind` is `tailnet`, `lan` or `public`. The list has at most three LAN
addresses and leaves out loopback and the interfaces of containers and VPNs.
`host` has no port: the ssh port is the one the phone already uses. An older
daemon answers `unknown_verb`.

### register-push

Register a phone's Web Push subscription. From then on, the daemon pushes
Inbox items to the phone. The phone needs no connection to tuios. Its push
service, or its UnifiedPush distributor, wakes it.

Params:

- `endpoint` (required): the push service's address for the phone. It must
  be `https`. It can be `http` only when its host is `localhost` or a
  loopback or private IP address, and `[notify.webpush] allow_insecure` is
  `true`. A loopback or private host, given as `localhost` or an IP address,
  needs `allow_insecure` also with `https`. A link-local, multicast or
  unspecified IP address is refused. The daemon checks a host name when it
  connects: it does not connect to an address that the endpoint could not
  name. A push does not follow a redirect.
- `p256dh` (required): the phone's public key, the uncompressed P-256 point
  (65 bytes, first byte `0x04`), base64url. Padding is optional.
- `auth` (required): the phone's authentication secret, 16 bytes, base64url.
- `device` (required): a name for the phone, 1 to 64 bytes of printable
  text. A second call with the same name replaces the phone. Over a link,
  a call with the name of a registered phone fails with `forbidden`.
- `kinds` (optional): the Inbox kinds to push. The default is `approval`,
  `plan`, `ask` and `question`.
- `human_nonce` (required): the nonce of an attach, or of an
  [attach-presence](#attach-presence) made with no session, from the same
  process.

Request:

```json
{"id": 1, "verb": "register-push", "params": {"endpoint": "https://push.example.net/s/abc", "p256dh": "BKZ91bcH6n7KanE3PpyzUohdcLmK8Nze7jWdSbKRc9I4ZnFUdH6u_p5rNRnpzq_6CCKbzDwOprt1CjQPXjNbY04", "auth": "GT7vKYlZkqz3Qw7cTswShg", "device": "pixel", "human_nonce": "294e0a278581acd0f07ff40561c52bf7"}}
```

Response:

```json
{"id": 1, "result": {"type": "push_registered", "device": "pixel", "kinds": ["approval", "plan", "ask", "question"], "replaced": false, "vapid_public_key": "BCM4cML1lw6X1BHn3-nOS6-QtjYUql5FDx-etpdO8RHCTTipUMWpGY46YBB4bLwbc31yGx_O9LQVABj-B0Dqvp0", "machine": "studio"}}
```

`vapid_public_key` is the daemon's VAPID public key (RFC 8292), the
uncompressed P-256 point, base64url. A phone that subscribes through a push
service that takes an application server key gives it this key. Get it first
with [list-push](#list-push). The daemon makes the key once and keeps it in
the state directory, at `push/vapid.pem`, with mode 600. The phones are in
`push/subscriptions.json`, with mode 600.

Who may call it:

- Only the person. A missing nonce, a nonce that does not verify, and any
  call from a process inside a pane fail with `not_human`.
- A phone gets the Inbox of every session, so it is an act in no one
  session (see [Nonce scope](#nonce-scope)). A presence made for one
  session covers only that session. With such a nonce, `register-push`,
  `list-push` and `remove-push` fail with `not_human`, and the message says
  the nonce is for another session.
- Over a link, the link needs the `respond` capability. Without it the call
  fails with `forbidden`. A link can not replace a registered phone.
- A restricted connection cannot call it.

Each registration opens an Inbox item of kind `errored`, with no session,
named `phone NAME`. Its summary says who registered the phone (this machine,
or the link from a named machine) and whether it replaced a phone of that
name. A `remove-push` over a link opens the same item. A `remove-push` on
this machine closes it.

At most 16 phones. A bad endpoint or key fails with `invalid_params`.

#### What the phone gets

Each push is one HTTP `POST` to `endpoint` with these headers:

| Header | Value |
| --- | --- |
| `Content-Encoding` | `aes128gcm` |
| `Content-Type` | `application/octet-stream` |
| `TTL` | `3600` for the open and the close of `approval`, `plan`, `ask` and `question`, else `120` |
| `Urgency` | `high` for an open of `approval`, `plan`, `ask` or `question`, else `normal` |
| `Topic` | 32 base64url characters, the same for the open and the close of one item. A push service that holds an open replaces it with the close. |
| `Authorization` | `vapid t=JWT, k=VAPID_PUBLIC_KEY` |

The JWT is ES256, with the claims `aud` (the endpoint's origin), `exp` (12
hours from the send) and `sub` (`[notify.webpush] subject`, by default
`https://tuios.dev/push`). The push service reads the JWT, so the default
`sub` names no machine.

The TTL of an item that waits for the person is one hour. The item stays
answerable while it is open, often after the hook's hold ends, and a phone
that sleeps can get a push some minutes late. A stale open does not outlive
its item: the close has the same `Topic` and the same TTL, and a push
service that still holds the open replaces it with the close.

The body is encrypted for the phone by RFC 8291, as one record of the
`aes128gcm` content coding (RFC 8188). The body is:

```
salt (16 bytes) | rs (4 bytes, big endian, 4096) | idlen (1 byte, 65) | keyid (65 bytes) | ciphertext
```

`keyid` is the sender's one-time public key, `as_public`, an uncompressed
P-256 point. The phone keeps `ua_private` (its private key), `ua_public` (the
`p256dh` it registered) and `auth_secret`. To decrypt, with HMAC-SHA-256 as
`HMAC(key, data)`:

1. `ecdh_secret = ECDH(ua_private, as_public)`, the 32-byte x coordinate.
2. `PRK_key = HMAC(auth_secret, ecdh_secret)`.
3. `IKM = HMAC(PRK_key, "WebPush: info" || 0x00 || ua_public || as_public || 0x01)`.
4. `PRK = HMAC(salt, IKM)`.
5. `CEK = HMAC(PRK, "Content-Encoding: aes128gcm" || 0x00 || 0x01)`, first 16 bytes.
6. `NONCE = HMAC(PRK, "Content-Encoding: nonce" || 0x00 || 0x01)`, first 12 bytes.
7. Decrypt `ciphertext` with AES-128-GCM, key `CEK`, nonce `NONCE`, no
   associated data. The 16-byte tag is at the end.
8. Remove the zero bytes at the end, then the `0x02` before them, which
   marks the last record. tuios pads the JSON with zero bytes up to 256,
   512, 1024, 2048 or 3072 bytes, the smallest that holds it, so the length
   of a push tells little about its text.

Steps 2 and 3 are HKDF (RFC 5869) with `auth_secret` as the salt. Steps 4 to
6 are HKDF with `salt` as the salt. The ntfy UnifiedPush distributor gives
the body to the app base64-encoded.

The plain text is JSON, at most 3 KiB, with no HTML escapes:

```json
{"v":1,"type":"open","id":"1","kind":"approval","session":"demo","window":"f9ab67c1-6226-4335-8c7e-ea784574a3ef","harness":"claude-code","name":"Terminal f9ab67c1","summary":"approve Bash: npm test","request_id":"69a569a6ab65115e","options":["once","deny"],"machine":"studio"}
```

| Field | What it is |
| --- | --- |
| `v` | `1`. A change that breaks a reader gets a new number. |
| `type` | `open` or `close`. |
| `id` | The Inbox item's id. A `close` has the id of its `open`. |
| `kind` | The Inbox kind. |
| `session`, `window` | The pane the item is about. |
| `host` | The linked machine the item is on, empty for this one. |
| `harness`, `name`, `summary` | What the Inbox row shows. |
| `risk` | The risk rules the call matched, as the Inbox item has them. |
| `request_id`, `options` | A held prompt's request and its answers, for `reply-approval`. |
| `held_edit` | `true` when the held request is an edit. An allow needs its `edit_sha`, so a phone offers no allow without the change on the screen. |
| `machine` | The name of the machine that sent the push. |
| `truncated` | `true` when text was cut to fit 3 KiB. |
| `prompt_id`, `question`, `choices`, `actions` | Set when a rule reads an answerable prompt on the pane, on an `approval` with no held request or a `question`: the `prompt_id` that [respond](#respond) takes, the prompt line (at most 200 bytes), the numbered options as `{"n": 1, "label": "Yes"}` (respond `choose` with value `n`), and the answers respond takes. A phone answers without a fetch. |
| `question` | On an `ask`, also the question, at most 200 bytes. |
| `plan_head` | On a held `plan`, the first line of the plan that has text, without heading marks, at most 200 bytes. The whole plan is served by [get-approval](#get-approval). |

An empty field is left out. A payload that does not fit 3 KiB is cut, not
dropped: first the `summary`, then the `risk`, then each text field. The
`id`, `request_id`, `options` and `prompt_id` are never cut, because an
answer gives them back. `question` and `plan_head` are cut with the summary. A `close` carries only `v`, `type`, `id`, `kind`,
`session`, `window`, `host` and `machine`.

The daemon sends an `open` when an item opens. It sends the `open` again,
with the same `id`, when the item gets a held prompt, or loses one: then
`request_id`, `options`, `risk`, `prompt_id` or `plan_head` change. A phone replaces the notification
with the same `id`. It sends a `close` when the item closes, also when you
answer it at the desk. A phone that does not know the `id` ignores the close.

Delivery never blocks the daemon. Each phone has its own queue. A push that
gets no answer, `429` or a `5xx` is tried again after 1, 4 and 15 seconds.
When the push service answers `404` or `410`, the daemon removes the phone,
logs it, and opens the Inbox item `phone NAME` to say so.
With `[notify.webpush] content_free = true`, the plain text is only
`{"v":1,"type":"open","id":"7","content_free":true,"count":2}`: `count`
is how many open items of the phone's kinds were pushed, left out at zero. No
kind, name, machine or text. The headers do not change.

`[notify] enabled = false` stops the opens. A close still goes, so a phone
can remove what it shows. `max_per_hour` limits the opens to each phone. An
item from another machine is not pushed: that machine pushes to its own
phones.

Link capability: `respond`.


### layout-tree

Read the BSP tree of a workspace. A client that draws the panes itself, such
as a desktop app, reads the layout here, and writes it with
`set-layout-tree`.

Params: `session`, `workspace` (default: the current one).

```json
{"result": {"type": "layout_tree", "session": "work", "workspace": 1, "version": 42, "tree": {"root": {"window_id": 0, "split_type": 1, "split_ratio": 0.5, "left": {"window_id": 1, "split_type": 0, "split_ratio": 0}, "right": {"window_id": 2, "split_type": 0, "split_ratio": 0}}, "auto_scheme": 0, "default_ratio": 0.5}, "leaves": {"1": "3f2a9c1e", "2": "8b1d0c44"}, "workspaces": {"3f2a9c1e": 1, "8b1d0c44": 1}}}
```

- `tree` is `null` when the workspace has no tree. A leaf is a node with no
  children. Its `window_id` is a number of the session.
- `leaves` gives the window id of each leaf number.
- `workspaces` gives the workspace of each window of the session.
- `mode` is the layout of the workspace: `bsp`, `master-stack` or
  `scrolling`. It is empty when no client has set one.
- `tiling` is false when every pane floats.
- `box` is the cells the panes are laid out in: `x`, `y`, `w` and `h`.
- `gap` is the cells kept between panes.
- `master` is the master-stack shape and splits the workspace holds:
  `position`, `count`, `no_grid`, `ratio`, `stack_ratio` and `splits`. A
  missing key means the default.
- `scroll` is the scrolling strip: `columns`, `viewport_x` and
  `column_width`.
- `z` gives the place of each window of the workspace in the stacking order,
  and `unplaced` names the windows no client has placed.

The event `layout-changed` tells a subscriber when to read again.

### set-layout-tree

Replace the BSP tree of a workspace. The daemon applies the tree as it applies
a tree from an attached client, and every attached client takes it. When the
tree changed, `layout-changed` fires for the workspace.

Params: `session`, `workspace` (default: the current one), `tree` (as
`layout-tree` returns it, `null` to remove it), `leaves` (the window id of each
leaf number in `tree`). The leaf numbers are the caller's own. A leaf whose
window is gone, or named twice, is dropped.

```json
{"result": {"type": "layout_tree_set", "session": "work", "workspace": 1, "changed": true}}
```

Errors: `invalid_params` for a tree that is too large or deep, or a workspace
out of range.

### set-layout-state

Set the rest of the layout of a workspace. Every attached client lays the
workspace out again. When something changed, `layout-changed` fires for the
workspace. A param that is left out is not changed.

Params: `session`, `workspace` (default: the current one), `mode` (`bsp`,
`master-stack` or `scrolling`), `tiling`, `master_ratio`, `stack_ratio`,
`master_splits`, `master_position`, `master_count`, `scroll_columns` (as
`layout-tree` returns them), `viewport_x` (the current workspace only),
`order` (window ids in the order the master-stack layout takes them) and
`windows` (each `window`, `x`, `y`, `width`, `height` in the cells of the box,
and `floating`).

```json
{"result": {"type": "layout_state_set", "session": "work", "workspace": 1, "changed": true}}
```

Errors: `invalid_params` for a mode, position, count or ratio out of range, a
window that is not on the workspace, or a rectangle with no area.

### list-push

List the phones that [register-push](#register-push) registered, and the
daemon's VAPID public key. Params: `human_nonce` (required). The rules are
those of `register-push`.

Response:

```json
{"id": 1, "result": {"type": "push_devices", "devices": [{"device": "pixel", "kinds": ["approval", "plan", "ask", "question"], "service": "https://push.example.net", "created": 1791543122, "last_ok": 1791543130}], "vapid_public_key": "BCM4cML1lw6X1BHn3-nOS6-QtjYUql5FDx-etpdO8RHCTTipUMWpGY46YBB4bLwbc31yGx_O9LQVABj-B0Dqvp0", "machine": "studio"}}
```

`service` is the endpoint's origin only. The full endpoint lets anyone send
to the phone, so no verb shows it. `last_error` says why the last push
failed.

Link capability: `respond`.

### remove-push

Remove a phone. Params: `device` (required), `human_nonce` (required). The
rules are those of `register-push`. A name that is not registered fails with
`invalid_params`, and the hint lists the names.

Response:

```json
{"id": 1, "result": {"type": "push_removed", "device": "pixel", "removed": true}}
```

Link capability: `respond`.

### capture-pane

Capture a pane's content, rendered from the daemon side terminal emulator.

Params:

- `session` (optional), `window` (optional).
- `source` (optional): `visible` (the viewport, the default), `recent`
  (viewport plus scrollback) or `last-command-output` (what the last finished
  command printed, read between its shell's OSC 133 marks; see [run](#run)).
  Any other value is rejected with `invalid_params`; the hint names the
  accepted set. `last-command-output` is plain text, so `styled`, `ansi` and
  `resolved` are refused with it; its result adds `cmdline`, `exit_code`
  (omitted when the shell sent none), `command_seq` and `truncated`, and it
  fails with `no_shell_integration` when no command has finished under the
  marks.
- `styled` (optional bool): include ANSI styling escape sequences. Default is
  plain text.
- `scrollback` (optional bool): alias for `source: "recent"`.
- `ansi` (optional bool): alias for `styled`.
- `resolved` (optional bool): rewrite ANSI index colours to 24-bit RGB so the
  capture matches what a themed client paints. Index colours are the SGR forms
  `30-37`/`90-97` (foreground), `40-47`/`100-107` (background) and
  `38;5;n`/`48;5;n`; each maps through the palette when it names one of the
  theme's sixteen, and otherwise through the fixed formulas of the standard
  256-colour cube (indices 16-231) and grey ramp (232-255), which every
  consumer draws identically. True colour (`38;2;r;g;b`) passes through
  untouched, as does any parameter that is not a plain integer: a colon-coded
  sub-parameter such as `4:3` (curly underline) travels verbatim instead of
  being flattened into another attribute. Asking for `resolved` implies
  styling, so the reply reports `styled: true`. Default is `false`.
- `palette` (optional []string): the 16 hex colours (`#rrggbb`) a client's
  theme paints indices 0-15 with, used by a `resolved` capture. When present it
  must have exactly 16 entries; anything else is rejected with
  `invalid_params`. Absent, `resolved` falls back to the xterm defaults.
- `lines` (optional int): when greater than zero and no region is given, keep
  only the last N lines.
- `start`, `end` (optional ints): a 1 based inclusive line region. When set, the
  region wins over `lines`.
- `unwrap` (optional bool): join the rows the terminal wrapped because a line
  was longer than the pane, so each line comes back as the program wrote it. A
  row that ends with a newline stays a line of its own. `lines`, `start` and
  `end` then count the joined lines. The result adds `unwrapped: true`.
- `trim` (optional bool): drop the blank lines at the end of the capture. The
  result adds `trimmed: true`.

A daemon from v0.8.0 on that does not know `unwrap` or `trim` refuses the
call with `invalid_params`, and its hint names the parameter. A daemon older
than v0.8.0 ignores them and omits `unwrapped` and `trimmed`.

Request:

```json
{"verb": "capture-pane", "params": {"session": "work", "source": "recent", "lines": 20}}
```

Response:

```json
{"result": {"type": "pane_content", "source": "recent", "styled": false, "resolved": false, "content": "...",
  "history_rows": 1840, "revision": 902113, "boot_id": "9f2c41d07a3e8b65"}}
```

A `visible` or `recent` capture also reports these fields:

- `history_rows` is the number of scrollback lines above the screen. A
  `recent` capture holds these lines and then the screen. So a reader that
  asked for N lines has older lines to load when N is less than
  `history_rows` plus the screen rows.
- `revision` grows each time the pane's content can change. Output that
  reaches the emulator moves it, and so does a resize. Two captures of one
  source and one style with the same `revision` have the same content, so a
  reader can skip a grid it already has.
- `boot_id` names the daemon start. `revision` counts from 0 again when the
  daemon restarts. Compare two revisions only when their `boot_id` is the
  same.

The content and the two numbers are read under one lock, so the revision is
the one the content was taken at. `list-windows` reports `history_rows` and
`revision` for every window, so a reader can check many panes with one call.

The reply echoes `resolved` so a consumer can tell whether the capture it
received was rewritten. Without `resolved`, a `styled` capture emits the
colours exactly as the guest sent them: a program that draws with SGR `31`
comes back as `\x1b[31m`, and the consumer resolves that index against its
own palette. That is the intended contract: appearance is client-owned and
the daemon has no theme. `resolved` exists for consumers that render the
capture verbatim and therefore need the colours already resolved; it takes
the palette explicitly so the daemon still knows nothing about themes.

```json
{"verb": "capture-pane", "params": {"session": "work", "source": "visible", "styled": true, "resolved": true, "palette": ["#45475a", "#f38ba8", "#a6e3a1", "#f9e2af", "#89b4fa", "#f5c2e7", "#94e2d5", "#bac2de", "#585b70", "#f38ba8", "#a6e3a1", "#f9e2af", "#89b4fa", "#f5c2e7", "#94e2d5", "#a6adc8"]}}
```

Content is physical rows, not logical lines: a line longer than the pane width
was wrapped by the emulator and comes back as several rows, so `lines`, `start`
and `end` count wrapped rows. There is no unwrapped capture. Earlier builds
documented a reserved `recent-unwrapped` source that was accepted but behaved
exactly like `recent`; it is now rejected rather than silently ignored, because
the emulator does not record which rows are continuations and unwrapping them
would mean guessing. A caller that needs logical lines should widen the pane
with `resize` before capturing.

### search-panes

Find text in the history and the screen of every pane on this machine.

Params: `query` (required, at most 512 bytes), `regex` (bool, default false:
`query` is literal text), `case` (`smart`, the default, ignores case unless
the query has a capital letter; `sensitive`; `insensitive`), `sessions`
(list, default every session), `max` (default 200, at most 1000), `per_pane`
(default 20, at most 200). A pattern is a Go regular expression, which runs in
linear time. A pattern that matches an empty line is `invalid_params`.

```json
{"verb": "search-panes", "params": {"query": "panic:"}}
```

```json
{"result": {
  "matches": [
    {"session": "work", "window": "7e02...", "name": "build", "workspace": 1,
     "row": 812, "text": "panic: runtime error", "start": 0, "end": 6,
     "age_rows": 30}
  ],
  "panes_searched": 4,
  "truncated": false
}}
```

`row` counts the pane's history rows from the top, then its screen rows: row
`history_rows` is the top row of the screen. `age_rows` is how many rows the
row is above the bottom of the screen. `text` is the row, cut to 400
characters around the match, and `start` and `end` are the first match's
character offsets in `text`. In each pane the newest match comes first, and
the pane with the newest output comes first. Each pane gets 50 ms. `truncated`
is true when `max` or `per_pane` cut the matches, or when a pane took longer.

A restricted connection under scope own may not call it. Over a link it needs
`list`.

### command-history

The commands that shells in panes on this machine ran, newest first. Only a
shell that sends OSC 133 marks reports its commands (see [run](#run)). A pane
keeps its last 200 finished commands. A command that ran again in the same
pane is listed once, at its newest run.

Params: `session` and `window` (both optional; without either, every pane),
`limit` (default 200, at most 2000), `query` (only the commands whose text
holds it; smart case, as for `search-panes`).

```json
{"result": {"commands": [
  {"session": "work", "window": "7e02...", "name": "build", "seq": 41,
   "cmdline": "go test ./...", "exit": 1, "at": 1791712193354,
   "duration_ms": 8120, "cwd": "/home/me/src/api", "row": 790}
]}}
```

`seq` is the pane's `command_seq` when the command finished. `cmdline` is cut
to 512 bytes, with likely secrets masked. `exit` is null when the shell sent
no status. `at` is when the command started, in Unix milliseconds. `cwd` is
the folder the shell last reported over OSC 7 when the command started, empty
when it never reported one. `row` is the history row of the command's prompt,
numbered as in `search-panes`, and -1 when the prompt has left the history.

### list-ports

The TCP ports that processes in panes on this machine listen on. A pane's
processes are its program and every process under it. A process that left the
pane's process tree, such as a daemon that detached, is not listed.

Params: `session` (optional; default every session).

```json
{"result": {"supported": true, "ports": [
  {"session": "api-feat", "window": "7e02...", "port": 5173,
   "addr": "127.0.0.1", "pid": 41234, "comm": "node",
   "worktree": "/home/me/.local/share/tuios/worktrees/api/feat"}
]}}
```

On Linux the daemon reads `/proc/net/tcp`, `/proc/net/tcp6` and each
process's open files. On macOS it runs `lsof` for the panes' processes, with a
1 second limit. Elsewhere `supported` is false and `ports` is empty. `addr` is
the address the socket listens on (`0.0.0.0` or `::` for every address).
`worktree` is the session's worktree folder, empty for a session that is not a
worktree session. An answer can be up to 1 second old.

Over a link it needs `list`.

### Which pane started a pane

When a process in a pane calls `new-window`, `split-window`, `start-agent`,
`fan` or `new-worktree`, each pane the call makes records the caller's pane as
`started_by`, `{"session": "work", "window": "7e02..."}`. The daemon finds the
caller's pane the way pane grants do, from the kernel's record of its pid. A
call from outside every pane, or over a link, records nothing. `list-windows`,
`get-window` and `list-agents` show it, and it is saved with the session. A
session rename updates it.

### screenshot

Render a window to a styled image file. The picture is drawn from the pane's
own cells, so colors, styles and OSC 8 links are exact, and the window chrome
in it is drawn by the renderer rather than scraped off a client's border. It
runs daemon side for the reason `capture-pane` does, so it answers on a
detached session with nobody attached.

Params:

- `session` (optional), `window` (optional).
- `format` (optional): `png` (the default), `svg`, `ansi`, `html` or `txt`.
  Any other value is rejected with `invalid_params`.
- `frame` (optional): `window` (the default), `plain` or `none`. `ansi` and
  `txt` are frameless whatever this says.
- `theme` (optional): render in this theme instead of the session's. Indexed
  and basic cells re map cleanly; truecolor cells, which is most modern TUI
  output, are unchanged by it.
- `scrollback` (optional bool): put the pane's history above the screen.
- `lines` (optional int): bound the history to the last N rows. Needs
  `scrollback`.
- `cursor` (optional bool): draw the cursor cell.
- `out` (optional): write here instead of generating a name under
  `screenshot.directory`.

Everything else about the picture comes from the `screenshot.*` options.

Request:

```json
{"verb": "screenshot", "params": {"session": "work", "window": "build", "format": "svg"}}
```

Response:

```json
{"result": {"type": "screenshot", "path": "/home/u/Pictures/tuios/tuios-build-2026-08-25-204003.svg",
            "host": "daemon", "format": "svg", "cols": 78, "rows": 22, "bytes": 2407, "warnings": []}}
```

The verb always writes a file and returns its path. There is no bytes in the
envelope route: the protocol is line delimited JSON, a scrollback PNG is
megabytes, and a second delivery path is a second set of bugs. `host` names the
machine the path is on, so a script never has to assume; a CLI reaching the
daemon over its unix socket is on that machine by construction.

`warnings` is always present and empty when there is nothing to say. The one
that matters is the no theme case: tuios can never read the host terminal's
palette, so a session with no theme set renders basic and indexed colors in the
xterm reference defaults and says so. Truecolor cells are exact regardless, and
`theme` re renders in any installed palette.

A screenshot cannot contain kitty images a pane is displaying. Those are host
side placements, not cells; the capture shows whatever cells sit under them.

Region and full screen captures are not verbs. They need a viewport, a layout
and composed chrome, which only an attached client has, and they are reached
from capture mode in the TUI.

### resize

Resize a window's PTY.

Params: `session` (optional), `window` (optional), `width` (required, positive),
`height` (required, positive).

Request:

```json
{"verb": "resize", "params": {"session": "work", "width": 100, "height": 40}}
```

Response:

```json
{"result": {"type": "resized", "width": 100, "height": 40}}
```

### kill-session

Terminate a session and everything in it.

Params: `session` (required).

Request:

```json
{"verb": "kill-session", "params": {"session": "work"}}
```

Response:

```json
{"result": {"type": "ok"}}
```

### set-session-space

File a session under a space, a named group of related sessions, or take it out of any. A space is only a label on its sessions: it has no record of its own, exists while at least one session is in it, and is saved and restored with each session. `list-sessions` carries `space` on every session that is in one.

Params: `session` (the most recently active when omitted), `space`, `global`. An empty or omitted `space` takes the session out of any space.

`global` sets or clears the session's global mark. `true` marks the session global and takes it out of its space. With a `space` as well, it is refused with `invalid_params`. `false` takes the mark off before the space is set, so one call can move a global session into a space. An omitted `global` leaves the mark as it is.

```json
{"verb": "set-session-space", "params": {"session": "work", "global": true}}
```

Request:

```json
{"verb": "set-session-space", "params": {"session": "work", "space": "payments"}}
```

Response:

```json
{"result": {"type": "session_space_set", "session": "work", "space": "payments", "global": false}}
```

Surrounding whitespace is trimmed first. A space name then follows the session name rules and is at most 64 bytes. Any other is refused with `invalid_params` on `space`. A global session cannot be in a space, so filing one without `global: false` is refused with `invalid_params` (`a global session cannot be in a space`) and nothing changes. `new-session` takes the same `space` param, refused the same way, and files the session as it is made, so it never exists in no space. Its result echoes `space`. Only these two verbs write a session's space: a client's state sync never moves it. A pane needs the `admin` grant, and over a link the verb needs `write`.

### set-session-order

Put the sessions in an order. The daemon keeps one order for all its clients: `list-sessions` is sorted by it, so the sidebar, go-to and `tuios ls` list the sessions the same way on every client, and it is saved and restored with the sessions. Moving a session on the sidebar sends this verb. The daemon tells every listing client at once, without waiting for the listing's next look. `list-sessions` carries `rank` (1 first) on every session the order places.

Params: `order` (required), the session names in their new order. Every name must be a live session, or nothing changes and the call is refused with `session_not_found`. Repeats are dropped. A session the list leaves out, and one made later, goes after the named ones in creation order. `skip_missing` leaves out a name that is no live session instead, and the result lists it under `missing`. The sidebar sets it, since another client may have ended a session it drew.

Request:

```json
{"verb": "set-session-order", "params": {"order": ["work", "notes"]}}
```

Response:

```json
{"result": {"type": "session_order_set", "order": ["work", "notes", "scratch"]}}
```

`order` in the result is every session, in the order the daemon lists them now. Only this verb writes a session's rank: a client's state sync never moves it. A pane needs the `admin` grant, and over a link the verb needs `write`.

### new-worktree

Create a git worktree of a repository and a session in it. The worktree goes
where the daemon's `[worktree] path` template puts it (see
[Where worktrees go](CONFIGURATION.md#where-worktrees-go)), by default under
`$XDG_DATA_HOME/tuios/worktrees/<repo>/<branch>`, and the session is
named `<repo>-<branch>` with every slash in the branch turned into a hyphen. A
branch that does not exist is created from `base`, or from HEAD. A template
that does not render is refused with `internal`, and nothing is created.

Params: `repo` (a directory inside the repository, required unless
`repo_url` is passed), `branch` (required), `base`, `name`, `command` (argv
for the first window instead of a shell), `repo_url`, `repos_root`, `clone`.

`repo_url` names the repository by its origin URL, for a caller on another
machine where a path means nothing. The daemon finds its own checkout whose
origin is the same repository, after folding the spellings git accepts for one
remote (`https://github.com/o/r`, `git@github.com:o/r.git` and
`ssh://git@github.com/o/r` are one repository). It looks under `repos_root`
(absolute, or `~/` for the daemon's home) three levels deep, or when that is
omitted under `~/src`, `~/dev`, `~/code`, `~/projects`, `~/repos`, `~/git`,
`~/work`, `~/go/src`, the home itself one level deep, and
`$XDG_DATA_HOME/tuios/repos`. Two checkouts of one origin are refused with
`invalid_params`, the hint listing both, and none is `repo_not_found`. With
`clone`, none is cloned into `repos_root` or `$XDG_DATA_HOME/tuios/repos`. A
clone fetches only `https`, `ssh` and `git` URLs, or `user@host:path`: a local
path, a `file` URL, a transport helper such as `ext::` or anything starting
with a hyphen is refused before git runs, and git runs with
`GIT_ALLOW_PROTOCOL=https:ssh:git`, no terminal prompt and ssh in batch mode.
The result carries `cloned: true`.

Request:

```json
{"verb": "new-worktree", "params": {"repo": "/src/api", "branch": "feat/retry", "base": "main", "command": ["claude"]}}
{"verb": "new-worktree", "params": {"repo_url": "git@github.com:acme/api.git", "repos_root": "~/src", "branch": "feat/retry"}}
```

Response:

```json
{"result": {"type": "worktree_created", "session": "api-feat-retry", "repo": "api", "repo_root": "/src/api",
 "branch": "feat/retry", "created_branch": true, "path": "/home/u/.local/share/tuios/worktrees/api/feat-retry",
 "window_id": "...", "pty_id": "..."}}
```

When the worktree is inside the repository and git does not ignore it, the
result carries `warning`, a sentence that names the folder to ignore. The
worktree and session are made all the same.

An `after-new-worktree` hook runs in the worktree before the first window
starts, and the verb waits for it (60 seconds at most). When it fails, the
worktree, the session and the first window are kept, and the result carries
`hook_error`: the exit code and the last lines of the hook's stderr. `fan`
puts the same field on each session it lists. See [HOOKS.md](HOOKS.md).

A session whose first window starts inside a worktree made by hand is recorded
the same way, by reading the directory. `list-sessions` carries the record as
`worktree` on the session, and it is what the rail groups by.

### list-worktrees

List the sessions whose directory is a git worktree. A session in the
repository's main checkout reads as a row with `main` true. No worktree verb
acts on such a row.

Params: `repo` (filter by repository name), `group` (filter by fan-out stem),
`changes` (run git in each and report `changes`, `ahead`, `merged` and
`merged_into`; off by default).

Request:

```json
{"verb": "list-worktrees", "params": {"changes": true}}
```

Response:

```json
{"result": {"type": "worktree_list", "total": 1, "worktrees": [
  {"session": "api-feat-retry", "repo": "api", "repo_root": "/src/api", "branch": "feat/retry",
   "path": "/home/u/.local/share/tuios/worktrees/api/feat-retry", "base": "main", "group": "",
   "managed": true, "gone": false, "main": false, "state": "working", "harness": "claude-code", "windows": 1,
   "attached": false, "prompt_status": "", "prompt_note": "", "changes": 3, "ahead": 1,
   "merged": false}]}}
```

`merged` is true when the branch has changes of its own and its base already
holds them. A merge commit, a fast-forward, a rebase and a squash all count.
The daemon checks `base`, then the upstream of `base` when it has one, as git
last fetched it. It never fetches. `merged_into` names the ref, and is present
only when `merged` is true. With no `base`, the daemon checks the branch the
main checkout has checked out.

When the base does not hold the branch tip, the branch must change something
against its merge base with the base. A commit and its revert change nothing,
so they are not merged. Then `git merge-tree --write-tree` must give the tree
of the base itself. It runs with a temporary object directory, so the
repository gains no objects.

When the base holds the branch tip, the branch's reflog decides. The branch is
merged when an entry made a commit that the tip holds and `start_commit` does
not. A branch that only fast-forwarded to commits of its base is not merged. A
branch with no reflog is not merged. The answer is cached per branch tip and
base tip.

`gone` is true when the worktree directory no longer exists. The session is
kept, so what its agent printed can still be read. `state` is the agent state
rolled up over the session's windows.

### remove-worktree

Remove a worktree session's worktree with `git worktree remove`, and kill the
session. Uncommitted changes are refused with `worktree_dirty` unless `stash`
moves them into the repository's stash as `tuios: <branch>` or `force` discards
them. `force` is the only option that discards work. The branch is never
deleted, and the daemon never runs `git worktree prune`.

Params: `session` (required), `stash`, `force`, `keep_session`.

Request:

```json
{"verb": "remove-worktree", "params": {"session": "api-feat-retry", "stash": true}}
```

Response:

```json
{"result": {"type": "worktree_removed", "session": "api-feat-retry", "branch": "feat/retry",
 "path": "/home/u/.local/share/tuios/worktrees/api/feat-retry", "repo": "api", "changes": 3,
 "stashed": true, "stash_message": "tuios: feat/retry", "discarded": false, "session_killed": true, "branch_kept": true}}
```

### fan

Fan one prompt out across several agents. Creates `count` worktrees and
sessions, starts the agent in each, and types the prompt into each agent once
it is ready to read: `idle` or `done`. An agent in `needs_input` is left for
the person to answer, and the prompt is typed after. `unknown` is not ready for
a harness whose manifest has an idle rule, which reaches `idle` from its prompt
box or title (see Changes to existing verbs); if it never does, the prompt is
left `not_sent` when the wait ends, and `prompt_note` says to send it with
`send-text`. The prompt goes in as one paste and is submitted with the
harness's submit key, a carriage return for every bundled harness (see Changes
to existing verbs). The agent then has five seconds to
show it took the prompt, the same check `ask-agent` makes. The verb returns as
soon as the sessions exist. `list-worktrees` reports `prompt_status` per
session: `pending`, `held`, `sent`, `not_sent` with a `prompt_note`, or
`stalled` with a `prompt_note` when the prompt was typed and the agent showed
no sign of taking it. A stalled prompt may still be in the agent's input box.
`held` is a prompt whose agent has not been ready for 30 seconds and is not on
`needs_input`: the Inbox holds a `question` for its pane saying it waits at a
screen tuios does not recognise, and the prompt is typed as soon as the agent
is ready. The question closes when the prompt is typed or given up on, or when
the pane's state changes. Once the prompt is typed, `prompt_ready_by` says on
what: `idle`, `done`, or `quiet` for `unknown` on a harness that cannot show
idle. The harness the daemon started counts from the start, before detection
has named the pane's harness.

A fan's sessions reach each other, so joining one is never implicit. A
`name` that is already a fan in the repository, or is being made by another
call at that moment, is `fan_exists` for every caller, the person included,
and nothing is made. To add attempts to a fan on purpose, pass `join` with a
session of that fan (`name` may then be omitted): the caller must reach that
session, which the person, a pane with `admin`, the fan's own panes and the
pane that started it do. Without `name`, the name fan makes from the prompt
moves on to a free one (`-2`, `-3`). A name can have only the letters A to Z
and a to z, the digits 0 to 9, and `/ . _ -`. Any other character is refused,
and the error names it. A refusal lists the fan's sessions only to a caller
that reaches them.

Each new fan gets a random `fan_id`. Its sessions save it, and a `join` copies
it. A fan's sessions are the ones with the same `group`, repository and
`fan_id`, so reach, `compare-fan`, `keep-fan` and `review-diff --against` go
by it. A fan made under a name while a fan of that name was saved and not
running, which `disable_auto_restore` allows, stays a fan of its own when
the saved one comes back, in any order and across restarts. Two records
from before the field have no `fan_id` and match by name. `list-worktrees`
rows, the `fan` reply and `compare-fan` carry `fan_id`.

An agent is one string, the way a person types it: a harness id or program
name, or any program, with its arguments after it (`"codex --model o5"`). It
is split into words the way a POSIX shell splits them, single and double
quotes and backslashes included, and exec'd directly; nothing is expanded or
substituted, and no shell runs. A path must be absolute. A program no manifest
recognises is ready only once it reports a state of its own.

Params: `count` (1 to 16; required unless `prompts` sets it), `agent` (one
agent for every session) or `agents` (a list, cycled across the sessions;
one of the two is required), `prompt` (one for every session) or `prompts`
(one per session, in order; `count` must equal its length when given), `repo`
(required unless `repo_url` is passed), `base`, `name` (branch stem),
`ready_timeout` (milliseconds, default 600000), `env` (an object of variable
names to values, on top of the daemon's environment; `PATH` in it is where the
programs are looked up), and `repo_url`, `repos_root` and `clone` as for
`new-worktree`. The result names the checkout used as `repo_root`.

`env` rules: at most 64 variables, a value at most 32 KiB and all of them at
most 256 KiB; a name is `[A-Za-z_][A-Za-z0-9_]*`; `TUIOS_` names, `TMUX` and
`TMUX_PANE` are refused with `invalid_params`, since tuios sets the first for
every pane and strips the others on purpose; a call from another machine (over
a link, or from a hosted pane) that passes `env` is refused with `forbidden`,
because its variables describe that machine. The variables go to the process
only: they are not logged, not saved, and a pane a restore brings back starts
with the daemon's environment. The `TUIOS_` variables and `TERM` are set after
them, so they cannot be overridden.

Each entry of `sessions` gains `agent` (the harness id, empty for a program no
manifest knows) and `command` (the argv as one line). The top-level `agent`,
`command` and `prompt` are the first session's. `warning` is as for
`new-worktree`, said once for the fan.

Request:

```json
{"verb": "fan", "params": {"count": 3, "agent": "claude", "prompt": "Add a retry to the client.", "repo": "/src/api"}}
```

Response:

```json
{"result": {"type": "fan_started", "group": "fan/add-retry-client", "repo": "api", "agent": "claude-code",
 "command": "claude", "prompt": "Add a retry to the client.", "total": 3, "sessions": [
  {"session": "api-fan-add-retry-client", "branch": "fan/add-retry-client", "path": "...", "window_id": "..."},
  {"session": "api-fan-add-retry-client-2", "branch": "fan/add-retry-client-2", "path": "...", "window_id": "..."},
  {"session": "api-fan-add-retry-client-3", "branch": "fan/add-retry-client-3", "path": "...", "window_id": "..."}]}}
```

### start-agent

Start an agent in a new pane of a session, and answer once it is ready for a
prompt, on the same evidence `fan` waits for: `idle` or `done`, from a report,
a hook, the screen or the title, with `unknown` counting only for a harness
that can never show idle. A pane on `needs_input` ends the wait at once with
`ready: false`, `outcome: "blocked"` and `blocked_by`, and is kept: whatever it
asks is the person's to answer, and the Inbox already shows it. A pane that is
not ready for 30 seconds gets the same Inbox question as a held `fan` prompt.
With `prompt`, the first prompt is typed once the agent is ready and checked
the way `fan` checks it.

The session `session` names is created when it does not exist. With no
`session`, the most recently active one is used, or a new one named after the
harness or program when there is none. The pane starts in `cwd`, or in the
main checkout of the repository `repo` or `repo_url` names (see
[new-worktree](#new-worktree) for `repo_url`, `repos_root` and `clone`), or
else in the caller's directory when the caller runs in a pane, or else in the
focused pane's directory. Passing `cwd` and a repository is
`invalid_params`. From another machine it is reached like every session verb,
with a host-qualified session, and names the repository by `repo_url`.

Params: `session`, `agent` (required, written as for `fan`), `args` (more
argv after the agent's own words), `name` (the window's name, which
`list-agents` shows and `-w` and `name:` take), `cwd`, `repo`, `repo_url`,
`repos_root`, `clone`, `workspace`, `focus` (default false), `prompt`,
`ready_timeout` (milliseconds, default 120000), `env` (the rules of `fan`),
`protocol` (`acp` or `codex`; see below).
The agent is checked before a clone, so a missing agent does not cost one. A
call that reaches the daemon
over a host link is refused with `forbidden` when it carries `env`, since the
variables describe the caller's machine. `tuios start-agent -s host:session`
therefore sends no `env` unless `--env` was passed, and the agent is looked up
on the far machine's `PATH`.

Response:

```json
{"result": {"type": "agent_started", "session": "work", "session_id": "...", "created_session": false,
 "window_id": "4be1c09a-...", "pty_id": "...", "workspace": 1, "name": "reviewer", "agent": "claude-code",
 "command": "claude", "cwd": "/src/api", "ready": true, "ready_by": "idle", "state": "idle",
 "outcome": "ready", "prompt_status": "sent"}}
```

`cloned` is true when the call cloned the repository.

`outcome` is `ready`, `blocked`, `timeout`, `window_closed` (the program
exited), `session_closed` or `shutdown`, and `reason` says in words why a pane
is not ready. `prompt_status` is `sent`, `stalled` or `not_sent` with a
`prompt_note`, and absent without `prompt`.

#### Headless agents: protocol

With `protocol`, the agent runs headless over a structured protocol instead of
in its own TUI, and the pane shows the conversation as a transcript:

- `acp` is the [Agent Client Protocol](https://agentclientprotocol.com),
  version 1: `initialize`, `session/new`, `session/prompt`, `session/cancel`,
  `session/update` and `session/request_permission`. `agent` is the agent's
  ACP command, such as `"opencode acp"`.
- `codex` is the Codex app-server protocol, its v2 core: `initialize` and
  `initialized`, `thread/start`, `turn/start`, `turn/interrupt`, the
  `item/*` and `turn/completed` notifications, and
  `item/commandExecution/requestApproval` and
  `item/fileChange/requestApproval`. A file change approval is never held
  for the Inbox, and its `grantRoot`, when set, is shown in the pane.
  `app-server` is added to the agent's
  words when neither they nor `args` name it, between the two, so `args` are
  the app-server's own.

The pane's process is this daemon's own binary, `tuios agent-proto --protocol
P --harness H -- <agent argv>`, and it execs the agent's argv directly, with
pipes for its stdin and stdout, in a session of its own with no controlling
terminal. It advertises no file system and no terminal capability, and answers
every request it does not handle (`fs/*`, `terminal/*`, MCP elicitations,
dynamic tool calls) with method not found, so the agent can do nothing
through tuios that it could not do in its own TUI. Everything it shows is
cleaned of escape sequences and control characters before it reaches the pane.

It reports the pane's state with `set-agent-state` under the harness the
manifest named, or the protocol: `idle` once the conversation is open,
`working` during a turn, `done` with the reply's first line, `errored` with
why, and `needs_input` with kind `approval` and the request's line when the
agent asks permission. The pane is ready on that report alone. A prompt from
`prompt`, `ask-agent` or `send-text` is typed into its prompt line and sent as
one turn.

A permission is shown in the pane with a number key per answer. When its line
is the whole request (see [request-approval](#request-approval): a command
with nothing the line leaves out, not a diff, an edit or input to a running
command), the pane program also holds it with `request-approval`, which a
protocol pane may do without `[agents.approvals]`. The first answer wins: a key
in the pane ends the hold by closing its connection, and a decision from the
Inbox answers the agent and is written into the pane. The Inbox offers `once`
and `deny` only, mapped to ACP's `allow_once` and `reject_once` or Codex's
`accept` and `decline`; the other answers, which allow more than the one call,
are the pane's. A digit answers only once the question has been on screen for
half a second, and a paste never answers. Ctrl+C in the pane cancels the turn
and answers the agent `cancelled` (Codex: `cancel`).

The result gains `protocol`, and `command` is the agent's command, not the pane
program's. `list-agents` shows `protocol` for the pane.

### review-diff

What the agent in a pane changed. The pane is `window` (default the focused
one) of `session`, and the repository is the session's worktree when the pane
is in it, else the repository holding the pane's directory; none is
`not_repo`, and so is a pane whose process runs on another machine. The
working state, committed or not, untracked files included and ignored files
left out, is written as a git tree through a temporary copy of the worktree's
index, so its index, its files and what the agent staged are not changed.
An untracked file larger than `[agents.checkpoints] max_untracked_mb` is left
out of the tree and never read; it is listed with status `U`, `skipped` true
and no counts or hunks. A tracked file is listed the same way, with its own
status, when one side of it is larger than 50 MB or has more than 2000000
lines, when the changed files together are larger than 512 MB, or when the two
sides take longer than 5 seconds to compare.
`skip_reason` says which limit it is past. Every git call of one diff together is bounded at 10 seconds (`git_failed`
past it). [AGENT_STATE.md](AGENT_STATE.md#reviewing-an-agents-changes) has the
whole contract.

Params: `session`, `window`, `base` (a ref; omit for the worktree's recorded
base, else the merge base with the upstream, else `HEAD`), `against` (another
session of the same fan: the two attempts diffed with each other; not with
`base` or `uncommitted`), `uncommitted` (only what is not committed, against
`HEAD`), `paths` (at most 256, relative, each taken literally), `context` (0
to 20, default 3), `index` (`unstaged` or `staged`; see below). A `base` that does not resolve, or reads as an option, is
`invalid_params`, and so is an `against` that is not another attempt of the
fan. A named or recorded base is taken through its merge base with `HEAD`.

`dir`, a folder on this machine, takes the place of `session` and `window`:
the diff is of the repository that holds it. It has no `notes`, and its
`session` and `window` are empty. It takes no `against` and no `index`. The
Files view reads its git marks this way. Only a caller on this machine may
give `dir`. A link is `forbidden`, and so is a pane without `admin`, which
names a pane of its session instead. A connection restricted to its own session
is `forbidden` too. A folder in no repository is
`not_repo`.

```json
{"verb": "review-diff", "params": {"session": "api-fan-retry-2"}}
```

```json
{"result": {"type": "review_diff", "session": "api-fan-retry-2", "window": "4be1c09a-...",
 "repo_root": "/src/api", "worktree": "/home/u/.local/share/tuios/worktrees/api/fan-retry-2",
 "base": "main", "base_sha": "1a760e8f...", "uncommitted": false, "tree_sha": "9d0c...",
 "files": [
  {"path": "api/retry.go", "status": "M", "added": 12, "removed": 1, "hunks": [
   {"header": "@@ -40,7 +40,19 @@ func Do(ctx context.Context", "old_start": 40, "old_lines": 7, "new_start": 40, "new_lines": 19,
    "lines": [{"op": "context", "old": 40, "new": 40, "text": "\tfor attempt := 0; ; attempt++ {"},
              {"op": "delete", "old": 41, "text": "\t\tif err := f(); err == nil {"},
              {"op": "add", "new": 41, "text": "\t\terr := f()"}]}]},
  {"path": "docs/retry.md", "status": "U", "added": 9, "removed": 0, "hunks": []}],
 "totals": {"files": 2, "added": 21, "removed": 1}, "truncated": false,
 "notes": [], "untrusted": true}}
```

`status` is `A`, `M`, `D`, `R` (with `old_path`) or `U` (untracked: new and
not yet added to git). A line's `op` is `context`, `add` or `delete`, with
`old` and `new` its numbers on each side, and `no_newline` on the last line
of a side without one. Past 400 files, 2 MiB of diff text, or 5000 lines in
one file, a file carries its counts with `truncated` and no hunks, and the
diff says `truncated`. A binary file has `binary` and counts only. With
`against`, `base` and `base_sha` are empty and `against` and `against_tree`
name the other attempt.

Every call finds the pane's notes again in the diff it read and returns them
as `notes`, as `review-note` lists them. The answer is marked `untrusted`: the
text is the repository's.

`index` reads the worktree's own index instead of a base. `unstaged` is the
index (written with `git write-tree`) against the working files, untracked
files included as `U`. `staged` is `HEAD` (the empty tree before the first
commit) against the index. `base` is then `index` or `HEAD`, `base_sha` is a
tree, and the result has `index`. It takes no `base`, `against` or
`uncommitted`. The notes are returned, and are not moved by an index diff. A
hunk's `header` and its `lines` are the same as `review-stage` reads them for
the same `index` and `context`.

`highlight` (default false) adds two fields to each line. `hl` is the
syntax colour: `[start, end, class]` runs in bytes of `text`, where `class`
is a number. The result's `classes` names the numbers in order (`plain`,
`keyword`, `type`, ...). `changed` is the `[start, end]` bytes of a removed
or added line that changed against the line it pairs with. Each field is
absent when it is empty. The old side and the new side of a hunk are each
coloured as one text. A truncated file, a binary file and a very large text
are not coloured.

A pane without `admin` reads its own session and fan group, and the session
`against` names must be in its reach too. Over a link it needs `write`, since
it returns file contents.

### review-stage

Stage or unstage a change in the worktree under a pane. Only the index
changes. The working files do not change. One call runs at a time in a
worktree.

Params: `session`, `window` (as for `review-diff`), `action` (`stage`,
`unstage` or `undo`), `path` (relative to the repository root), `hunk` (a
header exactly as `review-diff` returned it; omit for the whole file),
`lines` (indices into that hunk's `lines`; only added and removed lines
count; omit for the whole hunk), `context` (the context of that diff, default
3), `undo` (for `undo`), `human_nonce`.

- `stage` reads the `unstaged` diff of `path` again. A whole file is
  `git add -A`, which also stages a deletion or an untracked file. A hunk or
  lines become a patch applied with `git apply --cached`: an unselected
  added line is left out, and an unselected removed line stays.
- `unstage` reads the `staged` diff. A whole file is `git reset`, or a
  removal from the index before the first commit. A hunk or lines are the
  reverse: an unselected added line stays, and an unselected removed line is
  left out.
- A rename and its old path are staged together, and only whole, as is a
  binary file (`whole_file_only`). A hunk no longer in the diff is
  `hunk_changed`.
- Every result has `undo`: `entries`, the index entries of the paths touched
  before the call (`{path, mode, sha}`, or `{path, absent: true}`), and
  `after`, the same paths after it.
- `undo` takes that object. It is `index_changed` unless the index still
  holds `after`. Then it writes `entries` back with `git update-index`, and
  answers with `undo` swapped, so sending that back redoes the call.

```json
{"verb": "review-stage", "params": {"action": "stage", "session": "work",
 "path": "list.txt", "hunk": "@@ -8,5 +8,7 @@ seven", "lines": [4]}}
```

```json
{"result": {"type": "review_stage", "session": "work", "window": "ee773ef6-...",
 "worktree": "/src/repo", "path": "list.txt", "action": "stage",
 "undo": {"entries": [{"path": "list.txt", "mode": "100644", "sha": "e68fa666..."}],
          "after": [{"path": "list.txt", "mode": "100644", "sha": "e5dcefbe..."}]}}}
```

It is the person's tool: refused on a restricted connection, `admin` for a
pane, `write` over a link. A `human_nonce` that is given must be live. The
review overlay calls it with the keys `a`, `d`, `A`, `D` and `z`.

### review-revert

Take one hunk of a pane's diff against its base out of the working file, so
the file has the base's lines there again, and put it back. Only the working
file changes. The index does not change. One call runs at a time in a
worktree, as for `review-stage`.

Params: `session`, `window` (as for `review-diff`), `action` (`revert` or
`undo`), `path` (relative to the repository root), `hunk` (a header exactly
as `review-diff` returned it), `sum` (the digest of the hunk's lines),
`base` and `uncommitted` (as the diff was read), `context` (the context of
that diff, default 3), `id` (for `undo`), `human_nonce`.

- `revert` reads the diff of `path` again. The hunk must be there with the
  same lines, or the call is `hunk_changed`. `sum` is the first 8 bytes, in
  hex, of the SHA-256 of one line per hunk line: its `op`, `old`, `new`,
  `no_newline` and `text`, joined by spaces. The hunk reversed is applied to
  the working file with `git apply`. The only hunk of a new file deletes the
  file. A hunk of a deleted file makes it again. A rename, a binary file and
  a file past the diff caps are `whole_file_only`. A hunk with a line of an
  agent that works now is `agent_writing`: a revert would race its next
  edit.
- The result has `id` and `lines`, the count of added and removed lines.
  The daemon keeps the patch under `id` while it runs, the newest 64.
- `undo` takes `id` and applies the patch forward again. It is
  `revert_changed` when the file changed around the hunk since, or when the
  daemon no longer keeps the patch. `git apply` writes all of a patch or
  none of it, so a refusal writes nothing.

```json
{"verb": "review-revert", "params": {"action": "revert", "session": "work",
 "path": "list.txt", "hunk": "@@ -8,5 +8,7 @@ seven", "sum": "3f2a9c01b7d4e865"}}
```

```json
{"result": {"type": "review_revert", "session": "work", "window": "ee773ef6-...",
 "worktree": "/src/repo", "path": "list.txt", "action": "revert",
 "id": "K7QW2M4XR9TB", "lines": 2}}
```

It is the person's tool, as `review-stage` is. The review overlay calls it
with the keys `X` and `z`.

### review-note

Keep the notes on a pane's changes. They are held by the daemon per worktree
and per pane: at most 200 on a worktree, 1000 bytes each, saved across a
restart for the panes that come back, and dropped with the pane or the
worktree.

Params: `action` (required: `add`, `edit`, `remove`, `list`, `clear`),
`session`, `window`, and:

- `add`: `path` (relative to the repository root), then `line` (from 1) with
  `side` (`new`, the default, or `old` for a removed line numbered as in the
  base) and `quote` (the line's text; omit it and the daemon reads it from the
  file, new side), or `hunk`, a hunk header, for a note on the whole hunk;
  `text`.
- `edit`: `id`, `text`. The note becomes the caller's and unsent again.
- `to`, on `add` and `edit`: who the note goes to. Give the name or id of
  an agent pane of the same session whose directory is in the same worktree,
  or `person` to keep the note for the person. Any other value is
  `invalid_params`. Omit it on `add` for the pane the notes are for, and on
  `edit` to keep the receiver. A pane without `admin` may name only a
  receiver it could type into.
- `remove`: `id`. `clear`: every note the caller may remove; `kept` in the
  result counts the ones left because the caller may not change them.
- `human_nonce`: with a live nonce the note is the person's (`by: human`). A
  nonce that does not verify is `not_human`.

```json
{"verb": "review-note", "params": {"action": "add", "session": "work", "window": "build", "path": "api/retry.go", "line": 42, "text": "log the attempt number here too"}}
```

```json
{"result": {"type": "review_notes", "session": "work", "window": "4be1c09a-...", "worktree": "/src/api", "id": "n3",
 "notes": [{"id": "n3", "path": "api/retry.go", "side": "new", "line": 42, "quote": "if err == nil {",
  "text": "log the attempt number here too", "by": "shell", "at": 1790000000000000000}]}}
```

A note carries `id`, `path`, `side`, `line`, `quote` or `hunk_header`,
`text`, `by` (`human`, a pane's window id, `shell`, or `link:HOST`), `at`,
`sent_at` once sent, `to` when it goes to another agent pane (its window
id) or stays with the person (`person`), and `outdated` when its line could
not be found again. Notes are listed by path, then line.

Who may change a note: the person any note, a pane or a linked machine only
the notes it wrote, a caller outside every pane every note but the person's.
Another's note is `forbidden`. A pane needs `write` and reaches its own
session and fan group; over a link it needs `write`. A note is typed into its
pane when it is sent, so a pane without `admin` may add or edit notes only on
itself or a pane that holds nothing it does not, the rule `send-text` follows;
elsewhere it is `forbidden`. A pane on another machine calling through its
report channel is `forbidden`.

### send-review

Send a pane's unsent notes, or the ones `ids` names (sent or not), through the
delivery queue (see [The delivery queue](#the-delivery-queue)). Each agent
gets its own notes as one message: the pane's agent, and each agent pane a
note's `to` names. A note to the person is never sent, and `ids` naming one
is `invalid_params`. The pane must run an agent (`invalid_params`
otherwise). The notes are marked `sent_at` when queued.

Params: `session`, `window`, `ids`, `to` (only the notes to this agent pane,
by name or id), `now` (send only when the agent is at
rest with nothing queued: `not_ready` for a busy one, `agent_blocked` for one
on `needs_input`, and nothing is queued), `human_nonce`.

```json
{"verb": "send-review", "params": {"session": "work", "window": "build", "human_nonce": "<from the attach reply>"}}
```

```json
{"result": {"type": "review_sent", "session": "work", "window": "4be1c09a-...", "notes": 2, "ids": ["n3", "n4"],
 "queued_id": "q7-7f2a41", "position": 1, "queued": 1, "delivering": true,
 "messages": [{"window": "4be1c09a-...", "agent": "claude", "notes": 2, "ids": ["n3", "n4"],
  "queued_id": "q7-7f2a41", "position": 1, "queued": 1, "delivering": true}]}}
```

`messages` has one entry for each agent the notes went to. `queued_id`,
`position`, `queued` and `delivering` at the top are the first message's.
A receiver other than `window` is held to the same typing rule as `window`.
A receiver that is gone, refuses, or is not ready under `now` has its notes
withheld, and the others are sent. When only one agent was to get notes and
none were sent, the call fails with that agent's error.

The message reads "Review notes on your changes (vs BASE), from SENDER:",
then one numbered entry per note (`path:line`, `on "quote"` cut to 120
characters, or the hunk's range and header; `outdated` said when it is), the
note's text indented under it, and "Address each note, then say which you
changed." The sender is "the person" only with a live `human_nonce`, "pane
NAME" from a pane, "a caller on HOST" over a link, and "a script" otherwise.
A note written by someone other than the sender carries a line under its
place naming its author, "(written by pane NAME)", with ", not by the
person" when the person sends it, so no pane's note reads as the person's.

Each note is typed with the authority of whoever wrote it, checked as it is
now: a note by a pane that no longer holds `write` reach to the session, or
may not type into the pane (it holds more than the author), or whose pane is
gone, and a note by a linked machine whose link may no longer write, is
withheld. It is left out, not marked sent, and listed in `withheld` with
`withheld_reason`. When every note picked is withheld the call is `forbidden`
and nothing is queued. Editing a note makes it the editor's.
BASE is the base of the pane's last `review-diff`. A message over 16 KiB is
`invalid_params`. Errors: `no_notes` when nothing is unsent, `queue_full`,
`not_human`, `forbidden`.

It types into the pane, so it is held like `queue-prompt`: a pane needs
`write`, may send only to a pane that holds nothing it does not and is not on
`needs_input` unless it holds `respond`, and is checked again when the
message is typed. Over a link it needs `write`.

### list-checkpoints

The checkpoints of a pane, oldest first. A checkpoint is the pane's git work
tree saved as a commit under `refs/tuios/checkpoints/<window id>/<n>`: when
its agent finishes a turn that changed a file, and before each restore. See
[Turn checkpoints](AGENT_STATE.md#turn-checkpoints) for when one is taken.
The repository is found as for `review-diff`: none is `not_repo`, and so is a
pane whose process runs on another machine.

Params: `session`, `window`.

```json
{"verb": "list-checkpoints", "params": {"session": "work", "window": "build"}}
```

```json
{"result": {"type": "checkpoint_list", "session": "work", "window": "4be1c09a-...",
 "worktree": "/src/api", "enabled": true, "keep": 50, "closed_days": 30, "closed_limit": 2000, "untrusted": true,
 "checkpoints": [
  {"n": 1, "ref": "refs/tuios/checkpoints/4be1c09a-.../1", "commit": "e958e3b...", "tree": "9d24e28...",
   "head": "95f2766...", "kind": "turn", "pane": "4be1c09a-...", "session": "work", "turn": 1,
   "state": "done", "label": "Add a retry with backoff.", "worktree": "/src/api", "at": 1791102811086683744}]}}
```

`kind` is `turn` or `safety`. `turn` is the pane's finished-turn count
(`completion_seq`) when the checkpoint was taken, and `head` is `HEAD` then.
`label` is the prompt of the turn, else the line it ended with, else the
state's message, at most 120 bytes. The answer is marked `untrusted`: the
labels are the agent's text. For an archived checkpoint, `ref` names the shared archive.
Use `commit` to read the checkpoint itself.
The fields `enabled`, `keep`, `closed_days` and `closed_limit` come from
`[agents.checkpoints]`. A pane without `admin` needs `read` in its own
session and fan group. Over a link it needs `list`.

### checkpoint-diff

What one turn changed: a checkpoint's tree against the pane's checkpoint
before it, or for the first one against `HEAD` when it was taken (the empty
tree in a repository with no commit). Nothing in the repository changes.

Params: `session`, `window`, `n` (omit for the newest), `paths` (at most 256,
relative, each taken literally), `context` (0 to 20, default 3). A number the
pane has no checkpoint for is `no_checkpoint`, with the numbers it has in
the hint's `available`.

```json
{"verb": "checkpoint-diff", "params": {"session": "work", "window": "build", "n": 2}}
```

```json
{"result": {"type": "checkpoint_diff", "session": "work", "window": "4be1c09a-...", "worktree": "/src/api",
 "checkpoint": {"n": 2, "kind": "turn", "...": "..."}, "base": "checkpoint 1", "base_tree": "9d24e28...",
 "files": [{"path": "notes.txt", "status": "M", "added": 1, "removed": 0, "hunks": ["..."]}],
 "totals": {"files": 1, "added": 1, "removed": 0}, "truncated": false, "untrusted": true}}
```

`files`, `totals` and `truncated` are as `review-diff` returns them, with the
same caps. A file the base does not have is `A`: the checkpoint does not say
whether git tracked it. A pane without `admin` needs `read`. Over a link it
needs `write`, since it returns file contents.

### restore-checkpoint

Put a pane's git work tree back to a checkpoint. The daemon first saves the
work tree as a `safety` checkpoint, labelled "before restoring checkpoint N",
so restoring that one undoes the restore. Then it writes the files that
differ between the two trees and removes the files the checkpoint does not
have, through a temporary index. The index, `HEAD`, the branch and the stash
do not change, and ignored files are in no checkpoint and are not touched,
so nothing git can see is lost. `git status` afterwards shows the restored
files as changes against the index. A submodule that differs is left as it
is and listed in `skipped`.

The checkpoint can have a file where the disk has one that no checkpoint
holds, such as an ignored file. Then the restore is `invalid_params`,
`available` lists those paths, and nothing changes. Writing over such a file
would lose it.

Params: `session`, `window`, `n` (required), `force`. While the pane's agent
is `working` or `needs_input` the restore is `not_ready` and changes nothing,
since the agent would go on writing: wait for the turn to end, or pass
`force`. A checkpoint taken in another work tree than the one the pane is in
now is `invalid_params`. Errors: `no_checkpoint`, `git_failed` (when it
fails after the safety checkpoint, the hint says to restore that one).

```json
{"verb": "restore-checkpoint", "params": {"session": "work", "window": "build", "n": 1}}
```

```json
{"result": {"type": "checkpoint_restored", "session": "work", "window": "4be1c09a-...", "worktree": "/src/api",
 "restored": {"n": 1, "...": "..."}, "safety": {"n": 3, "kind": "safety", "...": "..."},
 "written": ["notes.txt"], "removed": [], "skipped": []}}
```

A restore writes the files the pane's agent works on, so a pane without
`admin` needs `write`, and may restore only a pane that holds nothing it does
not, as `review-note` adds notes. Over a link it needs `write`.

### ship-commit

By default, commit all changes in the pane's work tree, including untracked files.
Skip ignored files. Set `staged` to true to commit only staged changes.
If nothing is staged, this returns `nothing_to_commit`. Stage a file or a hunk first.
Pass the preview tree as `expected_tree` to reject a changed Git preview. The pane is
found as for `review-diff`. A call from inside a pane that names neither
`session` nor `window` is about the caller's own pane. git runs in the daemon
with the daemon's environment, which is the person's: their identity, signing
setup and hooks. The daemon sets no identity and adds nothing to the message.
When the commit fails, the index is put back as it was.

Params: `session`, `window`, `message`, `force`, `staged`, `expected_tree`. Without `message`, the
message is the pane's last prompt or the line its last turn ended with. With
neither, the call is `invalid_params`. While the agent is `working` or
`needs_input` the call is `not_ready`, unless `force`. Errors:
`nothing_to_commit`, `git_failed`, `not_worktree` (a detached HEAD).

```json
{"verb": "ship-commit", "params": {"session": "api-feat-retry", "message": "Add a retry to the client"}}
```

```json
{"result": {"type": "ship_committed", "session": "api-feat-retry", "window": "4be1c09a-...",
 "worktree": "/home/u/.local/share/tuios/worktrees/api/feat-retry", "branch": "feat/retry",
 "commit": "9f2c...", "message": "Add a retry to the client"}}
```

### ship-merge

Merge a worktree pane's branch into its base, in the repository's main
checkout. The base is `into`, else the base the worktree was made from when
that is a local branch, else the branch the main checkout is on. The main
checkout must have that branch checked out, no uncommitted change to a
tracked file, and no merge or rebase in progress (`checkout_dirty`). A merge
that conflicts is undone with `git reset --merge` and fails with
`merge_conflict`, with the files in the hint's `available`. Uncommitted
changes in the worktree are not merged: `uncommitted` counts them. A pane in
the main checkout is `not_worktree`.

Params: `session`, `window`, `into`, `mode` and `message`. `mode` is
`merge`, the default, which fast-forwards when it can, `squash` or `ff-only`.
`message` is the message of a merge or squash commit.

```json
{"verb": "ship-merge", "params": {"session": "api-feat-retry", "mode": "squash"}}
```

```json
{"result": {"type": "ship_merged", "session": "api-feat-retry", "window": "4be1c09a-...",
 "worktree": "/home/u/.local/share/tuios/worktrees/api/feat-retry", "repo_root": "/src/api",
 "branch": "feat/retry", "into": "main", "mode": "squash", "before": "1a2b...", "after": "3c4d...",
 "commits": 2, "fast_forward": false, "up_to_date": false, "uncommitted": 0}}
```

`ship-commit` and `ship-merge` write files a pane's agent works on, so a pane
without `admin` needs `write`, and may name only a pane that holds nothing it
does not. Over a link they need `write`.

### ship-push and ship-pr

`ship-push` pushes a pane's branch to a remote and sets it as the branch's
upstream: the remote the branch follows, else the only one, else `origin`,
or `remote`. It never forces. `ship-pr` pushes the same way, then opens a
pull request with the person's own gh CLI (`gh pr create --head BRANCH
[--base BASE] (--title T --body B | --fill) [--draft]`), and reads it back
with `gh pr view BRANCH --json state,statusCheckRollup,url,number`. When the
branch already has an open pull request, none is opened. The daemon holds no
GitHub token.

Both send work off this machine, so neither sends anything on a first call.
It answers `confirm_required`: the hint's `available` lists what would be
sent (the branch, its commit and the remote, the commits, and for `ship-pr`
the pull request), and `confirm` carries a token. The token is a hash of the
branch, its commit, the remote and its URL, and the pull request's base,
title, body and draft flag. Call again with `confirm` set to it. A token for
anything else is refused again with the new token.

A caller the daemon cannot count as the person also needs the person's yes:
a process inside a pane, any connection limited with `restrict-connection`, and
a link, which is refused outright. The daemon puts the question in the Inbox
as the caller's pane, with the answers `allow` and `deny`, and waits `wait`
milliseconds (default 120000, at most an hour). When the wait ends first, the
call fails with `not_ready` and the hint names the `request_id`. Call again
with the same `confirm` and that `request_id` to wait on. A `deny`, or a
question dismissed, is `forbidden`.

Params: `session`, `window`, `remote`, `confirm`, `request_id`, `wait`, and
for `ship-pr` `base`, `title`, `body` (needs `title`), `draft`. Errors:
`confirm_required`, `no_remote`, `nothing_to_commit` (a branch with no
commit), `gh_unavailable`, `git_failed`, `command_failed` (gh failed after
the push), `not_ready`, `forbidden`.

```json
{"verb": "ship-pr", "params": {"session": "api-feat-retry", "draft": true, "confirm": "5e0b8c1d2f3a4b6c"}}
```

```json
{"result": {"type": "ship_pr", "session": "api-feat-retry", "window": "4be1c09a-...", "branch": "feat/retry",
 "commit": "9f2c...", "remote": "origin", "created": true,
 "pr": {"number": 12, "url": "https://github.com/o/api/pull/12", "state": "open", "checks": "pending",
  "passed": 1, "pending": 1, "branch": "feat/retry", "checked_at": 1791105577561633000}}}
```

The pull request is recorded on the session's `worktree` record as `pr`. Over
a link both verbs need `write`, and are then refused by the handler.

### ship-status

Check that `supports_staged` is true before using `ship-commit` with `staged`.
Set `preview` to true to get the staged files and line counts.
The preview includes all changes if nothing is staged.

The pull request of a pane's branch as the daemon last read it, and with
`refresh` as gh says now. `gh` says whether the gh CLI is installed. `pr` is
null when the daemon knows of none. A refresh that finds none clears the
record, and one that finds one records it.

While a client is attached and a recorded pull request is open, the daemon
reads each open one again every minute, one gh call at a time, and writes
the record only when it changed. With none open, with no client, or without
gh, nothing runs.

```json
{"verb": "ship-status", "params": {"session": "api-feat-retry", "refresh": true}}
```

A pane without `admin` needs `read`. Over a link it needs `list`.

### compare-fan

The attempts of a fan side by side: one row per session of the fan, in the
order fan made them. Name any session of the fan; a worktree session that is
not part of a fan is `invalid_params`, with the fan sessions the caller
reaches in the hint (a pane without `admin` sees none outside its own reach),
and a session that is not a worktree is `not_worktree`.

Params: `session`, `changes` (default true: count each attempt's changes,
which runs a few git calls per sibling: the merge base, a snapshot of the
working state, the diff, the ahead count and `git status`. All of one
sibling's calls together are bounded at 10 seconds, and a sibling that passes
it reports the row without counts, with `note` saying so).

Each row carries `session`, `branch`, `path`, `agent` (as the fan named it),
`harness`, `state` (rolled up over the session's windows), `prompt_status`,
and:

- `files`, `added`, `removed`: what the attempt changed against its base,
  committed and uncommitted work together, untracked files included and
  ignored files left out. The working state is read through a temporary
  index that starts as a copy of the worktree's own, so git's stat cache
  holds and the worktree's own index and files are not touched. The counts
  run from `base_sha`: the merge base of the attempt's `HEAD` and the fan's
  `base`, or for a fan made from `HEAD`, of the attempt's `HEAD` and the main
  checkout's `HEAD`. Counting from the merge base rather than the base's tip
  means a base that moves on (a fetch, or another attempt merged into it)
  does not change a row. When no merge base resolves, the counts run from the
  base's tip and `base_sha` is omitted. `ahead` counts the attempt's commits
  past `base_sha`, and `dirty` says whether it holds uncommitted work. All are omitted with `changes` false, and when git
  could not count, in which case `note` says why.
- `verify`: the last `verify-fan` check, as the worktree record holds it.
- `last_command`: the newest command a shell in the session finished, from
  its OSC 133 marks: `cmdline`, `exit` (omitted when the shell sent none),
  `at` (unix nanoseconds) and `window`. Omitted when no shell has marked one.
  An agent's own tool runs do not show here, which is what `verify-fan` is
  for.
- `gone` when the worktree directory no longer exists.

- `cost`: the cost the attempt's agent reported with `set-agent-meta`, when
  it did. `started_at`: when its prompt was typed. `done_at`: when its agent
  last finished a turn. Both are unix nanoseconds, omitted when unknown.
- `notes`: the judge's notes on this attempt, from `set-fan-verdict`.
- With `detail`, `file_list` (at most 8 files, most changed first: `path`,
  `added`, `removed`) and `lines` (the first 6 changed lines: `op`, `line`,
  `text`, the text at most 200 bytes). Two more git calls per sibling, in the
  same 10 seconds.

- With `detail`, also `ignored` (at most 200 entries, a folder git ignores
  whole being one) and `ignored_count`: the files git ignores in the
  worktree, which `keep-fan` deletes with it and git stash does not keep.
  `ignored_error` says why they could not be listed. `ignored_hash` names the
  list for `keep-fan`.

The result also carries `prompt`, the task the fan gave, and `verdict` when a
judge reported one: `pick`, `summary`, `reasons`, `by`, `judge` and `at`.

A pane without `admin`, or a connection restricted to its own session, gets
rows only for the sessions it could name itself: its own session, its fan
group, and the sessions a fan run from it started. Over a link it needs `list`,
because it returns counts and states, not file contents.

```json
{"verb": "compare-fan", "params": {"session": "api-fan-retry"}}
```

```json
{"result": {"type": "fan_compare", "group": "fan/retry", "repo": "api", "repo_root": "/src/api",
 "base": "main", "total": 2, "rows": [
  {"session": "api-fan-retry", "branch": "fan/retry", "agent": "claude", "harness": "claude-code",
   "state": "done", "files": 4, "added": 120, "removed": 31, "ahead": 2, "dirty": true,
   "prompt_status": "sent", "verify": {"command": "go test ./...", "state": "passed", "exit": 0,
   "started_at": 1790000000000000000, "finished_at": 1790000012000000000}},
  {"session": "api-fan-retry-2", "branch": "fan/retry-2", "agent": "codex", "harness": "codex",
   "state": "working", "files": 2, "added": 40, "removed": 3, "ahead": 0, "dirty": true,
   "prompt_status": "sent", "last_command": {"cmdline": "make lint", "exit": 1, "at": 1790000030000000000, "window": "9c2e..."}}]}}
```

### verify-fan

Run one check in every attempt of a fan. Each session of the fan the caller
reaches gets a window named `verify`, in its worktree, running the command
with `sh -c` (`cmd.exe /c` on Windows). The call returns once the windows are
open; each result lands in the session's worktree record as `verify`, which
reaches clients with the ordinary state push and which `compare-fan` reports.

- The command is always the caller's, at most 4096 bytes. tuios never reads a
  check from the repository, so cloning a repository cannot make `fan` run
  its code.
- The window holds the grants `none`, whatever the default is, so the check
  cannot call tuios.
- The check's exit status reaches the daemon on a pipe the check itself does
  not inherit, so nothing it prints can pass for its status. A check that
  passes closes its window. One that fails keeps it open, with the output, and
  says so; enter closes it. On Windows the window closes either way.
- `timeout_ms` fails a check that runs longer and closes its window; the
  record's `note` says it timed out. Without it a check runs until it ends.
- A check still running in a session is stopped, and its window closed,
  before the new one starts. So is the window a failed check left open, so
  running a check again does not pile up windows waiting for enter.
- A session whose worktree directory is gone is skipped, and `skipped` says
  so. When nothing could be started the call is `internal`, with the reasons
  in the hint.
- `env` adds variables for the check, with the rules of `fan`'s `env`. The
  tuios CLI sends its `PATH`.

A pane needs the `fan` grant, and reaches its own fan group; the checks start
only in the sessions it reaches. Over a link it needs `open` and `write`.

Params: `session`, `command` (required), `timeout_ms`, `env`.

```json
{"verb": "verify-fan", "params": {"session": "api-fan-retry", "command": "go test ./...", "timeout_ms": 600000}}
```

```json
{"result": {"type": "fan_verify_started", "group": "fan/retry", "command": "go test ./...",
 "sessions": ["api-fan-retry", "api-fan-retry-2"]}}
```

The record while it runs and once it ends:

```json
{"command": "go test ./...", "state": "running", "started_at": 1790000000000000000}
{"command": "go test ./...", "state": "failed", "exit": 1, "started_at": 1790000000000000000, "finished_at": 1790000042000000000}
```

### keep-fan

Keep one attempt of a fan and remove the others. Each sibling is removed the
way `remove-worktree` removes it, each on its own: a sibling with uncommitted
changes is left in place, with `worktree_dirty`, unless `stash` or `force`
says what to do with them, and the others still go. Branches are never
deleted. A check running in a removed sibling is stopped. A session that is
not part of a fan is `invalid_params`.

Only the person or a caller with `admin` may call it: a pane without `admin`
and any restricted connection are refused. Over a link it needs `write`.

Files git ignores (`.env`, build output) are deleted with a worktree and are
not stashed. `compare-fan` with `detail` lists them. `group`, `repo_root` and
`fan_id`, when given, name the fan the caller read: a session that is no
longer an attempt of it, after a rename, is `invalid_params` and nothing is
removed.
`siblings` and `ignored` name what the caller showed: the attempts to remove,
and for each the `ignored_hash` compare-fan gave for its ignored files. When
the other attempts differ, or one's ignored files changed in any way, the
keep is refused whole.

Params: `session` (required), `stash`, `force`, `merge`, `merge_mode`,
`into`. With `merge`, the kept attempt's branch is first merged into its
base, as [ship-merge](#ship-merge) does, with `merge_mode` and `into` as its
`mode` and `into`. The result then carries `merge`. A merge that conflicts or
is refused fails the call before any sibling is removed.

```json
{"verb": "keep-fan", "params": {"session": "api-fan-retry-2"}}
```

```json
{"result": {"type": "fan_kept", "kept": "api-fan-retry-2", "branch": "fan/retry-2", "group": "fan/retry",
 "repo": "api", "left": 1, "removed": [
  {"session": "api-fan-retry", "removed": true, "branch": "fan/retry", "path": "/home/u/.local/share/tuios/worktrees/api/fan-retry",
   "changes": 0, "stashed": false, "discarded": false, "session_killed": true, "branch_kept": true},
  {"session": "api-fan-retry-3", "removed": false, "code": "worktree_dirty",
   "note": "/home/u/.local/share/tuios/worktrees/api/fan-retry-3 holds 1 uncommitted change. Nothing was removed."}]}}
```

### set-fan-verdict

Record a judge's pick among the attempts of a fan. Name any session of the
fan, the attempt picked as `pick`, and the verdict as `summary` (required, at
most 400 bytes). `reasons` holds at most 6 sentences, and `notes` maps an
attempt's session to at most 4 sentences about it. The verdict is written on
every attempt's worktree record, each with its own notes, and reaches clients
with the ordinary state push. A later call replaces it. Nothing is kept or
removed.

Only two callers record a verdict: the judge pane that `judge-fan` started for
the fan, and a call from outside every pane. Any other pane, a pane of an
attempt included, is `forbidden`, whatever its grants. The daemon records
which of the two it was as `by` (`judge` or `you`), and for the judge its
pane's harness as `judge`. No parameter names the judge. The judge's pane
needs no grant beyond `read`. Any other pane needs `fan`, and is then refused
by the rule above. Over a link it is refused: a verdict is recorded on the fan's
own machine.

A pick or a note that names a session outside the fan is `invalid_params`,
with the attempts in the hint.

```json
{"verb": "set-fan-verdict", "params": {"session": "api-fan-retry", "pick": "api-fan-retry-2",
 "summary": "Keep B. It is the smallest change and passes the tests.",
 "reasons": ["A reads hits without the lock."], "notes": {"api-fan-retry": ["Adds a test for eviction."]}}}
```

```json
{"result": {"type": "fan_verdict", "group": "fan/retry", "pick": "api-fan-retry-2", "by": "judge",
 "attempts": ["api-fan-retry", "api-fan-retry-2"]}}
```

### judge-fan

Start an agent that judges the attempts of a fan. It runs in a new session
named after the fan with `-judge` (with `-2` to `-9` when that name is taken),
in the repository's main checkout, as a window named `judge`, with the grant
`read` alone: it cannot start a fan, an agent or a command anywhere. Only the
person or a pane with `admin` starts a judge.

Once start-agent made the session and the pane, every attempt's record names
them by the session's ID and the pane's window ID (`judge_session`,
`judge_window`), never by a name. That pane alone reaches the attempts, and
only with these verbs: `compare-fan`, `review-diff`, `list-checkpoints`,
`checkpoint-diff`, `capture-pane`, `list-windows`, `get-agent-state` and
`set-fan-verdict`. So the judge reads the attempts' screens and scrollback
as well as their diffs. It cannot type into their panes, run a command in
their sessions or start an agent there, and it does not read their command
history, mail, environment, stash or approvals. Another pane
of the judge's session reaches nothing of the attempts. The record is cleared
when the judge's session ends. A session of that name that another caller
made first is refused: nothing is recorded, and the agent started in it is
closed.

The first prompt is typed after the record is written. It names the attempts
by letter, asks the judge to change no file, and tells it to read them with
`tuios fan compare`, whose rows give each attempt's folder, and `git diff` in
each folder, and report with `tuios fan verdict`. The judge runs as a program in the main checkout with
the person's rights to files: tuios holds what it does through tuios, not
what it does to files.

`agent` is the judge's agent, as `start-agent` takes it; omitted, it is the
agent the first attempt ran. `env` and `ready_timeout` are `start-agent`'s.
The call answers as `start-agent` does, with `judge_session` and `group`.
Over a link it needs `open` and `write`.

```json
{"verb": "judge-fan", "params": {"session": "api-fan-retry"}}
```

### bundle-worktree

Read a worktree session's work out in chunks, so it can cross a link that caps
a reply line at 16 MB. `tuios worktree pull` is the caller. The transfer is the
branch's commits as a git bundle, then the uncommitted work, untracked files
included, as a binary patch against HEAD. The patch is read through a
temporary index, so the worktree's own index is not touched.

The first call names `session` and makes the transfer. Without `full`, the
bundle holds only the commits past the merge base of HEAD and the worktree's
`base`, and the reader must have `base_commit`. With `full`, or when the base
is not known, it holds the whole branch. A branch with nothing past the base
has no bundle (`bundle_bytes: 0`). The reply carries `token`, `repo`,
`origin_url`, `branch`, `base`, `base_commit`, `head`, `full`,
`bundle_bytes`, `patch_bytes`, `changes` (paths the patch touches), `size`,
`sha256` of the whole transfer, and the first chunk.

`branch` and `head` are what the worktree's HEAD is on when the call runs, not
the branch the session was made on. An agent that made its own branch in the
worktree has that branch carried. A detached HEAD is refused with
`not_worktree`, since there is no branch to carry. HEAD is read again once the
bundle and the patch are written, and if it moved in between, from a commit or
a branch switch, the call answers `git_failed` and nothing is kept. Try again.
The bundled branch always ends at `head`, and the patch is made against it.

Every reply carries a chunk: `content` (base64, at most 4 MB before encoding),
`offset`, `next` and `done`. Later calls pass `token` and `offset` set to the
previous `next`. `release` with `token` ends a transfer early.

A transfer is readable only by the connection that made it. It ends after its
last chunk, on `release`, when that connection closes, or after ten minutes
unread, and its files are removed each time. At most four are open on one
daemon, and past that the call is `rate_limited`. A transfer is capped at
512 MB.

Request:

```json
{"verb": "bundle-worktree", "params": {"session": "api-fan-add-retry-2"}}
{"verb": "bundle-worktree", "params": {"token": "3f...", "offset": 4194304}}
```

Response to the first call:

```json
{"result": {"type": "worktree_bundle", "session": "api-fan-add-retry-2", "token": "3f...", "repo": "api",
 "origin_url": "git@github.com:acme/api.git", "branch": "fan/add-retry-2", "base": "main",
 "base_commit": "9c1e...", "head": "b07a...", "full": false, "bundle_bytes": 2310, "patch_bytes": 812,
 "changes": 2, "size": 3122, "sha256": "...", "content": "...", "offset": 0, "next": 3122, "done": true}}
```

### What a caller on another machine can do with these

`start-agent`, `fan` and `new-worktree` with `repo_url` or `clone`, and
`bundle-worktree`, grant a caller on a link or in a pane nothing it could not
already do with `new-window` and a command: start a program in a directory of
this machine, or read files there. Over a link they are held to the per-host
link policy ([What a linked machine may do here](#what-a-linked-machine-may-do-here)):
`start-agent`, `fan` and `new-worktree` need `open`, and a clone checks `open`
again at the point it would run. `bundle-worktree` needs `write`, since it
reads a worktree's files, and `write` already lets a machine type into a shell
here and read any of them. What they add on their own is bounded: a clone
fetches only network URLs, the search reads only `.git/config` files under the
roots named above, and a transfer is only readable by the connection that made
it.

### set-option

Set a session option. The value is recorded in daemon owned session state so a
later get-option reads it back, and works with no client attached. When a TUI is
attached the change is also routed to it so options it understands apply to the
live renderer; `applied` reports whether that live apply succeeded. With no TUI
attached, `applied` is false and the value waits. The next TUI that attaches
applies it.

Params: `session` (optional), `key` (required), `value` (optional), `no_save`
(optional bool).

With `no_save` true, the client applies the value and does not write it to a
config file. Later saves of other settings leave the key alone too. The value
stays until the client exits, or until the option is set again without
`no_save`. A value that waits for a client keeps `no_save`. The response
always has `no_save`. A daemon that predates the param leaves it out of the
response and saves the value. `no_save` is refused with `invalid_params` for
`agents.enabled`, and when the attached client is too old to hold a value.

Request:

```json
{"verb": "set-option", "params": {"session": "work", "key": "border_style", "value": "rounded"}}
```

Response:

```json
{"result": {"type": "option_set", "key": "border_style", "value": "rounded", "applied": true, "no_save": false}}
```

### get-option

Read a session option previously set with set-option.

Params: `session` (optional), `key` (required).

Request:

```json
{"verb": "get-option", "params": {"session": "work", "key": "border_style"}}
```

Response:

```json
{"result": {"type": "option", "key": "border_style", "value": "rounded"}}
```

A key that was never set returns an `option_not_found` error.

`daemon.window_size` is the daemon's own. `set-option` applies it to the
session at once and answers `applied: true` and `scope: "session"`, with no
client involved. While a client from before the option is attached, the
answer also has `in_force: "smallest"` and a `reason`. `get-option` of the key
answers with `source: "config"` and the daemon's `[daemon] window_size` when
the session has no value of its own.

### set-agent-state

Record the agent state a pane reports. Params: `session`, `window`, `state`
(required), `message`, `source` (default `report`), `harness`, and fields
a hook reporter adds, each optional. Without `window`, a caller in a pane
reports about its own pane, and its own session when `session` is omitted. A
caller outside every pane reports about the focused window, as before.

The optional hook fields:

- `kind`: `approval` or `question`, what a `needs_input` state waits for. Only
  valid with `needs_input`. Stored as the window's `agent_kind` and reported by
  `get-agent-state` and `list-agents` as `blocked_by`. Without it the kind is
  guessed from `message`, as described under Changes to existing verbs.
- `agent_session_id`: the harness's own conversation id. Stored as the window's
  `agent_session_id`, persisted, and kept when the agent exits. It also turns
  on the nested-session guard below. Without `transcript_path` it names the
  transcript of a harness whose manifest has a `session_file` (Amp,
  Antigravity CLI): the window is joined to the file `session_file` makes of
  the id, once that file exists, so a later report of the same id joins a file
  the harness wrote after the first. For a `by_session` harness (opencode) it
  joins that session of the harness's store. The id names a file only when
  it is letters, digits, `.`, `_` or `-`, at most 128 bytes, with no `..` and
  not ending in `.`, so it cannot name one outside the transcript folder or,
  on Windows, another conversation's, and only from a report over a
  connection: herdr's socket names no file. A report that changes the id of
  such a pane, or of a tree transcript's (Pi's), and joins no file drops the
  previous conversation's join.
- `transcript_path`: the transcript file the harness writes. For a harness whose
  manifest has a transcript reader, the window is joined to exactly that file.
  It is held in daemon memory and never synced.
- `transcript_leaf`: the entry of a tree-structured transcript, which today is
  Pi's, that the harness has selected. It needs `transcript_path` and a harness
  whose manifest names a tree reader, or the call is `invalid_params`. At most
  128 ASCII letters, digits, `_` or `-`. A present empty string selects the empty
  branch before the first entry. Omitting it keeps the selection already
  reported, or shows the branch that ends at the last complete entry for an
  older integration. It stays in daemon memory, never in persisted window state
  or events.
- `if_state`: comma-separated states. The report applies only while the window
  is in one of them.
- `subagent_id`: with `needs_input` only, the subagent whose prompt the pane
  shows, 1 to 128 letters, digits, `_`, `.`, `:`, `@` or `-`. Omitted, the
  prompt is the pane's own agent's. Held in daemon memory.
- `if_subagent_id`: the report applies only while the window is on a
  `needs_input` that named this `subagent_id`, and is otherwise refused with
  `if_state`. A subagent's hook clears the prompt it raised with it, and
  leaves one the main agent or another subagent raised.
- `notification`: true on a report read from an event the harness sends once
  and never takes back, such as Claude Code's `Notification` and
  `PermissionRequest` hooks. Its state holds until the pane writes again, and
  from then on a look at the pane's title or screen may replace it, as for a
  desktop notification the pane sends. Claude Code sends nothing when a prompt
  goes without a tool running, after Esc at a permission menu or once a
  background agent's question is answered in its own view, so without this the
  pane stayed on `needs_input`. A `needs_input` marked so ends on a look only
  while the screen reads idle (the empty prompt box), and only once that
  reading has held as long as a working pane's idle must: the title's rest
  glyph is drawn at a menu too. No working look ends it, whether a spinner in
  the title or a working line on the screen, since one can be drawn between
  the hook and its menu, nor does a desktop notification or the transcript. A
  hook's report ends it at once, such as `PostToolUse` once the prompt is
  answered. A screen rule that takes the prompt over while
  it is drawn hands it back, message and kind included, when a frame no rule
  reads stands in its place. Claude Code's `elicitation_url_dialog` is sent
  without it, since no screen rule is known to read that form.
- `harness_pid`: the pid of the harness process that ran the hook. Read only
  with `agent_session_id`, and held in daemon memory. It lets a new session
  from the same harness process pass the nested-session guard below. When it
  is the calling process or one of its ancestors, its exit also clears a
  report's state once the pane is back at its shell.
- `session_start`: true on the report a conversation's `SessionStart` sends.
  It matters only for a harness whose manifest sets `shared_server`. See the
  guard below.
- `activity`: the hook event itself, for the pane's activity ring: `event`
  (`prompt`, `tool`, `tool_done`, `tool_failed` or `turn_end`), `tool`,
  `target`, `text`, `files`, `ok` and `model`, all optional but `event`. It is
  recorded when the report passes the nested-session guard below, whether or
  not the state applies, and read back with
  [agent-activity](#agent-activity). It also sets the reserved metadata keys
  `now` and `prompt` (see [set-agent-meta](#set-agent-meta)). An unknown
  `event` is `invalid_params` and nothing is applied. The answer then carries
  `activity_recorded`.

Request:

```json
{"verb": "set-agent-state", "params": {"session": "work", "window": "build", "state": "working", "if_state": "needs_input", "agent_session_id": "5f1c"}}
```

Response:

```json
{"result": {"type": "agent_state_set", "state": "done", "message": "", "source": "report", "applied": false, "reason": "if_state"}}
```

`state` is what the window shows after the call. `reason` is present only when
`applied` is false: `outranked` (a higher-ranked source owns the window),
`if_state` (the condition did not hold), `foreign_pane`, `foreign_session` or
`foreign_harness`. `foreign_pane` refuses a report whose `harness_pid` is a
local process that inherited the pane in `TUIOS_PANE_ID` but runs outside it,
not the pane's process and not on its terminal, under a harness daemon,
even one that is itself a child of the pane: Claude Code's daemon or the pty host of its background
sessions. A harness under anything else that left the pane, such as a tmux
server or a rootless container's conmon, is taken for the pane that shows
it. A `harness_pid` that is not
the caller or one of its ancestors is not believed, and the caller is checked
in its place. A report without `harness_pid`, from a link, for a pane on
another machine, or from a harness that cannot be read (it exited, or the
platform has no process reader) is not checked. The last two refuse a report carrying `agent_session_id`
while the window's own harness is `working` or `needs_input` by its own report
and the report names a different session, or comes from a different harness:
a nested run, such as a `claude -p` a tool call started inside the pane. At rest
a different session is accepted and replaces the stored id. Mid-turn, a
different session is also accepted when its `harness_pid` is the one the
window's current session was reported with: that is a new conversation in the
same process, such as `/clear` after an interrupted turn that never reported
`Stop`.

A harness whose manifest sets `shared_server = true` (Codex) runs the hooks of
every conversation from one server process. A conversation in another
terminal can share that process, its pid and the pane's `TUIOS_PANE_ID`. For
such a harness, a report with `session_start` sets the conversation that owns
the window. A report for another conversation of the same harness is refused
with `foreign_session`, at rest and mid-turn, unless it carries
`session_start`. The last four conversations that owned the window are the
exception: the next report from one of them takes the window back, and the
owner it displaces joins the list. `report-agent-activity` from one of them is
not refused either. The daemon forgets both when the pane is back at
its shell. Until a `session_start` arrives, the window is open to any report.
`set-agent-session` is not guarded this way, and it clears the guard.

The server keeps the `TUIOS_PANE_ID` of the pane that started it, so its hooks
can name a window that is gone. Such a report, from a caller outside every pane,
goes to the one live pane of that harness that runs its conversation: the pane
that holds `agent_session_id`, the pane joined to `transcript_path`, or the pane
whose agent started in the transcript's folder near the transcript's start. The
answer then names that pane in `session` and `window`. With no such pane, or
with two, the report fails with `window_not_found` as before. The daemon records
the pane's agent process as the harness, not the server.
`report-agent-activity` is placed the same way, by `agent_session_id` only.

`reason`, `activity_recorded` and the hook fields are additive. A client that
sends none of the fields is handled exactly as before. A daemon older than them does not
reject them: params are decoded leniently, so it ignores the fields and applies
the report without them. A client that depends on one, `if_state` above all,
has to ask `list-verbs` for `set-agent-state` first and check the field is
listed. `tuios agent-hook` and `tuios set-agent-state --if-state` do, and the
hook sends `activity` only to a daemon that lists it.

### set-agent-session

Store the conversation id a harness reports for a pane, without changing the
pane's agent state, the source that holds it, or its harness attribution. It is
what `tuios agent-hook` sends for a harness whose hooks can name the
conversation but cannot be trusted with its state, so the pane's screen rules
keep deciding the state. Params: `session`, `window`, `harness` (required),
`agent_session_id` (required, at most 256 bytes), `harness_pid`, and optional
`transcript_path` and `transcript_leaf`.

The transcript fields use the same checks and meanings as in `set-agent-state`.
They name the conversation already in the pane: a different session id is
refused with `foreign_session`, even at rest, so a delayed old report cannot
replace the current conversation. An accepted leaf change raises `transcript`
even when the file did not change. It does not change the state, its time, its
source, the prompt or the completion count. A rejected path is explained in
`transcript_refused`, and a refusal for the same conversation keeps the previous
join.

Without `transcript_path`, `agent_session_id` names the transcript as it does
for `set-agent-state`: a harness whose manifest has a `session_file` is joined
to the file the id names once the harness has written it. A report that comes
first joins nothing, and the next report of the same id, which is applied and
changes nothing else, joins it. A report that changes the id and joins no
file drops the previous conversation's join, so a new conversation never
shows the last one. A file the transcript rules refuse is explained in
`transcript_refused`.

```json
{"verb": "set-agent-session", "params": {"session": "work", "window": "build", "harness": "qwen", "agent_session_id": "5f1c", "harness_pid": 4100}}
```

```json
{"result": {"type": "agent_session_set", "agent_session_id": "5f1c", "applied": true}}
```

The id is stored as the window's `agent_session_id`, the field
`set-agent-state` writes, persisted and read back by `get-agent-state` and
`list-agents`. `agent_session_id` in the result is the id the window holds after
the call. A report naming the id the window already holds is applied and changes
nothing. Three refusals keep another agent's id off the pane, with `applied: false`:

- `foreign_pane`: the report's `harness_pid` runs outside the pane its
  environment names, as for `set-agent-state`.
- `foreign_harness`: the window is attributed to a different harness.
- `foreign_session`: the window is `working` or `needs_input`, holds a different
  id, and that id was reported by a known harness process other than the
  report's `harness_pid`. The same process may replace its own id, and a report
  with no pid, or onto a window at rest, is applied. The daemon forgets the pid
  when the detector sees the agent leave the pane, so a harness restarted in
  the pane is not refused.

A report never attributes the window: a pane nothing has named stores the id
and stays a non-agent pane until the detector or a `set-agent-state` names its
harness.

Security: it grants a subset of what `set-agent-state` with `agent_session_id`
already grants any socket caller, the one field and no state.

Wire compatibility: a new verb. An older daemon answers `unknown_verb`, and
`tuios agent-hook` asks `list-verbs` first and sends nothing to a daemon
without it. The optional transcript fields are sent only when `list-verbs` names
them; an older daemon gets the identity report without them.

### agent-hook-event

Runs one harness hook event in the daemon, the way `tuios agent-hook` runs it in
a process of its own, so a hook can report without starting tuios. Params:
`harness` (required, an id or alias such as `claude-code` or `claude`), `event`
(for a harness whose payload does not name it), `payload` (the hook's JSON
payload as a string) and `env`, the hook process's variables the mapping reads
(`TUIOS_AGENT`, `CODEX_THREAD_ID`, `CURSOR_VERSION`, `GROK_SESSION_ID`,
`CRUSH_SESSION_ID`; any other name is `invalid_params`). The result is
`{"stdout": "..."}`, what the hook would print for the harness to read, and
with `explain` the decision `tuios agent-hook --explain` prints.

The pane is never a param. The daemon finds it from the process that sent the
call, as the hook finds its own: that process's `TUIOS_PANE_ID` and
`TUIOS_SESSION` as the kernel reports them, else its terminal session and
ancestors matched against the panes' shells. A call from outside every pane
reports nothing. Each report the event makes is a `set-agent-state`,
`set-agent-session`, `report-agent-activity`, `set-agent-meta`,
`agent-mail-notice` or `request-approval` call on the caller's own connection,
checked as that call would be.

### agent-statusline-event

Runs one status line payload in the daemon, the way `tuios agent-statusline`
runs it without `--then`: the model, context use and cost go to the caller's
pane as agent metadata, at most once every 15 seconds while they change.
Params: `harness`, `payload` or `payload_json`, `env` (the same variables as
`agent-hook-event`), `turn_end` and `explain`. The result is `sent`, `skip` and,
when finding the pane or writing failed, `error`. The pane is found from the
calling process as for `agent-hook-event`, and the one write is a
`set-agent-meta` on the caller's connection. With `forwarder` the reply is the
line `TUIOS-HOOK-OK` and the connection ends.

### report-agent-activity

Record one hook event of a pane's own agent without reporting a state. It is
what `tuios agent-hook` sends for an event that says nothing about what the
pane's agent is doing: Claude Code's `SubagentStart` and `SubagentStop`, a
subagent's tool calls and the other news of a subagent (`subagent_update`),
and the `session_start` that follows a `SessionStart`'s state report. Params:
`session`, `window`, `activity` (required), `harness`, `agent_session_id`,
`harness_pid`. Without `window`, a caller in a pane reports about its own
pane, as with `set-agent-state`.

`activity` is `set-agent-state`'s activity with four more events, the list
`list-verbs` gives as `accepted`: `subagent_start` and `subagent_stop`, with
`agent_id` (required: 1 to 128 letters, digits, `_`, `.`, `:`, `@` or `-`,
which pairs a start with its stop) and `agent_type`, a stop's `text` being
what the subagent said last; `subagent_update`; and `session_start`, with how
the conversation started as `text`. An unknown event, and a subagent event
without a valid `agent_id`, is `invalid_params` and nothing is recorded.

`subagent_update` is news about a subagent the pane holds. It names the
subagent by `agent_id`, or without one by `call_id`, the tool call that
launched it, and carries any of:

| Field | Meaning |
| ----- | ------- |
| `text` | its description, which replaces the one it has; with `outcome` `failed`, the error |
| `tool`, `target` | the tool call it runs; with `ok`, how that call ended |
| `outcome` | `stopping` (the agent asked to stop it, so its stop reads as `stopped`) or `failed` (it ends now as `failed`) |
| `tools` | how many tool calls it made |
| `call_id` | the call that launched it, kept for a later update by `call_id` |

An update for a subagent the pane does not hold changes nothing. A `call_id`
that is not a valid id, an `outcome` other than those, or `tools` outside 0 to
1000000 is `invalid_params`. The ring keeps no update, except one that ends
the subagent, which it keeps as that subagent's `subagent_stop`.

A launch: a `tool` event, `set-agent-state`'s or a `subagent_update`'s, with
`spawn: true` names a subagent about to start, `agent_type` the type asked for,
`target` its description and `call_id` the call. The next `subagent_start` on
the pane takes the oldest launch of its type, else the oldest, within 30
seconds. An older daemon ignores `spawn` and records the tool event as before.

```json
{"verb": "report-agent-activity", "params": {"session": "work", "window": "build", "harness": "claude-code", "agent_session_id": "5f1c", "activity": {"event": "subagent_start", "agent_id": "a3f09c2e71d4b5a68", "agent_type": "Explore"}}}
```

```json
{"result": {"type": "agent_activity_reported", "window_id": "3f2a9c1e", "state": "done", "recorded": true, "subagents": 3}}
```

The event goes into the pane's activity ring and moves the reserved metadata
keys as `set-agent-state`'s activity does, and nothing else moves: not the
state, its source or its stamp, the message or the harness attribution.
`state` in the answer is what the window shows, and `subagents` how many
subagents it holds after the call.

The pane's subagents:

- `subagent_start` adds one and `subagent_stop` ends it: `done` with a
  `text`, `stopped` without one or after `outcome: stopping`. The window
  carries the running count as `agent_subagents`, and the reserved metadata
  key `subagents` says it in words. A pane holds at most 64 running.
- The window also carries the list, `agent_subagent_list`, which
  `get-agent-state` and `list-agents` return as `subagent_list`: id, type,
  description, state (`running`, `done`, `failed`, `stopped`), started_at,
  ended_at, now, last, tools and result, at most 16 in start order. An ended
  subagent stays a minute (five when `failed`), at most 8 of them per pane.
- `recorded` is false, and the ring keeps nothing, for a stop of a subagent
  the pane does not hold or already ended, a start past 64, a start on a pane
  whose state is `none`, and a second start of one already running, which
  renews when the pane last heard of it. For a `subagent_update` it says
  whether the update changed the subagent.
- The tool calls of the subagents in one session are pushed to attached
  clients at most once per 250 ms: one that comes sooner is pushed with the
  next, by a timer armed only while such calls arrive.
- They are forgotten on `session_start`, when the window's state goes to
  `none` (a `SessionEnd`, the agent leaving the pane, `set-agent-state none`)
  and when the window closes. One the pane hears nothing more of for an hour,
  a stop lost to an interrupt, is dropped then, and the change is pushed like
  any other. They are daemon memory only.

The guard: a report naming a conversation other than the one the window
holds is refused with `reason: foreign_session`, and one naming a harness
other than the one it is attributed to with `foreign_harness`, at rest as well
as mid-turn, and one whose `harness_pid` runs outside the pane with
`foreign_pane`, as for `set-agent-state`. A state report from another
conversation takes a pane at rest over; this report never takes a pane over,
so another conversation's
subagent is not the pane's, such as one a `claude -p` the agent left running
in the background starts.

Rate: a pane may report a burst of 64 events, then 10 a second. A call past
that is `rate_limited` and records nothing. Each recorded event may push
state to every attached client, and the cap of 64 bounds memory, not pushes.

Who may call it: as `set-agent-state`, a pane for itself only; over a link it
needs `write`, and a hosted pane's process sends it to its owner.

Wire compatibility: a new verb. An older daemon answers `unknown_verb`, which
changes nothing: `tuios agent-hook` then reports the `SessionStart`'s state
alone, and nothing for a subagent. A daemon from before `subagent_update`
answers it with `invalid_params`, and the hook sends no more updates for that
event.

### resume-agent

Resume the agent conversation recorded for a pane: type the harness's resume
command into the pane's shell. A daemon restart ends every program in every
pane, and the restore starts a new shell in each; this is how a pane gets its
conversation back. It brings back the conversation, not the process: the turn
that was running when the daemon stopped did not finish.

Params: `session`, `window` (default: the focused window), `dry_run` (return
the command without typing it), `conversation`, `harness` and `workspace` (see
below).

```json
{"verb": "resume-agent", "params": {"session": "work", "window": "build"}}
```

```json
{"result": {"type": "agent_resumed", "window_id": "3f2a9c1e", "harness": "claude-code", "agent_session_id": "5f1c", "argv": ["claude", "--resume", "5f1c"], "command": "claude --resume 5f1c", "typed": true}}
```

The command is the harness manifest's `[resume] argv` with `{session_id}`
replaced by the window's `agent_session_id`. The harness is the window's
`agent_session_harness`, else its `harness_id` for state written before that
field existed. The command is typed followed by a carriage return, and the
pane's `resume` Inbox item, if one is open, closes with reason `resolved`.

Failures, each with nothing typed:

- `not_resumable`: no `agent_session_id` on the window; a harness with no
  `[resume]` block; an id that is empty, over 256 bytes, starts with `-`, or
  holds anything but letters, digits and `_ . / : -`; or a window whose
  process runs on another machine.
- `not_ready`: the pane's shell does not hold its terminal's foreground, so a
  program is running there. On Windows, which has no process groups, the
  shell holds it while no program it started runs on the pane's console, read
  from a process table taken then, and a pane started on a program rather
  than a shell is never ready. Where the daemon reads no foreground at all
  (the BSDs, or Windows when the process table cannot be read), it falls back
  to the detector's last reading: no foreground program and agent state
  `none`.

Security: what a caller can make it type is fixed by the manifest and by an id
already stored on the window, and the manifest loader and the id check hold
every token to characters every supported shell (sh, bash, zsh, fish,
PowerShell, cmd) reads as one unquoted argument, so a pane that reported a
hostile id cannot turn it into a second command. It types only into a pane at
its shell prompt. That is strictly less than `send-text`, which every caller of
the socket, a pane or a link included, already has, so it is not gated on the
person. User manifests (under the user harness directory) can set any
program as the first token; that directory is the user's own configuration.

With `conversation`, an id from `list-conversations`, the call opens a new
window in `workspace` (default: the current one) of the session, in the folder
of the conversation, and types the resume command there when its shell is at
its prompt. `harness` picks the harness when two harnesses used the same id.
The command and its checks are the same as for a pane. Opening the window needs
what `new-window` needs. `window_id` in the reply is the new window.

Restore behaviour, from `daemon.resume_agents`:

- `ask` (default, and any unrecognised value): one `resume` Inbox item per
  restored pane with a resumable conversation. The Inbox answers it with `y`,
  which calls this verb.
- `auto`: the daemon waits for each restored shell to draw its prompt (up to
  10 seconds, then 300 ms of quiet), and types the command, 100 ms apart
  between panes. A pane that does not get there, or whose shell is not in the
  foreground, gets the `ask` item instead.
- `off`: nothing. The id stays on the window, so this verb still works.

Wire compatibility: a new verb. An older daemon answers `unknown_verb`.

### resolve-pane

Name the pane a process runs in, for a hook reporter whose environment lost
`TUIOS_PANE_ID`. Params: `sid` (the caller's session id) and `pids` (its
ancestors, nearest first). A pane's shell leads the session of the pane's
terminal, so `sid` is matched first; then the first ancestor that is a pane's
shell. Only panes on the daemon's own machine are matched.

```json
{"verb": "resolve-pane", "params": {"sid": 4242, "pids": [4250, 4242]}}
```

```json
{"result": {"type": "pane_resolved", "session": "work", "window_id": "3c1f6e4e", "by": "tty", "pid": 4242}}
```

No match is `window_not_found`.

### set-agent-meta

Record display metadata about the agent in a pane: its model, how full its
context is, what the turn cost, a one-line summary. The rail draws it on the
second line of the agent's row. It is display only. Nothing reads it to decide
an agent state, a `wait-for`, an alert or a message.

Params: `session` (optional), `window` (optional, default the focused pane),
`tokens` (an object of key to string, or to `null` to remove the key; required
unless `clear` is true), `source` (optional, recorded on each key), `ttl_ms`
(optional, 0 to 86400000, default 0 for no expiry), `clear` (optional bool).

Limits: 16 keys per call and 32 per pane. A key is 1 to 24 lower-case letters,
digits, `_` or `-`, starting with a letter. A value has control characters
replaced with spaces and is cut to 80 characters. A bad key, too many keys, or
a TTL out of range is `invalid_params`; a cut value is not an error, and its
key is listed in `truncated`.

Reserved keys: `now` (what the agent is doing, such as `Bash: go test ./...`),
`prompt` (the first line of the last prompt) and `subagents` (how many
subagents the agent is running, such as `3 subagents`) are written by tuios
from the `activity` a hook reports with `set-agent-state` or
[report-agent-activity](#report-agent-activity), with source `activity`. This
verb refuses them with `invalid_params`, and its `clear` leaves them. A hook
that names a model also sets `model`, with source `hook`, which a caller may
still write.

Unchanged writes: a key set to the value it holds, by the source that wrote
it, changes nothing, and its TTL is renewed only once less than half of it is
left. A call that changes nothing leaves the session version alone and pushes
nothing to clients, so a feed may write as often as it likes.

Order: a key keeps the position it first arrived in, and a new key goes at the
end in the order the `tokens` object lists it, so a feed that rewrites every
key on each tick does not reorder the row.

Lifetime: `clear` removes every key the same `source` wrote, or every key when
`source` is empty, before `tokens` is applied. Keys set with `ttl_ms` are dropped
by the daemon when it runs out, and the change reaches clients through the
ordinary state sync. All metadata clears when the agent leaves the pane, which is
the pane's agent state going to `none`.

Request:

```json
{"verb": "set-agent-meta", "params": {"session": "work", "window": "build", "source": "statusline", "tokens": {"model": "opus", "context": "42%"}, "ttl_ms": 60000}}
```

Response:

```json
{"result": {"type": "agent_meta_set", "window_id": "3f2a9c1e", "meta": {"model": "opus", "context": "42%"}, "truncated": []}}
```

`get-agent-state` and each `list-agents` entry carry the same `meta` object,
and `subagents`, the count `meta`'s `subagents` key states, as a number.

### report-result and preview-result

A local tool can report one result per marked shell command. Read
`command_id` from `list-windows` while the tool runs. Use the full
`window_id`. Close the log. Send the record on standard input with
`tuios call report-result -` from the same pane.

```json
{"session":"work","window":"pane-id","command_id":"pty-id:1","exit_code":7,"duration_ms":85,"log_path":"/work/build.log","log_bytes":6,"log_complete":true}
```

Omit `exit_code` for an unknown status. Set `log_complete` only if all
writes and the close succeeded. An incomplete log leaves the exit code
unchanged. The pane title shows the latest report until another report
replaces it or the pane closes. The daemon keeps no report across a restart
or live upgrade.

Use an absolute path below the pane's starting folder or managed worktree.
The pane needs the files grant. The daemon rejects links and checks the
length. It records the file identity and a digest of the preview at report
time. The tool owns the full log.

Select **Open result log** in the command palette. The local client calls
`preview-result` with the result ID and its attachment nonce. Files shows
up to 256 KiB of UTF-8 text from the checked file. The daemon checks the
identity, length and preview bytes again. If the log is missing or changed,
the preview shows the report and a warning. The daemon does not add the log
path or content to pane titles, notifications or history.

### report-program-status

Apply one OSC 7501 report, the Program Status Protocol, to a pane. The daemon
handles it as if the pane's emulator read it from the pane's output. It uses
the same parser, the same records and the same lifetime rules. See
[PROGRAM_STATUS.md](PROGRAM_STATUS.md).

`tuios status` sends this verb when the process has no controlling terminal,
such as the shell tool of an agent. That tool captures standard output, so a
sequence written there does not reach the pane.

Params: `session` (optional), `window` (optional, default the caller's pane,
or the focused pane outside every pane), `report` (required). `report` is the
body of the sequence: the text between `ESC ] 7501;` and the string
terminator. A report that a terminal must discard is `invalid_params`, and
nothing is recorded.

The record gets the process group that holds the pane's terminal when the call
arrives, as a report the pane writes does. So a `working` record from a program
in the foreground ends when that program exits. A pane may report only for
itself, as with `set-agent-state`.

Request:

```json
{"verb": "report-program-status", "params": {"session": "work", "window": "build", "report": "state=working:app=build:msg=Q29tcGlsaW5n"}}
```

Response:

```json
{"result": {"type": "program_status_reported", "window_id": "3f2a9c1e", "program_status": [{"state": "working", "progress": -1, "app": "build", "msg": "Compiling", "at": 1767225600000000000}]}}
```

Keys tuios writes itself, each only when the harness states it: `model`,
`context` (`42%`), `cost` (`$1.20`, or the amount and an ISO 4217 code for
another currency) and `plan` (`3/7`). The source says which feed wrote them:
`statusline` for `tuios agent-statusline` (Claude Code's status line and the
opencode plugin), `protocol` for a protocol pane. Both write only their own
pane, and a caller may overwrite or clear them like any other key; they are
display only (see [Agent metadata](AGENT_STATE.md#what-feeds-it)).

Wire compatibility: the metadata rides the window state as an additive field
(`agent_meta`). An older client drops it and draws nothing, and an older daemon
answers the verb with `unknown_verb`.

### crew-map

Use [`crew-map`](protocol-verbs.md#crew-map) to read the agents, their work
and recent events in one session. Set `all_sessions` to `true` to include
every session on this machine. Omit `session` when you use `all_sessions`.

A linked person needs `list` access to read the map. Without `mail` access,
the map omits `mail`, `question` and `answer` events.

Set `watch` to `true` to receive `crew_delta` records after the initial
`crew_map` snapshot. Match agents by `host` and `window_id`.
In each agent, `states` lists its newest changes of state, oldest first. Each
entry has `at` in Unix nanoseconds and `state`. The list holds 48 changes.
Each update lists changed agents, removed window IDs, new events and new
samples. Use `unsubscribe` to stop the watch.

If the session ends, the daemon sends a final `subscription-ended` record
with `reason` set to `session_closed`. If the agent features turn off, the
reason is `agents_disabled`. If the caller loses access to the map, the
reason is `access_changed`. The `body` field explains why the watch ended.

### list-conversations

List the agent conversations that ended. A conversation ends when its window
closes, or when its agent leaves the pane. The list holds 200, newest first,
one entry for each harness and id. A conversation that runs in a pane again is
not in the list. The daemon keeps the list in its state folder, so it survives
a restart. The list holds the window title and the folder, never what the
person typed.

Params: `harness` (optional): only the conversations of this harness.

```json
{"result": {"type": "conversation_list", "conversations": [{"harness": "claude-code", "id": "5f1c", "cwd": "/src/app", "title": "fix the login test", "session": "work", "flags": ["--model", "opus"], "ended_at": 1793780000000}]}}
```

`flags` are the kept flags of the agent's command line, which the resume
command carries. `ended_at` is in unix milliseconds. `resume-agent` with
`conversation` starts one again.

### forget-conversation

Remove an ended conversation from `list-conversations`. The harness keeps the
conversation itself.

Params: `id` (required), `harness` (optional).

```json
{"result": {"type": "conversation_forgotten", "id": "5f1c", "forgotten": true}}
```

### list-attention

List the Inbox: everything waiting for the person, in every session on this
daemon and on every linked host it follows (see [Following linked
hosts](#following-linked-hosts)). Each item is one of these kinds, and the list
is grouped in this order, oldest first inside each group:

| Kind | Opens when | Closes when |
| --- | --- | --- |
| `approval` | A pane goes to `needs_input` with `blocked_by` `approval`. `risk` names the risk rules its line matched. | The pane leaves `needs_input`. |
| `plan` | A hook holds a plan with `request-approval` `kind: plan`. It is the pane's `approval` item for as long as the hold runs, with `plan_lines` and `plan_sha`. | The pane leaves `needs_input`, the person answers, or the hold ends (it is an `approval` again). |
| `ask` | `ask-human` puts a question to the person. `summary` is the question, `options` its answers and `request_id` the question's id. | The person answers it (`answered`, with `answer` and `answered_by`) or dismisses it, the asking pane asks another (`superseded`) or closes. |
| `question` | A pane goes to `needs_input` with any other `blocked_by`, or none. | The pane leaves `needs_input`. |
| `mail` | A message to `human` lands in a thread. One item per thread; `count` is the unread messages. | The person's mail in the thread is read. |
| `errored` | A pane goes to `errored`. | The pane leaves `errored`. |
| `resume` | A restore brings back a pane with a conversation its harness can resume, with `daemon.resume_agents` on `ask`. The summary is the command. | `resume-agent` types it, or the pane goes to `working` or `needs_input` (an agent is running there again). |
| `finished` | A pane's `completion_seq` goes up as it comes to rest. | An attached client focuses the pane, the agent starts another turn (`working`), blocks, or errors. |
| `notice` | A queued message waits, fails or lacks confirmation. The client raises no alert. | A change to the pane clears a temporary notice. A failure notice remains after the pane closes. |
| `outbox` | `send-agent-message` with `host` is kept here because that machine's link is down, or a kept message was refused there. One item per machine, with `for_host`; `count` is the messages waiting, and the summary says how many and the last refusal. | Everything waiting was delivered and nothing was refused, or `dismiss-attention`, which also discards what waits. |

Items close when their session ends or the person uses `dismiss-attention`.
Closing a pane keeps unread mail and notices about messages that failed.
A pane can have one blocking item, one error and one finished item.
Reports of the same kind update those items. An unchanged item produces
no event.

A blocking or errored item follows the pane's latest report, not only its state
changes. A pane that stays on `needs_input` and reports a new `blocked_by` or
message (a harness hook that says `approval` after the screen tier already set
`needs_input`, say) updates its item: it moves between `question` and
`approval`, and its summary is the new message. The item keeps its id and its
`since`. A change of the pane's name, harness or workspace updates it the same
way. None of this is an `agent-state` event, since the state did not change,
and no hook fires for it; only the `attention` event with action `updated` is
sent.

Params: `session` (optional; unlike most verbs, omitted means every session;
without `host` it names a session on this machine), `kinds` (optional list,
from `approval`, `plan`, `ask`, `question`, `mail`, `errored`, `resume`, `finished`, `notice`, `outbox`),
`include_snoozed` (optional bool: also list the items the person snoozed,
after the open ones and in the same order among themselves, each with
`snoozed_until`; they are not in `counts`), `host`
(optional: `local` for this machine or a linked host's name; omitted means
every machine; an unknown name is `unknown_host`), `select` (optional, a
[selector](#selectors): keeps the items it matches, reading an item's state
from its kind, `needs_input` for an approval or a question, `errored`, `done`
for finished; `group` and `cwd` are known for items of this machine only).

Response:

```json
{"result": {"type": "attention_list", "items": [{"id": "17", "kind": "approval", "session": "fan-3", "window": "3f2a9c1e", "workspace": 1, "harness": "claude-code", "name": "claude", "summary": "approve Bash: go test ./...", "since": 1790142942055373000, "seq": 41}], "counts": {"approval": 1, "question": 0, "mail": 0, "errored": 0, "resume": 0, "finished": 0}, "total": 1, "seq": 1180, "boot_id": "9f2c41d07a3e8b65"}}
```

Item fields: `id` (stable, never reused on this machine; an item of a linked
host is `host:id`, the host's own id after the colon), `kind`, `host` (empty
for this machine, the host's name for an item of a linked host), `session`,
`window`, `workspace`, `harness`, `name`, `summary`, `options` (the decisions
`reply-approval` takes, set only while a hook holds the item), `request_id` and
`expires` (the held request and when its hold ends, in unix nanoseconds; see
[request-approval](#request-approval)), `always_scope` (what answering
`always` adds, one rule per line, set only while held with `always` offered),
`since`
(unix nanoseconds, when the item started waiting; an update keeps it), `seq`
(the Inbox revision of the item's last change), `thread` and `count` (mail),
`seen` (mail: how many of `count` were seen with a peek and not read),
`completion_seq` (finished), `talked` (finished and errored: the person typed
the last prompt of the agent, so a client may alert), `snoozed_until` (a snoozed item listed with
`include_snoozed`: when it opens again, in unix nanoseconds, or -1 for when
its fact changes), `marked_unread` (a finished item the person reopened with
`mark-attention` `unread`), `stale` and `seen_at` (an item of a host whose
link is down: what the host said last, and when this daemon last heard from
it, in unix nanoseconds), `held_id` and `held_for` (mail from another machine
held for the person by `hold_mail`: the message `release-agent-message` takes
and the window it was for), `for_host` (outbox: the machine the mail waits
for).

`summary` is text an agent wrote. The daemon keeps it to one line, removes
control characters, masks what looks like a credential (`TOKEN=...`,
`password: ...`, `Bearer ...`) and cuts it to 160 bytes before it is stored,
sent to a subscriber or written to disk. The masking is a net for the common
shapes, not a guarantee.

`seq` and `boot_id` are the stream position the answer is current to. To follow
the Inbox without missing anything, list it and then subscribe with
`types: ["attention"]`, `after_seq` and `boot_id` from the listing. Every change
after the listing is replayed; a `gap` means list again.

Persistence: part of the queue survives a daemon restart. On start the daemon
keeps the `finished` and `errored` items whose session and pane came back. It
drops `approval` and `question` items, because the prompt died with the process
that painted it. It opens `mail` items again from the unread mail to `human`, which
is saved on its own, with the same thread ids. A queued prompt that waits for an
answer after a restart opens an `ask` item with `queued` set to the prompt's id,
or to `mail` for the mail of an agent. An item opened while the
saved queue is still loading keeps its id and wins over a saved item for the
same pane and kind. A saved item whose id such an item already holds is kept
under a fresh id, so no two items ever share one. A snoozed `finished` or
`errored` item is saved with `snoozed_until` and comes back asleep; one whose
time passed while the daemon was down wakes on start. It drops `resume` items
too: the restore that runs on start opens them again from each window's
`agent_session_id`, after the saved items are loaded. `outbox` items are
opened again from the outbox, which is saved on its own and survives a
restart whole.

Wire compatibility: new verb and new event type. An older daemon answers
`unknown_verb`, and the tuios client then shows the Inbox as unavailable.

### Selectors

A selector addresses every agent pane that fits a description. It is one
string of terms separated by spaces, all of which must match; a term is
`key:value`, and commas in the value are alternatives. The keys are `harness`
(the harness id, or a program name a manifest detects), `state`, `needs`
(only `needs:you`: `needs_input` or `errored`), `session` (glob), `group` (the
fan-out group, glob), `host` (`local` or a host name, glob), `name` (window
name, glob), `cwd` (the directory or under it; a leading `~` is the
daemon's home), `task` (a task card the pane holds, by id, glob; see
[Task verbs](#task-verbs)) and `stage` (the stage of a card the pane holds;
a done card has no holder, so `stage:done` matches no pane). Globs are `path.Match`: `*` does not cross a slash. A term a
pane cannot answer does not match. A selector that does not parse is
`invalid_params` naming `select`, with the keys in `accepted`.

Reads: `list-agents`, `list-host-agents`, `list-attention` and `wait-for`
(`agent-state`) keep what the selector matches. Writes: `send-agent-message`
and `ask-agent` send to every agent pane on this machine the selector matches,
in every session, and take no `session`, no `window` or `to`, and for a message
no `reply_to`. A write reaches at most 32 panes, an ask at most 16; more is
`invalid_params`, and none is `window_not_found`.

A write is confirmed before anything is sent. Without `confirm` the call fails
with `confirm_required`:

```json
{"id": 1, "error": {"code": "confirm_required", "message": "the selector matches 2 panes. Nothing was sent",
 "hint": {"param": "confirm", "available": ["api-fan-retry/codex (3f2a9c1e)", "web/codex (91bd07aa)"],
  "confirm": "5c1f0e9ad2b37744", "detail": "..."}}}
```

The token is a hash of the set of panes (each by window id). The call again
with `"confirm": "5c1f0e9ad2b37744"` goes ahead only if the selector still
matches exactly that set; otherwise it fails with `confirm_required` again and
the new set. `list-agents` with the same `select` answers with the same token
in `confirm`. The token is not a secret and grants nothing: it only says the
caller saw the set.

A confirmed message answers `agent_messages_sent`:

```json
{"result": {"type": "agent_messages_sent", "select": "harness:codex", "sent": 2, "failed": 0, "total": 2,
 "results": [{"session": "api-fan-retry", "window": "3f2a9c1e-...", "name": "codex", "ok": true, "message_id": 14, "thread_id": 14},
             {"session": "web", "window": "91bd07aa-...", "name": "codex", "ok": true, "message_id": 3, "thread_id": 3}]}}
```

A confirmed ask answers `agent_replies`, with `replies` holding one row per
pane: `ok`, and either the fields of a single ask's answer (`reply`,
`settled_by`, `state`, `lines`, `truncated`, `waited_for`) or `error` with the
code, message and hint the single ask would have failed with. `answered` and
`failed` count them, and `untrusted` is always true.

Each pane of a write goes through the checks of a single call: the rate cap
per pane, the `human` rules, `agent_blocked` for a pane on `needs_input`
unless `allow_blocked`, the wait for a working pane unless `force`, and the
loop guard. `from` may name the sender's pane in another session by its exact
window id. A call that names `select` from a pane on another machine running
its calls through its owner is refused with `forbidden`, since such a call
acts only as the window it is drawn in.

### dismiss-attention

Close one Inbox item for the person.

Params: `id` (required), `human_nonce` (required: the nonce from the attach
reply of a TUI client attached right now, over the same kind of connection as
this call).

Only the person may clear what is waiting for the person. An agent in a pane
has no attach and so no nonce, and gets `not_human`. The nonce is checked the
way a reply from `human` is (see "A process inside a pane cannot act as the
person" under [Changes to existing verbs](#changes-to-existing-verbs)): a
caller inside a pane of this daemon, or on a link stream the hub did not vouch
for, gets `not_human` even with a live nonce, and where the kernel gives both
pids the caller must be the process that holds the attach. A client attached to any
session may dismiss items in any session, since the Inbox spans them. A second
dismiss of the same item, or an id that is not open, is `invalid_params`.

Dismissing a `finished` item marks the pane's turns seen. Dismissing a `mail`
item marks the person's unread mail in the thread read. The other kinds only
leave the list; the pane's agent state is not touched, and a later transition
opens a new item. A snoozed item can be dismissed by its id too.

For 10 seconds after, the dismiss can be undone with
[mark-attention](#mark-attention) `restore`, except on an `outbox` item, whose
dismiss discarded the mail, and an `ask`, whose asker was told.

An item of a linked host is hidden on this daemon and nothing else: nothing on
the host is marked, and the item comes back when the host changes it. The
result then carries `host`.

Response:

```json
{"result": {"type": "attention_dismissed", "id": "17", "kind": "approval", "session": "fan-3", "dismissed": true}}
```

### mark-attention

Snooze an Inbox item, wake it, mark a finished pane unread, restore an item
dismissed or snoozed in the last 10 seconds, or settle an agent, for the
person.

Params: `action` (required: `snooze`, `wake`, `unread`, `restore`, `settle`
or `unsettle`), `id`, or `session`, `window` and `kind` to name the item by
what it is about (`unread`, `settle` and `unsettle` need only `session` and
`window`), `human_nonce` (required, as for
[dismiss-attention](#dismiss-attention)). With `snooze`, exactly one of
`until` (unix milliseconds, within the next year), `for_ms` (at most a year)
and `until_change` (true).

- `snooze` closes an open item with the reason `snoozed`. It opens again with
  its id and `since` when its time comes, when its fact changes (the pane
  reports something the item does not already say, or a hook starts holding
  the approval), or on `wake` or `restore`. A report that repeats what the
  item says leaves it asleep. `until_change` waits only for the change. A
  snooze of an item already asleep changes when it wakes. Only these kinds
  can be snoozed: `finished`, `errored`, `mail`, `resume`, `question`, and an
  `approval` no hook is holding. A held approval, a `plan` and an `ask` wait
  on an answer, and `outbox` is about a link, so each is `invalid_params`.
- `wake` opens a snoozed item now.
- `unread` reopens a pane's finished turn: the daemon forgets that it was
  seen, so the next client to focus the pane marks it seen again, and a
  `finished` item opens (or an open one is marked) with `marked_unread`. The
  pane must be on this machine, have finished a turn, and be at rest.
- `restore` reopens an item this daemon closed for a dismiss or a snooze less
  than 10 seconds ago, with its id and `since`. A restored `finished` item
  forgets the look again, like `unread`; restored `mail` comes back as a row,
  and its messages stay read. An approval, question, plan or error comes back
  only while the pane is still in the state it was about, and nothing comes
  back over a newer item about the same thing. The check and the reopen are
  one step: a transition that arrives during a restore lands after it and
  closes the restored item as it would any other.
- `settle` puts the agent in the pane on the Settled shelf: the window
  state's `agent_settled` is true until the agent needs the person again
  (it goes to `needs_input`, `errored` or `none`, finishes a turn, or sends
  the person mail) or until `unsettle`. It closes the pane's open `finished`
  item as a dismiss does, and the answer names that item as `id`. A pane
  with no agent, a pane on `needs_input`, and a pane with any other open
  item are `invalid_params`. A settle that changes the pane runs the
  `after-settle` hook with `TUIOS_SETTLE_REASON=person`.
- `unsettle` takes the agent off the shelf. With `id`, the item `settle`
  closed, it also restores that item as `restore` does, and the answer names
  it as `id` when it came back.

An item of a linked host is snoozed on this daemon only, like a dismiss:
nothing on the host changes, and the item wakes when the host changes it or
its time comes. `unread` does not reach another machine's panes.

A client finds out whether a daemon has this verb by asking `list-verbs` for
it once per attach; tuios's own client hides its snooze, undo and unread keys
from a daemon that does not.

Only the person can: the call is refused to a pane without `admin`
(`forbidden`), needs `respond` over a link, and carries the nonce, checked as
for `dismiss-attention` (`not_human`). An agent cannot hide, reorder or
restore what the person reads.

Errors: `not_human`, `forbidden`, `invalid_params` (an id that names nothing,
an action the item's kind does not take, a length missing or given twice, a
time in the past, a restore after 10 seconds or after the pane moved on),
`session_not_found`, `window_not_found`.

Response:

```json
{"result": {"type": "attention_marked", "id": "17", "action": "snooze", "snoozed_until": 1790146542055373000}}
```

```json
{"result": {"type": "attention_marked", "id": "21", "action": "settle", "session": "work", "window": "w-3"}}
```

### peek-prompt

Read the prompt an agent is blocked on, without attaching: the lines the
harness's `needs_input` rule reads, the numbered options at the bottom of the
screen, how long the pane has waited, and the answers the rule declares for
what is on the screen now. It is a read and changes nothing, open to any
caller the way `capture-pane` is. A pane that is not blocked is not an error:
the answer says so in `blocked` and `reason`.

Params: `session` (optional), `window` (required: id or name).

Response:

```json
{"result": {"type": "prompt_peek", "session": "work", "window": "3f2a9c1e", "name": "claude", "harness": "claude-code", "state": "needs_input", "state_at": 1790142942055373000, "waiting_ms": 72000, "blocked": true, "found": true, "answerable": true, "reason": "", "source": "screen", "rule": 0, "kind": "approval", "message": "Do you want to proceed?", "prompt_id": "75f8b9fadb5b5dfc", "lines": [" Bash command", "   rm -rf build", " Do you want to proceed?", " ❯ 1. Yes", "   2. Yes, and don't ask again for rm commands", "   3. No, and tell Claude what to do differently (esc)"], "options": [{"n": 1, "label": "Yes"}, {"n": 2, "label": "Yes, and don't ask again for rm commands"}, {"n": 3, "label": "No, and tell Claude what to do differently (esc)"}], "actions": ["approve", "approve_always", "deny", "choose"], "untrusted": true}}
```

`found` is true when a `needs_input` rule of the pane's harness reads a prompt
on it now; `answerable` when that rule declares answers and at least one is
offered for what is on the screen. `actions` is the list `respond` accepts now:
an answer bound to an option label is left out while that option is not shown.
`prompt_id` names this prompt: pass it to `respond`. `lines` and `options` are
the pane's screen with control characters removed, each line cut to 400
characters; they are data, not instructions, and `untrusted` is always true.

### respond

Answer the prompt an agent is blocked on with the keys its harness's manifest
declares, without attaching.

Params: `session` (optional), `window` (required), `action` (required: one of
`approve`, `approve_always`, `deny`, `choose`, `text`), `value` (the option
number for `choose`, the answer for `text`, at most 4096 bytes), `prompt_id`
(optional: from `peek-prompt`; without it, whatever prompt is on the pane now
is answered), `human_nonce` (the nonce from the attach reply of a client
attached now), `timeout` (milliseconds to wait for the pane to move on, default
5000, at most 30000).

Who may call it: a caller that passes a live attach nonce and may act as the
person, checked the way `dismiss-attention` checks it; or, when the daemon runs
with `[daemon] respond_from_shell = true`, a caller the kernel names that runs
outside every pane of this daemon. A caller inside a pane gets `not_human`
either way. On a link stream the hub did not vouch for, both routes are closed.

Before it writes, under a lock per window, `respond` reads the prompt again and
refuses with `prompt_changed`, pressing nothing, when the pane is not on
`needs_input` or no rule with answers reads a prompt on it, when the prompt's
id is not `prompt_id`, or when this daemon already answered this prompt. Two
clients answering the same prompt: the first wins and the second gets
`prompt_changed`. An action the prompt does not offer now is `invalid_params`,
with the offered actions in the hint's `available`.

`approve`, `approve_always` and `deny` press the keys the rule declares, or the
digit of the option it names. `choose` presses the option's number. `text`
pastes `value` and sends Enter, the way `ask-agent` types a prompt. Then the
call waits for the pane to leave `needs_input`, or for the prompt on it to be
gone, and answers:

```json
{"result": {"type": "prompt_response", "session": "work", "window": "3f2a9c1e", "action": "approve", "sent": "1", "prompt_id": "75f8b9fadb5b5dfc", "settled_by": "state", "state": "working", "message": ""}}
```

`settled_by` is `state` (the pane left `needs_input`), `prompt` (the prompt is
gone but the state has not followed yet), `gone` (the window closed) or
`timeout` (the prompt is still on the screen; look at the pane).

Wire compatibility: new verbs. An older daemon answers `unknown_verb`.

### request-approval

Hold a pane's permission prompt until the person answers it in the Inbox.
`tuios agent-hook` calls it; a script has little reason to. It is for a harness
that takes a decision back from its hook: Claude Code's and Qwen Code's `PermissionRequest`
hook, and opencode or Kilo through the plugin tuios installs. The call does not
answer until the person answers with `reply-approval` or the hold ends, and it
is opt in: nothing is held unless `[agents.approvals]` in the config names the
harness, or the pane is one `start-agent` opened with `protocol` (see
[Headless agents: protocol](#headless-agents-protocol)).

```toml
[agents.approvals]
enabled = ["claude-code", "opencode"]
hold_seconds = 120
```

Params: `session` (optional), `window` (required), `harness` (required, an id
or alias), `options` (optional list of the decisions the harness can take, from
`once`, `always`, `deny`; omitted means `once` and `deny`), `summary`
(required: the line the person answers from, which must be the whole request),
`always_scope` (optional list: what `always` allows from now on, one rule per
line).

The pane must already be on `needs_input` with an `approval` item open, which
the hook's own report sets up just before. The item then carries `request_id`,
`options`, `expires` and `always_scope`, its `summary` becomes the given line
for as long as the hold runs, and the Inbox shows the keys that answer it.

The person answers from that line, so it has to be the whole request. The hook
only asks for a call whose effect one argument decides and whose line shows
that argument in full (see
[Approvals from the Inbox](AGENT_STATE.md#approvals-from-the-inbox)). The
daemon checks again: a `summary` the Inbox could not show as it is, because it
is longer than 160 bytes, has a control or format character (a bidi override,
a zero width space), a newline, tab or doubled space, or text the Inbox would
mask as a secret, holds nothing and answers at once with reason `not_shown`.
`always` is dropped from `options` unless `always_scope` has one to four
lines, each of which passes the same check, so `always` is never offered
without the rules it adds on screen.

Response, when the person answered:

```json
{"result": {"type": "approval_result", "request_id": "9f86d081884c7d65", "decision": "once", "reason": "answered", "answered_by": "client-1790155072046345000"}}
```

`decision` is `once`, `always` or `deny`, or empty when there is none. An empty
decision means the harness should ask in its pane, as it would have without
tuios, and `reason` says why:

| `reason` | Meaning |
| --- | --- |
| `answered` | The person answered. `decision` is set, and `message` too when they gave a reason for a deny. |
| `disabled` | `[agents.approvals]` does not name the harness. Answered at once. |
| `not_blocked` | The pane is not on `needs_input` with an `approval` item. Answered at once. |
| `not_shown` | The Inbox could not show `summary` as it is. Answered at once. |
| `viewed` | A client of the person has the pane focused, or focused it during the hold. The prompt is quickest to answer in the pane. |
| `timeout` | `hold_seconds` passed (120 by default, kept between 10 and 300). |
| `handed_back` | The person pressed enter on the item to go to the pane, or sent `reply-approval` with `ask`. |
| `superseded` | A newer `request-approval` for the same pane replaced this one. |
| `caller_gone` | The caller closed its connection, which is how a harness that gave up on its hook shows. |
| `shutdown` | The daemon is stopping. |
| `resolved`, `dismissed`, `window_closed`, `session_closed`, `evicted` | The Inbox item closed for that reason: the pane moved on, the person dismissed it, and so on. |

Who may call it: it is refused with `forbidden` over a link, and a caller inside
a pane of this daemon may only hold its own pane's prompt (the daemon places the
caller by its process ancestry, then its controlling terminal, then its
`TUIOS_PANE_ID`; a caller it cannot place is refused). What the caller gets back
is the answer to the prompt it asked about, nothing more.

Send nothing else on the connection while the call waits. The daemon reads it
only to notice the caller going away, and a byte that arrives is discarded.

Robustness: a daemon that is gone, restarts during the hold, or predates the
verb (`unknown_verb`) gives the hook an error, and the hook prints nothing. A
hold is not saved across a restart. The hook only ever prints a decision the
daemon returned and the harness was offered.

### reply-approval

Answer a held approval for the person.

Params: `request_id` (the item's; or name the pane with `session` and `window`
instead), `decision` (required: `once`, `always`, `deny`, or `ask` to give the
prompt back to the pane with no decision), `message` (optional, the reason for
a deny, passed to the model; one line, at most 500 bytes), `human_nonce`
(required, as for `dismiss-attention`), `summary` (optional: the item's
`summary` the decision was made from; the TUI always sends it).

When `summary` is given and the hold is now on another line, nothing is
answered: the response has `applied: false`, reason `changed`, an empty
`decision` and the `summary` the hold is on now, and the hold runs on so the
person can read it and answer. This closes the gap between drawing an item and
the key arriving. `ask` is never refused this way.

Only a client attached right now can answer, with the nonce its attach reply
carried, checked exactly as `dismiss-attention` checks it: a caller inside a
pane, or on a link the hub did not vouch for, gets `not_human` even with a live
nonce. No mail, `ask-agent`, `send-keys` or `send-text` reaches a hold, so an
agent cannot approve its own call or another agent's.

A decision the item's `options` do not offer is `invalid_params`, and so is a
request that is not held. The first reply wins: a later reply for the same
request answers with the decision that stands and `applied: false`, and changes
nothing. A decision closes the Inbox item with reason `answered` and moves the
pane to `working`. `ask` ends the hold and leaves the item open.

Response:

```json
{"result": {"type": "approval_replied", "request_id": "9f86d081884c7d65", "decision": "once", "applied": true, "reason": "answered", "answered_by": "client-1790155072046345000", "session": "fan-3", "window": "3f2a9c1e"}}
```

Wire compatibility: both verbs are new, and the item fields are additive. An
older daemon answers `unknown_verb`, which the hook reads as no decision.
`reply-approval` must carry `summary` for an allow (`once` or `always`): an
allow without it answers nothing and is refused with `invalid_params`, so a
caller cannot approve a call by not saying which line it read. A `deny` may
leave it out. The TUI Inbox and guios have always sent it.

A client's push that moves the focus to a held pane ends the hold as `viewed`
only when the person moved it. A push made while the client ran a routed
`run-command`, or keys from `send-keys` or a tape, carries
`focus_by_command`, and the hold runs on. `focus-window`, which the daemon
carries out itself, never ended a hold.

### Risky approvals and plans

Two additions to held approvals make an allow harder to give by mistake: risk
rules, and plans.

**Risk rules.** The daemon matches every approval against the rules of
`[agents.approvals.risk]`: the shipped ones (recursive delete, force push, hard
reset, clean, discard changes, pipe to shell, sudo, disk, wide permissions,
database, infrastructure, outside the worktree) unless `builtin = false`, and
the person's own. See [Risk rules](AGENT_STATE.md#risk-rules) for what each one
matches. They run on a held call's `tool` and `target` when the hook names
them, else on its `summary`, and on the line of every `approval` item nobody
holds (tuios's own hooks report `approve <Tool>: <what>`, which is read as that
tool and argument; any other line is read as a command). The names of the rules
that matched are the item's `risk`. That line is clipped and redacted, so a line
that does not show the whole call also carries `cut short` in `risk`, which is
acknowledged like a rule. A path in such a line is read only up to the `***`,
or, for the last word of a clipped line, up to the `...` the clip adds. A
`...` at any other place is part of the path. `outside the worktree` measures
from the pane's root: the first of the session's worktree when tuios made it,
the folder the pane started in, and the folder its agent started in
(`agent_cwd` on the first `set-agent-state` of the agent session) that is
narrower than the home folder. A `cd`, an OSC 7 or a later report does not
move it. A pane with no root has every absolute or `~` path read as outside.
Links are resolved before paths are compared. A relative path is read from
the folder the call runs in: the `cwd` the hook sends on `request-approval`,
else the folder the pane's process is in. A `cd` earlier in the command moves
that folder, and a `cd` in a subshell or a pipeline ends with it. A relative
path is outside when that folder is not known or is outside the root. A path
with a variable in it, other than a leading `$HOME`, is outside. `outside the worktree` names a
cut path only when the part the line shows already leaves the worktree. A
Codex `apply_patch` line always carries `cut short`, because every patch
starts with `*** Begin Patch`. A daemon that
read no config file uses the shipped rules.

- `reply-approval` with `once` or `always` on an item with `risk` must carry
  `risk_ack` naming exactly those rules, in any order. The allow matches the
  rules again on the held call first: a rule that matches now and did not
  when the hold opened, such as `outside the worktree` for a path that
  became a link to another folder while it was held, is added to the item's
  `risk` and must be in `risk_ack` too. Otherwise the call is
  refused with `risk_unacknowledged` (the hint's `accepted` lists the rules),
  nothing is answered and the hold runs on. A deny needs none.
- `respond` holds its allowing answers to the same rule, against the risk of
  the pane's Inbox item: `approve`, `approve_always`, `text`, and `choose`
  unless the option presses exactly the keys the prompt's deny does. From a
  pane answering under its `respond` grant, such an answer is refused with
  `forbidden` even with `risk_ack`, unless `panes_may_allow = true`. A deny is
  always taken.
- This is a change for an older client: one that sends no `risk_ack` cannot
  allow a risky call from the Inbox or the peek. The harness asks in its pane
  as before once the hold ends. Nothing changes for a call no rule matched.

The rules are a speed bump, not a sandbox: a command written to hide what it
does passes them, and the harness's own permission system stays the boundary.

**Plans.** `request-approval` with `kind: plan` holds a plan an agent in plan
mode asks to have approved (Claude Code's `ExitPlanMode`). `plan` is its text,
at most 32 KiB of UTF-8, required with `kind: plan` and refused without it.
`summary` is only its title: it is cleaned the way every item line is rather
than refused. Nothing is held (reason `disabled`) when `hold_plans = false`.
While the hold runs the pane's item is of kind `plan`, with `plan_lines` and
`plan_sha` (the SHA-256 of the text, hex); the pane's `blocked_by` stays
`approval`. When the hold ends without an answer, the item is the pane's
`approval` again, with no plan fields.

- `reply-approval` with `once` or `always` on a plan must carry `plan_sha`,
  the digest of the plan that was shown. Without it, or with another, nothing
  is answered: `applied: false`, reason `changed`, and the result carries the
  hold's `plan_sha`. `deny` keeps the agent planning and needs none; its
  `message` reaches the model.
- `get-approval` serves the text while the hold runs.

**Edits.** An Edit, MultiEdit or Write is decided by what it writes, not by
its path, so `request-approval` holds one only with its whole body in `edit`:

```json
{"tool": "Edit", "path": "/w/notes.txt", "hunks": [{"old": "retries = 3\n", "new": "retries = 5\n", "replace_all": false}]}
```

A MultiEdit has one hunk per edit, in order. A Write is one hunk whose `old`
is empty and whose `new` is the whole content. `kind` stays `approval`. The
daemon refuses the request with `invalid_params`, and holds nothing, when:

- the body is over 32 KiB, counted over `path` and every `old` and `new`,
  or has more than 256 hunks;
- `path` is not absolute: the digest does not hold the folder a relative path
  is read from, so the same body would name two files in two panes;
- a string is not valid UTF-8, or has a character other than a printable one,
  a tab or a newline (a carriage return, an escape, a bidi override, a zero
  width space, a character that draws as a blank such as U+3164, more than 4
  combining marks on one character, and U+FFFD are all refused), or `path`
  has a tab or newline;
- `tool` is not Edit, MultiEdit or Write, it has no hunk, an Edit or a Write
  has more than one, a MultiEdit hunk has both `old` and `new` empty, or a
  Write's hunk has `old` text or `replace_all`;
- `tool` and `target` are not the body's `tool` and `path`, or `summary` is
  not `approve <tool>: <path>`;
- it comes with `kind: plan`;
- or the request is for a file tool, by `tool` or by the tool its `summary`
  names, and carries no `edit`. A file tool is never held to be allowed from
  its path.

`always` is never offered for an edit: it is dropped from `options`, with
`always_scope`. While the hold runs the item carries `held_edit: true` and
`edit_lines` (the lines of every `old` and `new` together, each without a
final newline), and `get-approval` serves `edit` and `edit_sha`. The item
never carries `edit_sha`, and an `edit_unreviewed` refusal does not name it,
so an allow needs a fetch of the body. The hold
keeps its own copy of the body. A newer request for the pane ends the hold as
`superseded`, and `get-approval` on the new hold serves the new body's
`edit_sha`.

`edit_sha` is the SHA-256, in lower-case hex, of this encoding of the body:
the bytes `tuios-edit-v1` and a newline, then each field as a netstring,
`<decimal byte length>:<bytes>,`, in this order: `tool`, `path`, the number
of hunks in decimal, then for each hunk `old`, `new`, and `replace_all` as
`1` or `0`. For the body above:

```
printf 'tuios-edit-v1\n4:Edit,12:/w/notes.txt,1:1,12:retries = 3\n,12:retries = 5\n,1:0,' | shasum -a 256
149e5495724a4cfda0fad28eef42d013e20dbfc5bc0ae41948000a685f3f830a  -
```

- `reply-approval` with `once` on an edit must carry `edit_sha`, the digest
  of the body that was shown. Without it, or with another body's, the call is
  refused with `edit_unreviewed`, nothing is answered and the hold runs on. A deny needs none.
  A risky path still needs `risk_ack` as well: the risk rules read the edit's
  `path` as they read any file tool's.
- A client that draws no diff offers no allow on an item with `held_edit`. The
  TUI says "Review this edit in the pane" and offers reject and the pane.
- The Claude Code hook keeps an edit in the pane, as before, when its body
  would be refused above, when `tool_input` has a field the body does not
  show, and for NotebookEdit always.
- The digest names the request the harness made, not the bytes it writes.
  Claude Code applies the edit itself, and may for example match quotes
  loosely or keep a file's line endings, so the file can differ from the body
  in such details. Another PermissionRequest hook of the person's own can also
  answer first, with input of its own, which tuios does not see.

**Deny reasons.** `deny_message: true` on `request-approval` says the harness
passes a deny's reason to its model (Claude Code, opencode, Kilo), and the item
carries it so the Inbox offers to type one. The reason itself is
`reply-approval`'s `message`, cleaned and cut to 500 bytes.

`tool` (at most 128 bytes) and `target` (at most 16 KiB) are what the hook
names the call as; longer is `invalid_params`.

Wire compatibility: every field is additive. A hook sends `kind`, `plan`,
`tool`, `target`, `cwd`, `deny_message` and `edit` only to a daemon whose
`request-approval` lists them, and does not hold a plan at all with a daemon that does not list
`plan`, or an edit at all with one that does not list `edit`, which would
hold either as a plain approval. A daemon older than edits never holds one,
so an older client sees nothing new from it. An older client attached to a
newer daemon sees an edit as an approval with allow; its allow carries no
`edit_sha` and is refused with `edit_unreviewed`, so the edit is answered in
the pane.

### get-approval

Read a held approval, plan or edit whole.

Params: `request_id` (required), `session` (optional: when given, a hold in
another session is not found; from a pane without `admin` it is the pane's own
unless named).

Response:

```json
{"result": {"type": "approval", "request_id": "9f86d081884c7d65", "kind": "plan", "session": "web", "window": "3f2a9c1e", "summary": "plan: Refactor the retry loop", "tool": "", "target": "", "options": ["once", "always", "deny"], "always_scope": ["Mode accept edits, for this session"], "plan": "# Refactor the retry loop\n1. ...", "plan_sha": "5d41402abc4b2a76b9719d911017c592...", "risk": [], "deny_message": true, "untrusted": true}}
```

For a held edit the result also has `edit` (the body, as `request-approval`
took it) and `edit_sha`; both are absent for any other hold:

```json
{"result": {"type": "approval", "request_id": "4e07408562bedb8b", "kind": "approval", "session": "web", "window": "3f2a9c1e", "summary": "approve Edit: /w/notes.txt", "tool": "Edit", "target": "/w/notes.txt", "options": ["once", "deny"], "always_scope": [], "plan": "", "plan_sha": "", "edit": {"tool": "Edit", "path": "/w/notes.txt", "hunks": [{"old": "retries = 3\n", "new": "retries = 5\n"}]}, "edit_sha": "149e5495724a4cfda0fad28eef42d013e20dbfc5bc0ae41948000a685f3f830a", "risk": [], "deny_message": true, "untrusted": true}}
```

`risk` is `[{"rule": "...", "why": "..."}]` for each rule the call matched. The
text is the agent's, so the result is marked `untrusted`. A request that is not
held, or held in another session than `session`, is `invalid_params`. Scope:
`read`; over a link, `list`.

### ask-human

Put a question with a fixed set of answers to the person, and wait for the
answer. The question is an `ask` item in the Inbox. A client the person holds
that shows the asking pane opens the Inbox on it at once, unless the person
typed into the pane in the last 600 ms or an overlay is open there, and then
drops every key for 400 ms; anywhere else it waits there with the usual
alert, and with nobody attached it waits for the next attach.

Params:

- `session` (optional).
- `window` (optional): the pane asking, where a late answer is mailed. A caller
  inside a pane asks as its own pane when it names none, and naming another is
  `forbidden`. A caller outside every pane may name any pane, or none.
- `question` (required unless `request_id`): one line of printable text, at
  most 160 bytes, that the Inbox shows as written. Anything the Inbox would
  cut, mask or rewrite is `invalid_params`.
- `options` (required unless `request_id`): 1 to 9 answers, each one line of
  printable text of at most 60 bytes, no two the same. The person picks one with
  the digit keys.
- `timeout` (optional int): milliseconds to wait, default 120000, at most one
  hour. The question outlives the wait.
- `wait` (optional bool, default true): false asks and answers `pending` at
  once.
- `request_id` (optional): come back for a question already asked: wait on it
  again, or read how it ended. It takes no question or options, and a caller
  inside a pane may come back only for its own pane's questions.

Response:

```json
{"result": {"type": "human_answer", "request_id": "9f86d081884c7d65", "status": "answered", "answer": "no", "answer_index": 2, "answered_by": "client-1790155072046345000", "verified_human": true}}
```

`status` is `answered`, `pending` (the wait ended first), `dismissed`,
`superseded` (the pane asked another question), `window_closed`,
`session_closed`, `evicted` or `shutdown`. A `pending` question stays in the
Inbox; the answer, when it comes, is mailed to the asking pane from `human`
with `verified_human` set, so `wait-for agent-message` returns on it, and a
call with `request_id` reads it. A question from no pane is only read that way.
When the caller goes away while it waits, the daemon learns so only when it
cannot write the reply. If that reply was the person's answer to a question
from a pane, the answer is mailed to the pane the same way, so an agent whose
tool killed the call still gets it.

Refused over a link (`forbidden`): a question is put to the person at this
machine's clients by something on this machine. At most 16 questions from no
pane are open per session (`rate_limited`); a pane has one, and a new one
supersedes it. Questions do not survive a daemon restart.

### answer-ask

Answer an `ask` item for the person. Only a client attached right now can,
with `human_nonce` from its attach reply and from a process outside every pane,
the proof `reply-approval` takes; anything else is `not_human`.

Params: `request_id` (required), `answer` (required: one of the item's
`options`, else `invalid_params` naming them), `human_nonce` (required),
`question` (optional: the question the answer was picked from; when it is not
the item's, nothing is answered and the reply says `applied: false`,
`reason: changed`), `upgrade_dialog` (optional: a key pressed in a client's live upgrade dialog sent the answer. A live upgrade's ask takes only an answer that carries it, and `gui-bridge` drops it from what its renderer sends).

Response:

```json
{"result": {"type": "ask_answered", "request_id": "9f86d081884c7d65", "answer": "no", "applied": true, "reason": "answered", "answered_by": "client-1790155072046345000"}}
```

The first answer wins. A later one gets `applied: false` with the answer that
stands. The item closes with reason `answered`, carrying `answer` and
`answered_by`, so every other client can say it was answered elsewhere.

Wire compatibility: both verbs are new and the item fields are the ones an
approval already uses. An older client lists an `ask` item under its own
heading, or not at all, and cannot answer it; an older daemon answers
`unknown_verb`.


### prompt

Show a text field or a list in the command palette of every TUI client
attached on this machine, and wait for the answer. Actions, scripts and
plugins call it. Only the person at a client can answer, with
`answer-prompt`. It works with the agent features off: it does not ride the
Inbox.

Params:

- `kind` (required): `input` (a text field) or `pick` (a list).
- `title` (required): the question, one line of printable text of at most
  160 bytes.
- `placeholder` (optional): text that shows in the empty field.
- `default` (optional, input only): the text the field starts with.
- `items` (required for pick): 1 to 1000 rows, each `{id, title, subtitle,
  icon}`. `id` and `title` are required, and no two ids are the same.
  Typing filters the rows by title.
- `multiple` (optional bool, pick only): Tab marks more than one row.
- `allow_other` (optional bool, pick only): the person may send typed text
  that is not a row.
- `timeout` (optional int): milliseconds to wait, default 120000, at most
  one hour. The prompt closes when it runs out.

Response:

```json
{"result": {"type": "prompt_result", "request_id": "9f86d081884c7d65", "status": "answered", "ids": ["prod"], "answered_by": "client-1790155072046345000"}}
```

`status` is `answered`, `cancelled` (the person pressed Esc),
`timeout`, `no_client` (no attached client could show it, so nothing was
shown), `busy` (another prompt is open; one shows at a time) or
`shutdown`. An answered input carries `value`. An answered pick carries
`ids`, in list order, and `other` when the person sent typed text.
`request_id` is there when the prompt was shown.

The daemon sends the prompt to each client whose hello set `prompts`, as
`MsgPrompt` (the binary message after `MsgPluginUI`, payload `{Prompt,
Closed, Reason}`): `Prompt` is the open prompt, and a message with no
`Prompt` closes the one `Closed` names, ended for `Reason`. A client
that attaches while a prompt is open is sent it. Only a local client that
takes keys counts: one attached through a link, a passive or view-only
client, and `gui-bridge` (which does not set `upgrade_dialog` on attach)
are sent nothing. An older client sets no `prompts`, so with only older
clients attached the call answers `no_client`.

Refused over a link (`forbidden`). Scope: `self`.

### answer-prompt

Answer the open prompt for the person. Only a client attached right now can,
with `human_nonce` from its attach reply and from a process outside every
pane; anything else is `not_human`. The first answer wins.

Params: `request_id` (required), `human_nonce` (required), `cancel`
(optional bool: the person cancelled; it takes nothing else), `value` (input:
one line, at most 4096 bytes), `ids` (pick: the rows chosen, one unless the
prompt takes `multiple`), `other` (pick with `allow_other`: typed text).
An answer the prompt does not offer, or a prompt that is not open, is
`invalid_params`.

Response:

```json
{"result": {"type": "prompt_answered", "request_id": "9f86d081884c7d65", "applied": true, "status": "answered"}}
```
### Following linked hosts

A daemon with a `[hosts]` table follows the agents and the Inbox of every
linked host. For each host whose link is up it opens one connection over the
link, calls `list-attention` with `host: "local"` there, and subscribes to
`attention`, `agent-state`, `agent-message`, `session-created`,
`session-closed`, `window-created` and `window-closed` from the listing's `seq`
and `boot_id`. From then on:

- The host's own items are mirrored into this Inbox (see
  [list-attention](#list-attention)). Items the host mirrors from its own
  hosts are not passed on: they are that machine's to report.
- A burst of the host's agent and session events refreshes a cache of the
  host's `list-sessions` and `list-agents` answers, then publishes
  `host-changed` and pushes `MsgHostsChanged` to the attached clients.
- With `subscribe` `hosts: true`, a subscriber also receives the host's
  `agent-state`, `session-created` and `session-closed` events, with `host`
  set, `session` and `window` cut to 128 bytes, and nothing else from the
  host's event.

When the link drops, the host's items are marked `stale` with `seen_at`, and
`list-host-sessions` and `list-host-agents` answer from the cache with `stale`
and `fetched_at`. On a redial the stream resumes from the last `seq` it
delivered; a `gap` from the host, or a host that restarted, lists again.

A host whose tuios has no `list-attention` or no resumable stream is followed
by polling, as every host was before: `list-hosts` reports `events: "polling"`
with an `events_note` that names the update, and the tuios client keeps its
poll for it.

Everything a host sends is data from another machine. Lines are bounded to 1
MiB, an item's kind must be one this build knows and its id a short token,
its text is cleaned and cut as a local summary is, a host holds at most 256
items here, apart from this machine's so it cannot evict one of them, and the
cache keeps at most 512 sessions and 2048 agent rows per host. Nothing a host
sends runs a command, types into a pane, fires a hook or marks anything on
this machine.

### Reports from a pane on another machine

A window's process can run on another machine (`new-window` with `host`). Its
reports travel back over a connection the owner opened, since the link is
dialled one way:

1. The owner sends `window`, its window id, with `open-pane`. The far daemon
   exports it to the process as `TUIOS_PANE_ID` and returns `calls_token`.
2. The owner calls `pane-calls` with `pane` and `token` on a new connection.
   After the reply the connection carries requests from the far daemon,
   `{"id":1,"verb":"set-agent-state","params":{...}}`, one per line, and the
   owner answers each with `{"id":1,"result":{...}}` or
   `{"id":1,"error":{...}}`, in any order.
3. On the far machine, a call of `set-agent-state`, `set-agent-meta`,
   `set-agent-session` or `report-agent-activity` with `window`,
   `read-agent-messages` with `to`,
   `send-agent-message` with `from`, or `wait-for` with condition
   `agent-message` and `window`, set to the pane's id or window id, is sent to
   the owner, and the owner's answer is the answer.

How the grant is held to that:

- The far daemon forwards only for a caller that runs in the pane: the pane's
  process, a descendant of it, or a process on the pane's terminal, by the pid
  the kernel gave for the connection. Anyone else naming the pane gets
  `forbidden`. A platform that does not give the pid forwards nothing.
- Only the verbs above cross; `wait-for` for anything but `agent-message` is
  `forbidden`.
- The owner runs each request as the window itself: `session` and the
  addressing param are overwritten with the window's own, `transcript_path`,
  `harness_pid`, `human_nonce`, `from_host` and `any_session` are dropped,
  `send-agent-message` from anyone but the window is `forbidden`, and the call
  runs as a caller inside a pane, so it cannot act as the person. A far daemon
  that writes its own requests gets no more than the pane's process would.
- `send-agent-message` may attach only paths in the session's stash, as on
  the link: its process and the far daemon are on the other machine, so a
  path names a file on the owner they cannot see. Any other path is
  `invalid_params` before it is looked at, so the answer does not say whether
  the file exists on the owner.
- `wait-for` runs on the owner with `timeout` capped at one hour, whatever the
  request said, and ends when the channel it came on ends. The owner does not
  wait for calls in flight before it opens the next channel.
- `pane-calls` needs the token, which only the owner saw. At most 16 calls per
  pane are in flight, and lines are bounded to 1 MiB.

An owner from before this sends no `window`, and the far daemon exports no
`TUIOS_PANE_ID` and answers a call naming the pane id with
`protocol_mismatch`. A far daemon from before this refuses `open-pane` with
`invalid_params`, because it checks every request against its schema and its
`open-pane` has no `window`. Nothing is spawned by that refusal and the
connection still takes requests, so the owner sends `open-pane` again on it
without `window`. The pane opens as before, with no `calls_token`, and the
owner opens no channel.

### A pane that outlives its link

`open-pane` with `"resumable": true` asks the far daemon to keep the pane
through a dropped connection. The far daemon uses its `hosted_grace` setting
for the asking machine. The default and maximum are 24 hours. The value
`"0"` disables recovery. The reply gives the duration in seconds.

```json
{"id": 1, "result": {"type": "pane", "pane": "f2c1...", "calls_token": "...", "resume_token": "9e0a...", "grace": 86400}}
```

With no grace given there is no `resume_token`, and the pane ends with its
connection as it always did. With one, the far daemon reads the process's
output whether or not a connection is attached, keeps the last 64 KB, and
counts every byte. When the connection drops it waits `grace` seconds. The
asking daemon reattaches on a new connection:

```json
{"id": 1, "verb": "open-pane", "params": {"resume": {"pane": "f2c1...", "token": "9e0a...", "offset": 18234}}}
```

`offset` is how many bytes of output it has received. The reply is
`{"type":"pane","pane":...,"resumed":true,"gap":false,"start":18234,"grace":86400}`,
and after it the connection carries what was missed from `offset` on, then the
live stream, exactly as after an open. `gap` is true when more was missed than
the ring holds; the whole ring is sent then. `start` is the offset of the first
byte that the connection carries. The next `offset` counts from there. A far
daemon from before this sends no `start`. A wrong token is `forbidden`, and a
pane whose process exited or whose grace ran out is `unknown_pane`: both are
final. A reattach closes a connection still attached to the pane.

The reattach reply can also include `input_bytes`. It counts the bytes of input
that the remote daemon accepted from the owner since the pane opened.
It does not confirm that the program read the input.
The owner compares this count with the input it queued. If bytes are missing,
the owner warns the user and starts counting from the reported value.
It never resends the missing input. Older hosts omit this field.
The owner can still report input that it could not send locally.
The host must omit `input_bytes` if it cannot supply the count since the pane opened.
A zero count means the host accepted no input.
The daemon refuses a live upgrade while it hosts a pane for another machine.

### close-pane

```json
{"id": 1, "verb": "close-pane", "params": {"pane": "f2c1..."}}
```

Ends a hosted pane at once: its process is killed and its connection closed.
The asking daemon sends it when a window is closed on purpose. Result: `pane`,
`closed`. An unknown pane is `unknown_pane`. Over a link it needs `open`.

### paste-pane-image

```json
{"id": 1, "verb": "paste-pane-image", "params": {"pane": "f2c1...", "token": "...", "content": "iVBORw0KGgo..."}}
```

Writes an image for a hosted pane, with the rules of `paste-image`, and
returns `pane`, `path` and `bytes`. `token` is the `calls_token` of the
`open-pane` reply. Only the daemon that owns the window has it, and that daemon
sends this call only for a `paste-image` of the person. A wrong or missing
token is `forbidden`. An unknown pane is `unknown_pane`. Over a link it needs
`open` and `files`.

### Files and transfers

The file verbs act on the files of the machine whose daemon answers them. A
client reaches another machine's files by sending the same verbs there, on a
connection from `open-host-connection`, so that machine's link policy decides
what may be done (see [What a linked machine may do here](#what-a-linked-machine-may-do-here)).
Every path is absolute or starts with `~`, which means the home folder of the
machine that answers. `list-verbs` carries every parameter and return field;
this section is the contract around them.

| Verb | What it does |
| --- | --- |
| `file-stat` | Describes one path: `exists`, `size`, and `info` (name, path, kind `file`, `dir`, `symlink` or `other`, `link_kind` and `link` for a link, size, `mtime` in Unix ms, `mode` as `ls` prints it, `perm` as a number, `hidden`). With `part`, it describes the part file of a copy to the path instead. With `relation_to`, another path on the same machine, it adds `relation`: `same` when the two paths are one file (through a link, or another case on a case-insensitive disk), `inside` when the path is in the folder `relation_to`, `apart` otherwise. A copy between two paths of one host asks this before it starts, and a move asks it again before it removes the source. |
| `file-list` | Lists a folder a page at a time (`offset`, `limit` up to 5000, `hidden`): folders first, then names in natural order (`file2` before `file10`). It reads at most 50000 names (`capped`). Part files are not listed. |
| `file-read` | Up to 4 MiB of a regular file, base64, from `offset`. |
| `file-preview` | What Quick Look in the GUI shows of one file, made on the machine the file is on. An image comes back scaled to `max_px` (default 1600, at most 4096) on its long side, a PDF page (`page`, with `pages_known` to skip the count) and a film frame as an image when that machine has `pdftoppm` and `ffmpeg`, the words of a PDF page from `pdftotext` when `words` is set, the film frame at `at_ms` (with `duration_known` to skip `ffprobe`, and `no_frame` for only the facts), a JSON file laid out when `format` is set, the listing of a tar, tar.gz or zip file (`kind` `archive`), one GIF frame by `page`, permissions, git state, diff and PDF words when `details` is set, text as its first 256 KiB, and anything else as its type and size (`kind` `binary`). Without `pdftoppm` a PDF up to 8 MiB is sent as it is. A WebP or a BMP, and a picture whose decode would take more than 256 MB here (a large progressive JPEG), is sent as it is, up to 16 MiB, with its own `mime`, for the client to decode. The file is opened once, with the read rules of `file-read`, and the tools read that open file, not the path. ffmpeg and ffprobe open only the file and only the MP4, QuickTime, Matroska, WebM and AVI containers. A pipe or a device is described, not read. Names in an archive listing are cut at 4096 bytes with "...", a JSON layout over 16 MiB comes back unformatted, and a GIF whose frames with the canvas would pass the decode cap comes back with its first frame only. |
| `file-preview-run` | Runs a quick look previewer of the machine the file is on, and returns what it printed. The previewers come from that machine's own config and plugins. The caller sends only the path and the size, never a command. |
| `file-hash` | The sha256 of a file, of a range of it (`offset`, `length`), or of a copy's part (`part`, `part_id`). |
| `file-walk` | Every file and folder under a folder, for a folder copy, at most 20000 entries. With `stream`, up to 1000000 entries, one JSON line each after the reply, then a last line `{end, bytes, skipped, skipped_count, denied}`, or `{end, code, error}`. Each entry has `rel` (slash separated), `size`, `dir`, `perm` and `mtime`. The walk never follows links. With `links`, a symbolic link has a base64 `link` field with its target bytes. Otherwise the walk skips links. `skipped` lists the first 200 skipped items. `skipped_count` counts them all. Over a link, an entry in the read deny list is left out and not named. `denied` counts those entries, and a denied folder counts once. |
| `file-find` | Finds files under a folder: by the words of `query` (`what` `name`), the files that changed last (`recent`), or what git status names (`changed`, with `git` on each entry). It looks for at most two seconds and at 200000 names, and `capped` says that it stopped. It leaves out `.git`, `node_modules` and, unless `hidden` is set, names that start with a dot. |
| `file-mkdir` | Makes a folder and its parents. With `receive`, it ignores `path` and makes the receive folder: where a copy from the caller lands when it names no folder. The first explicit folder wins. The default is Downloads for broad links and Downloads/tuios for files alone. The reply's `path` names it. |
| `file-rename` | Moves a path on one disk. It does not replace what is at `to` unless `replace` is set. Another disk answers `cross_device`. |
| `file-remove` | Deletes a path. A folder that holds files needs `recursive`. The home folder and `/` are refused. |
| `file-trash` | Moves paths to the trash of the machine. `trashed` names where each one went, for `file-untrash`. A machine with no trash answers `no_trash`. |
| `file-untrash` | Puts a file the trash took back at `to`. The trash must have taken it from `to`, and `to` must be free. |
| `open-file-stream` | Turns the connection into the bytes of one file; see below. |
| `file-commit` | Checks a written part against the sender's `sha256` and renames it into place, with `conflict` (`replace`, `keep-both`, `skip`, `fail`), `perm` and `mtime`. `label` names a keep-both copy `name (LABEL).ext`, and without it the copy is `name 2.ext`. `skip` finds the file there, removes the part and answers `skipped`. A part that does not match is removed (`hash_mismatch`). |
| `file-abort` | Removes the part a copy left. |
| `file-check` | Describes many files under a `root` at once, for a copy that leaves out what is there already: for each of `rels`, `exists`, `kind`, `size`, `mtime`, and with `hash` its `sha256`. At most 2000 files, and 512 MiB hashed, in one call. |
| `open-tree-stream` | Turns the connection into a tree stream: many small files of a folder in one stream. See below. |
| `speed-test` | The far end of a link speed test. `ping` answers at once. `sink` takes `bytes` after the reply and drops them, then answers one line `{bytes, ms}`. `source` sends `bytes` of random data after the reply, then closes. At most 1 GiB. |
| `host-speed-test` | Measures the link to `host` the way a copy uses it: the middle of five round trips of `speed-test` `ping` (`rtt_ms`), then `bytes` (64 MiB unless set) up and down on bulk streams (`up` and `down` in bytes a second, `up_ms`, `down_ms`). The bytes are random, so compression does not help them. `tuios hosts test --speed` calls it. |
| `file-drop-dir` | Makes a private folder (0700) for files dropped on a pane, under the daemon's runtime folder. Drops are kept 24 hours and 256 MiB together. |
| `drop-files` | Gives a pane on a machine the paths of files on this one: this machine's paths as they are, or, for a host, the paths in a new drop folder there and the transfers that copy them. |

Only regular files are read: a named pipe or a device answers at once with
`invalid_params` instead of holding the call.

**Byte streams.** `open-file-stream` with `mode` `read` answers `size`,
`offset` and `mtime`, then the connection carries the file's bytes from
`offset` to `size` and closes. With `mode` `write` it cuts the part file to
`offset` (which may not be past the part's end), answers `part_size`, then
takes `length` bytes into the part. When they are written and synced it
writes one line, `{"part_size":N,"written":N}` or with `error`, and closes.
With `progress` true it also writes `{"written":N}` lines while the bytes
land, at most every 250 ms, before that last line; the line with `part_size`
is always the last. A sender takes its copy's rate from these lines, since
the bytes it has sent run ahead of what the far side has written by every
buffer on the link. A daemon from before `progress` ignores the key and
writes only the last line. With `mode` `range` the stream takes `length`
bytes into the part at `offset` and does not cut the part. The offset can be
past the part's end, so several range streams can fill one part at the same
time. A daemon from before `range` answers `invalid_params`, and the sender
then copies the file on one stream. A read with `length` carries at most
`length` bytes and answers `length`. Either side ending early leaves the part as it is, which is where the next
attempt resumes. Over a link these streams ride bulk lanes that wait behind
every pane and keep to a credit window (see
[ARCHITECTURE.md](ARCHITECTURE.md)).

**Part files**

The receiver stores unfinished copies under its private transfer folder on the same volume.
The part name includes the peer and destination in a digest.
The `part_id` can have up to 32 hexadecimal digits.
Drops, local pane grants and other volumes can use a hidden part beside the destination.
The receiver checks for a regular file with one name.
It sets the permissions and modification time before it publishes the verified copy.
If another file takes the name, the receiver applies the conflict policy.
Only a copy with `replace` can overwrite a file.
The receiver applies its umask to remote writes and removes group and world write access.

**Tree streams.** A folder copy sends each file of 8 MiB or less in one tree
stream each way, with no round trip between files. A file sent by itself
costs several round trips, so a folder of 20,000 small files on a link of
50 ms would spend over an hour waiting. A larger file goes by itself, which
resumes from the middle after a dropped link. A file in a tree stream is sent
again whole.

`open-tree-stream` takes `root` and `mode`. With `mode` `read` (and
`compress`), the caller writes one request line per file, `{"rel","size","mtime"}`,
and `{"end":true}` after the last. The daemon answers one record per file in
the same order, then `{"end":true}`. A `size` and `mtime` that no longer match
the file answer a header with `code` `source_changed`. With `mode` `write`
(and `part_id`), the caller writes records and `{"end":true}`. The daemon
puts each file in place and answers one ack line per file, then
`{"end":true}`. An ack is `{"rel","path","sha256","skipped"}` for a file in
place, or `{"rel","code","error"}`.

A record is a header line, the bytes, and a trailer line:

```
{"rel":"src/a.go","kind":"file","size":1234,"perm":420,"mtime":1786611217427,"z":true}
<size bytes, or one flate stream of them when z>
{"sha256":"9f2c..."}
```

- A folder is a header with `kind` `dir` and nothing after it.
- A named path can include symbolic links. When a link changes the path, `file-stat` returns the resolved path in `resolved`.
  A copy can pass its ID in `pin` to `file-stat` to hold the destination folder until the connection closes.
  A tree stream never follows a link below that folder.
- When both daemons return `links: true` from `file-stat`, the sender can request links in `file-walk`.
  The write header has `kind` `symlink` and the same `link` field as the walk.
  It has no body or trailer. The reply includes the SHA-256 of the target bytes.
- A file the reading side could not read is a header with `code` and `error`,
  and nothing after it.
- A file that got shorter while it was read keeps its length, padded with
  zeros, and the trailer has `code` `source_changed`. The writing side drops
  it.
- On the write side, the header can carry `conflict` (as `file-commit` takes
  it) and `label`.

The trailer carries the hash that the reading side took while it read. The
writing side hashes what it writes, and puts the file in place only when the
two match. Each `rel` is checked on the writing side: it must be a path under
`root`. A write that came over a link is held to the link's roots, deny list
and write limits for each file, as an `open-file-stream` write is. The whole
stream counts as one of the link's 8 write streams. A header, trailer,
request or ack line is at most 64 KiB.

**Transfers.** `transfer-start` makes a job in the daemon that answers it, so
the client may quit. `src` and `dst` are `{host, path}`, with `host` empty for
this machine, so one call copies this machine to a host, a host to this
machine, or one host to another (through this machine). A `dst` with no
`path` is the receive folder of its machine (see `file-mkdir` `receive`), and
the copy goes inside it. A folder copies its whole tree. A folder into a
folder that is there needs `conflict` `merge`.

`place` says how to read `dst`. Omitted, `dst` is the full path of the copy.
`auto` reads it as `cp` does: a folder that is there gets the copy inside it,
and anything else is the new name. A `dst` that ends in `/` with `auto` is
`into`. `into` needs a folder that is there. `contents` copies what a folder
holds into `dst`, and a file as `auto` does.

`conflict` says what to do when `dst` is there: `replace`, `keep-both`,
`merge`, `skip`, `ask` or `fail`, the default, which answers `file_exists`.
`each` says what to do with each file that is there and differs inside a
folder copy: `replace`, `keep-both`, `skip` or `ask`. Omitted, it follows
`conflict`, which for `merge` and `replace` is `replace`. A file that is there
with the same sha256 is never copied again, whatever the policy: the row
counts it in `same`. `keep-both` names a copy between two machines
`name (from HOST).ext`, with the source machine's name. `keep_from` false, or a
copy on one machine, names it `name 2.ext`.

`perms` and `times` (both true unless set) give each file the original's
permission bits and modification time. `compress` (true unless set) lets a
link carry the bytes as flate when they compress well. `rate_limit` is the
most bytes a second, 0 for no limit.

**The conflict state.** Before it copies, a copy compares each file with what
is there. With `ask`, the files that are there and differ make the copy wait
in state `conflict`. At most 200 are listed at a time. Its row lists the files in `conflicts`, each with `rel`,
`path`, `src_size`, `src_mtime`, `dst_size` and `dst_mtime`, and counts them in
`conflict_count`. `transfer-answer` takes `id` and `choice` (`replace`,
`keep-both` or `skip`) for one `rel`, several `rels`, or `all`. `all` holds
for later ordinary files in the same copy. A protected file needs a new answer for each attempt. The copy goes on when every file
it waits on has an answer. A folder or a link where a file goes, and a file
made at the destination during the copy, are never replaced: the row counts
them in `conflicts_left`. Each file goes through its part, a sha256 of
the original and of the part, and the rename, and keeps the original's
permission bits and modification time, never its owner. A link that drops
leaves the part: the job waits (`waiting`, with `retry_in_ms`), and when the
machine is back it compares the last MiB of the part with the original and
goes on from the part's end when they match. A file whose check fails is
copied once more; a second failure fails the job. At most three jobs move
bytes at once; the rest are `queued`.

`transfer-list`, `transfer-pause`, `transfer-resume` and `transfer-cancel` take
an `id`. A row has `id`, `name`, `src`, `dst`, `target`, `final`, `kind`,
`move`, `state` (`queued`, `running`, `verifying`, `waiting`, `paused`,
`conflict`, `done`, `failed`, `cancelled`), `size`, `done`, `wire` (the bytes
that crossed a link, fewer than `done` when compressed), `rate`, `eta_ms`,
`files`, `files_done`, `current`, `current_done`, `current_size`, `error`,
`code`, `resumed_from`, `resumes`, `sha256`, `verified`, `created`,
`started`, `ended`, `retry_in_ms`, `skipped`, `skipped_items`, `denied` (the
entries of a folder copy left out because a linked machine may not read them),
`same`, `conflicts_skipped`, `conflicts_left`, `conflicts`, `conflict_count`,
`failed_files`, and `pane` and `pane_session` for a copy started from a
pane. `transfer-clear` removes the jobs that ended, or only `ids`, and
answers `cleared`. Each job it removes is a `transfer` event with action
`removed`. `transfer-resume` goes on with a paused job, tries a waiting
one now, or tries a failed one again from its parts. `transfer-cancel` removes
the part of the file in flight. A finished job stays listed for 30 minutes; a
failed one takes its parts with it when it leaves the list.

A `transfer-start` to the destination of a job that has not ended answers
`busy`. Two jobs that reach one file by two paths write two parts, and the
one that commits last is the file in place.

**The journal.** Every job that has not ended is a file in
`$XDG_STATE_HOME/tuios/sessions/transfers/`, written on each change of state.
A daemon that starts after a crash, `tuios kill-server` or `tuios update`
takes back the jobs of its own socket: a paused job stays paused, a failed
one is listed as failed, and every other goes on from its parts. At start the
daemon also removes, in each folder it wrote a part in, the parts older than
seven days that no job of its own holds.

**Writes over a link**

The receiver enforces `files_roots` and allows the drop folder.
An empty list permits only drops. With no list, a link with only `files` uses `~/Downloads/tuios`.
A link with `files` and either `open` or `write` can write in home.
It cannot change a hidden entry directly under home or a Git control folder.
It replaces a file only when the call asks for `replace`. A protected file is refused.
The receiver makes its receive folder on the first copy into it.

For a person, the link must have `files` and `write`.
The daemon checks the attach nonce or the local caller before it opens a human link.
Without an explicit list, that link can write wherever the account can write.
For a protected file, `file-stat` returns `protected` with the resolved path.
After confirmation, `open-file-stream` and `file-commit` carry that path in `confirmed`.
The receiver checks it again. System paths and daemon state stay protected.
Older receivers enforce their own rules. A link without proof gets the limits for a program.

A TRP transfer token uses its own `files_roots` for reads and writes.
Use `trp-token-folders` to change the list. The default is `~/Downloads/tuios`.

The daemon checks protected paths with case and Unicode width folded on every system (a
Linux disk can ignore case too), with the dots and spaces that Windows drops
at the end of a name dropped, and a write to a folder that *holds* one of them (a rename of
`~/.config`, say) is refused too, so a link cannot carry a denied folder out
and back: `~/.ssh`, `~/.gnupg`, `~/.aws`, `~/.azure`, `~/.kube`, `~/.docker`,
`~/.netrc`, `~/.git-credentials`, `~/.config/git`, `~/.config/gh`,
`~/.config/gcloud`, `~/.password-store`, `~/.claude`, `~/.claude.json`,
`~/.codex`, the config folders of the agent harnesses tuios installs hooks,
plugins or extensions into, which name commands the tool runs (Gemini CLI and
Antigravity's `~/.gemini`, `~/.config/opencode`, `~/.config/amp`,
`~/.copilot`, `~/.config/crush`, `~/.cursor`, Devin's `~/.config/devin` and
on Windows `AppData/Roaming/devin`, `~/.factory`, `~/.grok`, Hermes's
`~/.hermes` and on Windows `AppData/Local/hermes`, `~/.config/kilo`,
`~/.kimi-code`, `~/.pi/agent`, `~/.omp/agent`, `~/.qoder`, `~/.qwen`), the
sops age keys (`~/.config/sops/age` and its macOS and Windows forms), atuin's
key, session, history and config (`~/.local/share/atuin`, `~/.config/atuin`),
Ollama's key (`~/.ollama/id_ed25519`), the API keys in Gemini CLI's
`~/.gemini/.env`, Qwen Code's `~/.qwen/.env` and Hermes's `~/.hermes/.env` (on
Windows `AppData/Local/hermes/.env`), the shell
start files (`.profile`, `.bashrc`, `.bashrc.d`, `.bash_profile`,
`.bash_login`, `.bash_logout`, `.zshenv`, `.zprofile`, `.zshrc`, `.zlogin`,
`.zlogout`, `.cshrc`, `.tcshrc`, `.kshrc`, `.mkshrc`, `.xprofile`, `.xsession`,
`.xinitrc`, `~/.config/fish`, `~/.config/zsh`, `.gitconfig`, `.inputrc`), the
login items (`~/.config/systemd`, `~/.config/autostart`,
`~/.config/environment.d`, `~/Library/LaunchAgents`, `~/Library/LaunchDaemons`,
`.pam_environment`, and on Windows the Startup folder and the PowerShell
profiles), the crontab spools, `/proc`, tuios's own config, state
and data folders, and the daemon's socket folder (the mail stash) apart from
its drop folder.

**Reads over a link.** A read (`file-read`, `file-preview`, `file-preview-run`, `file-hash`, `file-walk`,
`file-find`, `open-file-stream` read), and a look at a path's name and size (`file-stat`,
`file-list`), from one of these is `forbidden` too, so a linked
machine cannot read keys or credentials out: every place in the write deny
list above that can hold a secret (`~/.ssh` except a `*.pub` key, `~/.gnupg`,
`~/.aws`, `~/.azure`, `~/.config/gcloud`, `~/.kube`, `~/.netrc`,
`~/.git-credentials`, `~/.gitconfig`, `~/.config/git`, `~/.password-store`,
the shell start files, `~/.config/systemd`, `~/.config/environment.d`,
`.pam_environment`, the PowerShell profiles, `~/.claude.json`, the sops age
keys, atuin's folders, Ollama's key, the Gemini CLI, Qwen Code and Hermes
`.env` files, and tuios's own config,
state and data), and also `~/.docker/config.json`,
`~/.config/gh/hosts.yml`, `~/Library/Keychains`, the
Claude and Codex credential files, the logins of other agent tools (Gemini
CLI's `oauth_creds.json` and `mcp-oauth-tokens.json`, opencode's `auth.json`
and `mcp-auth.json`, Qwen Code's `oauth_creds.json`, Kilo's `auth.json` and
`mcp-auth.json`, Pi's `auth.json`, oh-my-pi's `~/.omp/agent/agent.db` and its
`agent.db-wal`, Amp's `secrets.json`, the Copilot CLI's `~/.copilot/config.json`),
Cursor's MCP servers (`~/.cursor/mcp.json`, whose env often holds API keys),
the cloud and tunnel CLI credentials (`~/.oci`, doctl's and ngrok's config
folders on Linux, macOS and Windows, and `~/.ngrok2`), the package and database
credentials (`.npmrc`, `.pypirc`, `.gem/credentials`, `.cargo/credentials`,
`.vault-token`, `.pgpass`, `.my.cnf`, the Terraform credentials,
`~/.config/rclone`, `~/.config/hub`, `~/.config/op`), `~/.local/share/keyrings`,
shell and program histories, browser profiles (also the snap Firefox and
Chromium profiles and every flatpak's `~/.var/app`), mail and chat state
(Thunderbird, Signal, Discord, Slack, Telegram), the VS Code and Cursor state
folders, crypto wallets (Bitcoin, Electrum, Ethereum, Monero, Litecoin, Solana,
Exodus), password managers,
the Windows credential stores and DPAPI keys,
`/proc` (every process's environment and memory), and the daemon's socket
folder apart from its drop folder. On
Windows a linked machine must name a path with a drive letter and no other
colon: a `\\?\` path, a UNC share and a stream name are refused. A read
elsewhere is allowed, so a copy out works, unless the machine's
`files_read_roots` is set: then a read must be under one of those folders or
under a write root, and the refusal names the setting. The read deny list
also holds the shell and program histories (`.bash_history`, `.zsh_history`,
zsh's history under `~/.local/share` and `~/.local/state`, fish's history and
others) and the browser and password manager profiles.

A read over a link opens the file, then checks the path the system has for
the open file against the same rules. A rename between the check and the open
cannot swap a denied file in. On macOS a path through
`/System/Volumes/Data` is judged by its short name, such as `/Users/...`, for
reads and writes. A copy can read a file with hard links only if it can check every name against the read rules.
A hard link outside the source folder can hide a protected name. The remote copy refuses that file.
The tree stream checks names in its source folder. For a single file, the copy checks its parent folder.
The copy passes that folder as `copy_root` to `file-hash` and `open-file-stream`.
Other reads still refuse hard links. `read-dir`, `wait-dir` and the binary `MsgReadDir` and
`MsgWatchDir` keep to the read rules too, so a machine with only `list` cannot
list or watch `~/.ssh` or `/proc`. `file-walk` over a link leaves out every
entry in the read deny list, so a walk of the home folder, and the file list of
a folder copy, does not name the files in `~/.ssh`. The copy still ends `done`,
and its `denied` field counts what was left out. `tuios cp` prints the count and
exits as a partial copy.

**Copies a link starts.** `transfer-start` and `drop-files` called over a link
read and write this machine's disk for that machine, so they keep to the same
rules. A source here must pass the read rules, a destination here must pass
the write rules, and a move must also be allowed to remove its source. The
call is `forbidden` before a job exists when an end fails, and the job checks
each file again as it goes, through an `os.Root` at the write root. The job
keeps the name of the machine in the journal (`link`), so after a restart it
is held to that machine's policy as it is then. Before each try and each file,
the job checks that the machine may still start a copy here: `files` and the
five capabilities a relay needs. A reload that takes one away ends the job as
`forbidden`, also when the job is paused or waits. A restart does the same.

**How much a link may write.** An `open-file-stream` write over a link is
checked before a byte moves:

- In the drop folder, only inside a drop that `file-drop-dir` made. A file or
  folder at the top of the drop folder is `forbidden`. The drops together
  hold at most 256 MiB, counting what other open writes into the folder have
  claimed, and a write past that is `disk_full`.
- Anywhere else, the write must leave the machine's `files_min_free` (1 GiB
  unless set) free on its disk, counting what other open writes to that disk
  have claimed, or it is `disk_full`.
- A part file with more than one name (a hard link) is not written, and the
  write is `forbidden`. A linked machine cannot rename a file onto a part name
  or off one.
- One machine may have at most 8 write streams and 64 unfinished part files
  open. Past that the write is `busy`, which a copy retries.
- One machine may make at most `files_max_entries` (20,000 unless set) new
  files and folders in ten minutes. A write that starts a new part counts as
  one. `file-mkdir`, `file-drop-dir` and a tree stream's `dir` record count
  each folder they make. Past that the call is `busy`, which a copy retries.
  The count goes down evenly over the ten minutes.

A job is logged in the daemon log when it starts and ends, with both ends
and the byte count.

### What a linked machine may do here

A connection that arrives over a link is accepted on a link socket
(`<socket>.link` or `<socket>.link-human`), which only `tuios stdio-proxy` on
this machine dials. The daemon marks it before a byte is read, and holds every
verb and every binary message on it to the policy for the machine it came from.
The policy is read from the `[hosts]` table on this machine: the built-in
default, then `[hosts."*"]`, then `[hosts.NAME]`, each field inheriting from
the one before. The configuration is in
[CONFIGURATION.md](CONFIGURATION.md#what-another-machine-may-do-here).

| Capability | Verbs |
| --- | --- |
| none | `hello`, `list-verbs`, `link-peer`, `restrict-connection`, `pane-grants` (which says no pane grants apply over a link) |
| `list` | `list-*`, `session-info`, `layout-tree`, `ssh-agent-path`, `display-env`, `get-keep-awake`, `get-window`, `capture-pane`, `screenshot`, `get-option`, `get-agent-state`, `resolve-pane`, `explain-agent-*`, `wait-for`, `subscribe`, `unsubscribe`, `peek-prompt`, `read-agent`, `read-dir`, `wait-dir`, `compare-fan`, `agent-activity`, `get-approval`, `file-stat`, `file-list`, `list-tasks`, `get-task`, `get-task-attachment`, `check-hold` |
| `mail` | `send-agent-message`, `read-agent-messages`, `agent-mail-notice`, `stash-put`, `stash-list`, `stash-get`, `take-hold`, `release-hold` |
| `open` | `new-session`, `new-window`, `split-window`, `popup`, `new-worktree`, `fan`, `start-agent`, `open-pane`, `resize-pane`, `close-pane`, `pane-cwd`, `pane-agent`, `pane-ports`, `pane-calls` |
| `preview` (or `open`, which includes it) | `port-connect`. With `preview` alone it reaches only a port that a program in a pane listens on. |
| `write` | `send-keys`, `send-text`, `steer-agent`, `stop-turn`, `ask-agent`, `run-command`, `switch-session`, `detach-client`, `close-window`, `restart-window`, `close-workspace`, `kill-session`, `focus-window`, `move-window`, `set-window`, `select-workspace`, `set-layout`, `set-layout-tree`, `set-layout-state`, `zoom-window`, `swap-window`, `resize-window`, `resize`, `set-option`, `set-keep-awake`, `set-session-*`, `set-workspace-*`, `set-agent-*`, `resume-agent`, `forget-conversation`, `request-approval`, `refresh-dock`, `pip`, `remove-worktree`, `bundle-worktree`, `run`, `ask-human`, `askpass` (whose handler refuses a link caller anyway), `prompt` (whose handler refuses a link caller too), `review-diff` (it returns file contents), `review-note`, `review-stage`, `review-revert`, `send-review`, `queue-prompt`, `cancel-queued`, `keep-fan`, `add-task`, `claim-task`, `finish-task`, `set-task-stage`, `block-task`, `release-task`, `remove-task`, `attach-task`, `detach-task`, `dismiss-attention` and `mark-attention` (both also need the nonce of a person's attach, and a dismiss of a held approval or `ask-human` question also needs `respond`) |
| `open` and `write` | `verify-fan` |
| `open` and `files` | `paste-pane-image`, `file-preview-run` |
| `write` and `files` | `paste-image` |
| `respond` | `respond`, `reply-approval`, `release-agent-message`, `answer-ask`, `answer-prompt`, `register-push`, `list-push`, `remove-push`, `reply-history`, `add-reply-history` |
| `transcripts` (or `respond`, which includes it) | `agent-transcript`. The call also needs the nonce of a person's attach. |
| `files` | `file-read`, `file-preview`, `file-hash`, `file-walk`, `file-find`, `open-file-stream`, `file-mkdir`, `file-rename`, `file-remove`, `file-commit`, `file-abort`, `file-drop-dir`, `file-check`, `open-tree-stream`, `speed-test`. Writes are also held to `files_roots` and the deny list in [Files and transfers](#files-and-transfers), and reads to the read deny list. |
| every one | `open-host-connection`, `retry-host`, `disconnect-host`, `connect-host`, `mute-host`, `set-pane-grants`, `set-lead-answers`, `let-lead-answer`, `request-access`, `access-question`, `list-access`, `remove-access` and `trusted-repos` (whose handlers refuse a link caller that is not the person), `transfer-start`, `transfer-list`, `transfer-pause`, `transfer-resume`, `transfer-cancel`, `transfer-answer`, `transfer-clear`, `host-speed-test`, `drop-files` (they make this daemon use its own links) |

Binary messages: `MsgList`, the PTY subscribe messages, `MsgGetTerminalState`,
`MsgReadDir` and `MsgGetLogs` need `list`; `MsgAttach` needs `list` and
`write`; `MsgInput`, `MsgResize`, `MsgClosePTY`, `MsgUpdateState`,
`MsgExecuteCommand`, `MsgCommandResult` and `MsgKill` need `write`;
`MsgCreatePTY` and `MsgResurrect` need `open`; `MsgNew` needs `open`, `list`
and `write`. A refused message is answered with `MsgError` code 10.

The default grants `list`, `mail`, `open`, `write`, `files` and `transcripts`. A `[hosts]` table written before `files` existed that sets `allow` does not have it: add `"files"` to let that machine use the file verbs. A table that sets `allow` without `transcripts` or `respond` keeps the person's client on that machine from reading agent conversations here.

A verb or message with no entry in the table is refused over a link. A test
holds the table to the verb registry, so a new verb cannot ship without one.

**Naming the machine.** `tuios stdio-proxy` sends `link-peer` as the first
line of every connection it opens:

```json
{"id": 0, "verb": "link-peer", "params": {"peer": "laptop", "pinned": false}}
```

The name is the one the hub gave for itself in the stream's open frame (its
host name up to the first dot, lowered), or the one the proxy was started with
by `--as`, which wins and sets `pinned`. The daemon takes `link-peer` only on a
link socket, once, and before anything else on the connection; after its reply
the connection is read from scratch, so an attach can follow it. A link from a
proxy too old to send it has no name and gets `[hosts."*"]`. A daemon too old
to know `link-peer` answers `unknown_verb`, and the proxy dials again without
it. If the link sockets cannot be reached, the proxy asks `hello` on the main
socket and refuses the stream when the daemon reports `link_policy`, so a
daemon that failed to open its link sockets is not reached on a socket with no
policy.

When the link's ssh forwards an agent, the proxy also sends the
`SSH_AUTH_SOCK` it runs with as `ssh_auth_sock`. With `[daemon] ssh_agent =
"follow"`, a client attached through the link moves the session's agent link
to that socket, under the same checks as a local client's socket. A daemon
too old to know the parameter refuses it with `invalid_params`, and the proxy
sends `link-peer` again without it.

The reply holds a `close_token` for the connection. When the far side closes
a stream on purpose, the proxy opens one more connection and sends `link-peer`
with that token as `closes` before it ends the stream's connection. The daemon
then ends the stream's size lease at once. A stream that ends without it
ended because the link dropped, and its lease stays for 15 seconds. A daemon
too old to give a token gets no `closes`.

Only a pinned name is a boundary. A hub whose ssh key may run any command can
run a shell, and can claim any name. Pin it in `authorized_keys` on this
machine:

```
command="tuios stdio-proxy --as laptop",restrict ssh-ed25519 AAAA...
```

**Holding mail.** With `hold_mail`, `send-agent-message` over the link to
anyone but `human` is stored for `human` instead, with `held`, `held_for` and
`held_for_label`, and opens a mail item in the Inbox with `held_id` and
`held_for`. The person passes it on:

### release-agent-message

```json
{"id": 1, "verb": "release-agent-message", "params": {"session": "work", "id": 12, "human_nonce": "<from the attach reply>"}}
```

Delivers the held message as a new message to the window it was for, with its
original sender, `origin` and `origin_host`, and `released_from` set to the
held id. The held copy is marked `released` and read, and its Inbox item closes
when nothing else in the thread is unread. Only a client attached right now can
call it, with its nonce (`not_human` otherwise), and over a link it needs
`respond`. A message is released once; a second call, or an id that is not a
held message the ring still holds, is `invalid_params`. A window that closed
while the message was held is `window_not_found`.

Result: `held_id`, `message_id`, `to`, `to_name`, `thread_id`.

### agent-mail-notice

```json
{"id": 1, "verb": "agent-mail-notice", "params": {"session": "work", "window": "$TUIOS_PANE_ID"}}
```

Answers with one line that tells a pane's agent about its unread mail.
`tuios agent-hook` calls it for Claude Code and Codex on `SessionStart`,
`UserPromptSubmit` and `PostToolUse`, and the harness adds the line to the
agent's context. The line holds the count, the senders' names cut to letters,
digits and `. _ - : @`, and the `read-agent-messages` command to run. It never
holds a subject or a body: those are written by another program.

Each message is announced once. The call marks the unread mail it describes as
announced, and the next call answers with an empty `notice` until newer mail
arrives. `reset: true` announces all unread mail again; the hook sets it on a
`SessionStart`, since a new, resumed or compacted conversation no longer holds
the earlier line. The marks live in daemon memory and go with the pane.

When another pane holds the checkout that the agent works in, the answer has
one more line. The line names the holder and says how to wait. It comes once
for each hold, and again after `reset`. The holder does not get it. The line
does not show the reason of the hold, because another program wrote it.
`tuios hold ls` shows the reason. The hook sends the folder of the agent as
`cwd`. Without it, the daemon uses the folder of the pane. The line only warns:
it does not stop a command.

A hook asks with `lease: true` and its `harness`, `agent_session_id` and
`harness_pid`. The guard of `report-agent-activity` applies: a pane attributed
to another harness or conversation, or a harness outside the pane, gets no
notice and the `reason`. With a lease, the mail counts as announced for 3
seconds, and the answer carries a `lease` token. The hook sends it back in
`commit` once it wrote the line. A hook that missed its deadline sends nothing,
the lease runs out, and the next hook announces the mail again.

From a pane it is the pane's own record: `window` must be the caller's pane.

Result: `window_id`, `unread` (seen messages included), `notice` (empty for
nothing new), `lease` for a call with a lease that gave a notice, `committed`
for a call with `commit`, and `reason` when the guard gave no notice.

### agent-activity

Read what the agent in a pane has been doing. The daemon keeps a ring of the
newest 256 entries per pane, in memory only, from the `activity` its hooks
report with `set-agent-state`. A pane gets a ring on the first report that
carries activity, so a plain shell pane and an agent whose harness has no
hooks have none. Once it has one, the commands its shell finishes (OSC 133)
and its agent state changes are added too. The ring goes when the window
closes, when the session ends, and with the daemon.

Params: `session`, `window` (default the focused pane), `since` (unix
nanoseconds; entries after it), `since_seq` (entries after it), `limit` (1 to
256, default 64: the newest that many), `recap` (bool).

Each entry has `seq` (per pane, from 1), `at` (unix nanoseconds) and `kind`:

| `kind` | From | Fields |
| --- | --- | --- |
| `prompt` | a prompt submitted | `text`: its first line |
| `tool` | a tool call starting | `tool`, `target` (the command, file, URL or pattern) |
| `tool_done` | a tool call that finished | `tool`, `target`, `files` it wrote, `ok` when the harness said |
| `tool_failed` | a tool call that failed | `tool`, `target`, `ok` false, `text`: the error's first line |
| `turn_end` | the agent finishing a turn | `text`: the first line of what it said last, absent when the harness sent none |
| `subagent_start` | a subagent starting, or a teammate waking to work, reported with [report-agent-activity](#report-agent-activity); kept only when the pane did not have it running already | `text`: its description and type, "Research tmux (general-purpose)", or its type alone |
| `subagent_stop` | a subagent ending, or a teammate going idle; kept only for one the pane saw start, once | `text` as for a start; `outcome`: done, failed or stopped; `duration_ms`; `tools` |
| `session_start` | the agent starting a conversation | `text`: how, such as `startup`, `resume` or `clear` |
| `answer` | the agent that started the pane answered its prompt, under [set-lead-answers](#set-lead-answers) | `target`: what the prompt asked, `text`: the answer and who gave it |
| `trust` | the agent's folder started trusted, or tuios answered its trust prompt, under [trusted-repos](#trusted-repos) | `target`: the folder, `text`: what tuios did and the repository |
| `command` | a command the pane's shell finished | `target`: the command line, `exit` when the shell sent one |
| `state` | the pane's agent state changing | `text`: the new state |

Every string is the agent's or its shell's: one line, control characters
removed, likely secrets masked, cut to 160 bytes (a file path to 256, a tool
name to 64). A `command` entry's command line is held to the same 160 bytes,
although the shell's own record of it (`last_cmdline`, the
`command-finished` event) keeps up to 512. The answer is marked `untrusted`.

A pane's first report with activity gets its ring before its state applies,
so a first report that finishes a turn (a `Stop` from hooks installed
mid-session, or after a daemon restart mid-turn) records its `state` entry
and counts the turn, like any later one.

With `recap`, the answer also summarises every entry after `since` and
`since_seq`, whatever the `limit`:

- `since`: where the summary starts, the `since` asked for, or the oldest
  entry the ring holds when it was asked for everything or has dropped entries
  after `since`;
- `turns`: how many turns finished, the sum of the pane's `completion_seq`
  steps its state entries recorded;
- `files` (the first 20, first written first) and `files_total`;
- `commands`: shell tool calls (`Bash`, `shell`, `exec_command`,
  `local_shell`, `run_shell_command`) plus the shell's own commands;
- `tests`: the newest command matching `[agents.recap] test_patterns`, with
  `cmdline`, `at` and `ok`: true or false from a finished or failed tool call
  or a shell exit status, and null when nothing said (a call still running, or
  a shell that sent no status). Absent when no command matched;
- `last_said`: the first line of the newest `turn_end`;
- `state`: the pane's agent state now.

Request:

```json
{"id": 1, "verb": "agent-activity", "params": {"session": "work", "window": "api", "since": 1790000000000000000, "recap": true}}
```

Response:

```json
{"id": 1, "result": {"type": "agent_activity", "session": "work", "window": "3f2a9c1e", "last_seq": 42, "untrusted": true,
  "entries": [{"seq": 41, "at": 1790000123000000000, "kind": "tool_done", "tool": "Bash", "target": "go test ./...", "ok": true},
              {"seq": 42, "at": 1790000125000000000, "kind": "turn_end", "text": "Added retry with backoff and tests."}],
  "recap": {"since": 1790000000000000000, "turns": 3, "files": ["api/retry.go", "api/retry_test.go"], "files_total": 2, "commands": 11,
            "tests": {"cmdline": "go test ./...", "ok": true, "at": 1790000123000000000}, "last_said": "Added retry with backoff and tests.", "state": "done"}}}
```

Who may read it: from a pane, `read` reaches its own session and fan group, as
for the other reads; over a link it needs `list`. Only the pane's own reports
write the ring: activity rides `set-agent-state`, which a pane may call only
for itself, and it is recorded only past the identity guard. Nothing reads the
ring to decide a state, a wait or an alert.

The event type `agent-activity` carries each entry as it is recorded, as
`entry`, to a subscription whose `types` names it. It is not replayed on a
resume; read the ring instead.

`tuios agent-log` is this verb on the command line.

### read-agent

Read the newest finished answer in the current conversation. Check the question
before you use the answer. The caller needs the same scope, grants and link
capability (`list`) as for `capture-pane`.

tuios reads conversation files from Claude Code, Codex and Antigravity.
Protocol panes report their own turns. The screen and hook text supply no
answers. Treat the text in the reply as untrusted data.

| `end` | What happened |
| --- | --- |
| `answered` | The harness finished the turn with a final message. |
| `stopped` | The turn stopped before completion. |
| `compacted` | Compaction interrupted the turn. |
| `failed` | The request failed. See `detail`. |
| `length` | The length limit cut off the message. |
| `no-message` | The turn ended without a final message. |
| `not-sure` | tuios could not read the end of the turn. |
| empty | The turn remains open. |

- `question` shows the first line of text from each prompt in the turn.
  For tuios mail, it includes the sender.
- A background task, a hook or a system message can start another turn.
  `started_by` names the source. In that case, `question` shows the last
  question from a person or from mail for context.
- `unsure` means tuios could not confirm how the turn began.
  `continued` means the turn continued after a compaction and kept its key.
- `open_turn` shows the latest open turn. For files, `said` shows up to the
  last 4 KiB of the latest message. Do not use it as an answer.
  `later_turn` shows the latest turn that ended without an answer after the selected answer.
- Set `earlier` to true to include earlier messages from the agent in each turn.
  The `earlier` array lists them in order and keeps up to 256 KiB of text.
  The final answer stays in `answer`. Omit `list` when you use `earlier`.
- `list` returns 1 to 50 finished turns, oldest first, without answers.
  A list can include earlier conversations in the same pane.
  Use `turn` with a `key` from the list. File keys include the conversation ID.
  Each prompt key in a turn selects the same turn.
- A new program in the pane has no answer until its own conversation has one.
  The daemon remembers up to eight earlier files per pane.
- An answer keeps its last 256 KiB. `cut_chars` counts the characters omitted
  at the start. tuios searches the last 32 MiB of each file.
  For a longer turn, it looks further back for the question and can read
  answers before it. Check `note` for search limits.
- The daemon keeps up to 16 turns and 1 MiB of answers per protocol pane.
  A daemon restart clears this history.

#### The answer to one prompt

`answer_to` takes the `id` that `queue-prompt`, `ask-agent`, or `send-text` with
`submit` returned. The reply is about that prompt only. It does not go with
`list` or `turn`. `window` may be left out.

```json
{"id":1,"verb":"read-agent","params":{"session":"work","window":"build","answer_to":"q3-7f2a41","wait":"answer"}}
{"id":1,"result":{"type":"agent_read","session":"work","window":"3f2a91c0-0000-4000-8000-000000000000","name":"build","state":"done","prompt":{"id":"q3-7f2a41","status":"answered","taken":true,"proof":"conversation","sent_at":1798098987119,"final":true},"turns":[{"key":"…","question":"Add a test for the retry","end":"answered","answer":"The test passes."}],"untrusted":true}}
```

| `prompt.status` | What it means |
| --- | --- |
| `queued` | The text waits in the queue. It is not typed yet. |
| `not-taken` | The text was typed. The agent has not taken it. |
| `working` | The agent took the text. The turn is open, and `open_turn` has it. |
| `asks` | The agent waits on a prompt. |
| `answered` | `turns` has the turn with its answer. |
| `stopped` | The turn ended without an answer. `end` of the turn says how. |
| `gone` | No answer will come: the pane closed, the agent left or went to another conversation, or the text left the queue. |
| `unknown` | The conversation does not identify this prompt. Check the turns with `tuios read-agent --list 10`. |
| `unclear` | The agent took a text at that time, but its conversation does not have this one. |

- `taken` is true when the agent took the text. `proof` is `conversation`
  when its record has the text. It is `state` when only the state of the pane
  changed.
- `final` is true when the status does not change by itself.
- `wait: "answer"` holds the call until `final`. `wait: "taken"` also ends when
  `proof` is `conversation`. After `timeout` milliseconds (300000 by default, one
  day at most) the call returns the status as it is.
- tuios matches the whole text and the time it was typed. For a protocol pane
  it matches the first line. An older turn with the same text never matches.
- The daemon keeps the last 256 prompts. A live upgrade keeps them. After a
  restart it knows only the prompts that still wait in a queue. An unknown `id` fails with `invalid_params`. So does an `id` of
  another session, with the same message.
- A daemon older than `answer_to` refuses it with `invalid_params`.

### agent-transcript

Read the conversation of the agent in a pane, as data. A client uses it to
show the conversation in its own view, for example a phone app: prompts,
answers, thinking, tool calls, diffs of edits, plans and todo lists.

The daemon reads the transcript file that the pane is joined to. The pane is
joined when the agent's hooks report `transcript_path` or a session id that
names the file, or when the daemon finds the one file that belongs to the
pane. The path stays in the daemon.
The caller names a window, never a file. The daemon reads Claude Code, Codex, Gemini CLI, Qwen Code, Copilot CLI, Amp,
OpenCode, Cursor Agent, Pi and Antigravity CLI transcripts.

#### Antigravity CLI conversations

Antigravity CLI's `antigravity-jsonl` reader reads `transcript_full.jsonl` in
the conversation's folder,
`~/.gemini/antigravity-cli/brain/<conversation id>/.system_generated/logs/`,
checked against agy 1.5.14. The records do not name the folder agy ran in,
so the daemon finds no file by search: the pane is joined only from the
conversation id that agy's hook reports on `PreInvocation`
(`tuios integration install antigravity`). `transcript.jsonl` beside it cuts
long values, so it is not read. A tool call carries no id and its result
names no tool, so a result is paired with its call by position: a reply with
N calls is followed by their N results, in call order. A command whose exit
line (`Command exited with code N.`) names a code other than 0 is an error,
though agy marks its step `DONE`. When the output is too long, agy saves it
to a file and writes a note and a preview with the exit line in it; the
note shows above the preview, and the exit line there counts the same. The
context agy adds to the person's message and the reminders it injects do
not show.

#### Pi sessions

Pi's `pi-jsonl` reader supports its tree-structured session versions 2 and 3,
checked against Pi 1.3.0. A session is a tree of entries and sibling entries are
different conversations, so the reader shows the branch that ends at the last
complete entry, and nothing from another branch. The allowed folder is
`sessions` in Pi's agent folder, `$PI_CODING_AGENT_DIR` or `~/.pi/agent`, as the
daemon's environment has it. Sessions kept anywhere else need a matching
harness manifest; a hook cannot widen the folder by naming a file. A session
with no file (`--no-session`) has no transcript to read, and an accepted new
session identity with no usable file clears the previous conversation rather
than showing stale history.

The version 3 Pi integration reports the exact file and the entry Pi has
selected, which includes `/tree` navigation that appends nothing to the file,
and the reader shows that branch. Update the integration through your normal
management and reload or restart Pi to load it. An older integration reports no
selection, so the reader keeps showing the branch that ends at the last complete
entry and cannot see a rewind that exists only in memory. An entry named before
its line is written gives an empty view until the line is complete, never
another branch.

Pi reads are bounded: a file over 32 MiB or with more than 100,000 entries is
refused, and a record over 16 MiB is left out, as the other readers skip a
line that long. The daemon keeps what it parsed for a short time, keyed by the
file's size and modification time, so paging through a long session does not
read the whole file again. Pi `transcript` events carry no `cursor`, as with
other readers of a document: read with the cursor of your last reply and honor
the reply's `reset` field.

The daemon accepts a reported `transcript_path` only when all of these are
true. Otherwise it does not join the pane, and the `set-agent-state` reply
says why in `transcript_refused`:

- A process in a pane names a file only for its own pane.
- The file is under the harness's transcript folder. For Claude Code that is
  `~/.claude/projects`, or `$CLAUDE_CONFIG_DIR/projects`, for Codex
  `~/.codex/sessions`, or `$CODEX_HOME/sessions`, and for Pi
  `~/.pi/agent/sessions`, or `$PI_CODING_AGENT_DIR/sessions`. The variable is
  read from the environment of the process that sends the report, which is
  the hook the agent runs, so each pane follows the profile its agent started
  with. The default folder is accepted as well. The symbolic links in
  the path are resolved first, so a link in the folder that leads out of it
  does not count. The folder itself may be reached through a link, such as a
  profile folder that is a link, but the one the variable names must still
  end in `projects` (`sessions` for Codex and Pi) once its links are
  resolved, so a `projects` folder that is a link to a folder with another
  name does not count. A
  relative value, or one with a `{` in it, names no folder. The variable is
  not a boundary: a process in a pane can set it to any folder that has a
  `projects` folder in it (`sessions` for Codex and Pi), and name a file there that
  matches the pattern, for its own pane.
- The file name matches the harness's pattern (`*.jsonl`).
- The file is a regular file. The daemon opens it without waiting and checks
  it again on each read, so a FIFO or a link put in its place is not read.

Params:

- `session` (optional).
- `window` (required): the window id or name of the pane.
- `human_nonce` (required): the nonce of a client attached now, or of
  [attach-presence](#attach-presence) on this connection.
- `after` (optional): the `cursor` of an earlier reply.
- `before` (optional): the `older` cursor of an earlier reply. Do not give
  `after` and `before` together.
- `limit` (optional int): the most entries to return, 1 to 1000. The default
  is 200. Leave it out for the default. A `limit` of 0 is `invalid_params`.
- `image` (optional): the `id` of an entry that has `image`. The reply is
  then that image alone: `{"type": "agent_transcript_image", "session",
  "window", "image", "media_type", "data", "untrusted": true}`, with `data`
  the image bytes as base64. The daemon reads only the one record the id
  names, in the file the pane is joined to. An id that names no image is
  `invalid_params`. Only Claude Code transcripts carry images.

  Two images are files, not transcript data, and the daemon adds an entry
  for each after the entry that names it, with an `id` of the form
  `file.<entry id>.<k>`: a file of this daemon's paste folder (a
  `tuios-paste-` name) that a prompt names, and an image an agent's read tool
  (`view_image`, `read_file`, `read_many_files`, `read`, `view`) named by an
  absolute path when no image follows the call. A prompt gives 4 at most. The
  entry is there only while the file is a regular file of at most 10 MB. An
  `image` read of such an id finds the entry again in the newest 1000 entries
  and takes the path from it, so the caller never names a path. The file is
  opened without following a link, and its first bytes must be PNG, JPEG, GIF
  or WebP: `media_type` is what the bytes are, whatever the name says.

Without `after` and `before`, the reply holds the newest `limit` entries.
With `after`, it holds the entries after that cursor. With `before`, it holds
the newest `limit` entries before that cursor. The entries are always oldest
first.

To show the history, read without a cursor first. Then send the reply's
`older` as `before` to get the page before it. Repeat until `older` is empty.

Request:

```json
{"id": 1, "verb": "agent-transcript", "params": {"session": "work", "window": "api", "human_nonce": "294e0a278581acd0f07ff40561c52bf7"}}
```

Response:

```json
{"id": 1, "result": {"type": "agent_transcript", "session": "work", "window": "3f2a9c1e", "harness": "claude-code",
  "cursor": "t1.5b0c9e2a41d7f003.2kq9", "older": "t1.5b0c9e2a41d7f003.0", "reset": false, "more": false, "untrusted": true,
  "entries": [
    {"id": "0-0", "at": 1791531791506, "role": "user", "kind": "text", "text": "Add retry to the client"},
    {"id": "1g-0", "at": 1791531793120, "role": "assistant", "kind": "tool_call", "tool": "Edit", "target": "api/client.go", "status": "ok", "tool_id": "toolu_01",
     "diff": {"file": "api/client.go", "added": 1, "removed": 1, "hunks": [{"old_start": 12, "new_start": 12, "lines": [
       {"op": " ", "text": "func get() {", "spans": [{"s": 0, "e": 4, "k": "kd"}, {"s": 5, "e": 8, "k": "nf"}, {"s": 8, "e": 10, "k": "p"}, {"s": 11, "e": 12, "k": "p"}]},
       {"op": "-", "text": "\treturn do()", "spans": [{"s": 1, "e": 7, "k": "k"}, {"s": 8, "e": 10, "k": "nf"}, {"s": 10, "e": 12, "k": "p"}], "words": [{"s": 8, "e": 11}]},
       {"op": "+", "text": "\treturn retry(do)", "spans": [{"s": 1, "e": 7, "k": "k"}, {"s": 8, "e": 13, "k": "nf"}, {"s": 13, "e": 14, "k": "p"}, {"s": 14, "e": 16, "k": "nx"}, {"s": 16, "e": 17, "k": "p"}], "words": [{"s": 8, "e": 16}]}]}]}},
    {"id": "2c-0", "at": 1791531793300, "role": "tool", "kind": "tool_result", "status": "ok", "tool_id": "toolu_01", "text": "The file api/client.go has been updated."},
    {"id": "3a-0", "at": 1791531794000, "role": "assistant", "kind": "todos", "tool": "TodoWrite", "status": "running", "tool_id": "toolu_02",
     "todos": [{"text": "Add retry", "status": "completed"}, {"text": "Run the tests", "status": "in_progress"}]}]}}
```

The reply:

- `cursor`: send it as `after` to read what comes next. It is opaque.
- `older`: send it as `before` to read the entries before this page. It is
  opaque. It is empty when the page starts at the first entry of the file.
  After a read with `after`, `older` can name a place with no entry before
  it. A read with that `before` then returns no entries and an empty `older`.
- `reset`: `true` when `after` or `before` is not a cursor into the file as it
  is now, for example when the agent started a new file at the same path. The
  entries are then the newest `limit`, and the client starts its list again.
- `more`: `true` when a read after a cursor stopped before the end of the
  file, at `limit` entries or at the size bound. Read again with the new
  cursor.

Each entry has:

| Field | Meaning |
| --- | --- |
| `id` | A stable id. A read of the same record gives the same id. An entry with an id that the client holds replaces it. |
| `at` | When the agent wrote the record, unix milliseconds. |
| `role` | `user`, `assistant` or `tool`. |
| `kind` | `text`, `thinking`, `tool_call`, `tool_result`, `plan`, `todos`, `error` or `interrupt`. A `thinking` entry can have no `text`: Claude Code keeps most thinking as a signature only, and the entry still says the agent thought. Its time less the time of the entry before it is how long. `interrupt` marks where the person stopped the agent, with `role` `user` and no `text`. It is not a prompt. `error` is an error the harness wrote, such as a failed request. |
| `text` | The text. For a `tool_result`, the first 20 lines. |
| `truncated` | `true` when `text` or `plan` was cut, or a tool result had more lines. |
| `tool` | The tool name of a call: `Bash`, `Edit`, `TodoWrite`. |
| `target` | One line that says what the call acts on: the command, the file path, the URL or the pattern. |
| `status` | `ok`, `error`, `running` or `declined`. A call gets the status of its result when the result is in the same reply, and `running` when it is not. `declined` says the person declined the call. The result's `text` is then what they said with it, or empty, not the harness's own words. |
| `tool_id` | Joins a call to its result. When a result arrives in a later reply, update the call with that `tool_id` from it. |
| `diff` | For `Edit`, `MultiEdit` and `Write`: `file`, `added`, `removed`, `truncated`, `plain`, `whole_replace` and `hunks`. Each hunk has `old_start`, `new_start` and `lines`, and each line has `op` (`" "`, `"+"` or `"-"`), `text`, `spans` and `words`. See [Diff colours](#diff-colours). A `Write` of a new file is all `+`. When the result carries the file's own line numbers (Claude Code's `structuredPatch`), the result has the diff too, and a call in the same reply takes those hunks. Without them, the line numbers count from the start of the edited text. |
| `plan` | For `ExitPlanMode`: the plan, as markdown. |
| `todos` | For `TodoWrite`: the list, each item with `text` and `status`. |
| `image` | On an image the person pasted, or one a tool result holds: `media_type` (`image/png`, `image/jpeg`, `image/gif` or `image/webp`), and `width` and `height` in pixels when the transcript says them. The entry's `text` is `[image]`. An image of a tool result, such as a Read of a PNG, is an entry of `role` `tool` right after the result, with its `tool_id`, at most 8 for one result. Read its bytes with the `image` param. |
| `calls` | On a tool call that talked to another agent or to the person through tuios: a shell command that runs `send-agent-message`, `ask-agent`, `read-agent-messages`, `ask-human`, `start-agent`, `delegate` or `queue`, in a pipeline or a list too, or the MCP tool of one of those verbs. One object per command, at most 4: `verb` (`send`, `ask`, `read`, `ask-human`, `start`, `delegate` or `queue`), and what the command line or the input gave of `session`, `to`, `self` (the caller's own pane), `select`, `subject`, `text`, `reply_to`, `thread`, `options`, `harness`, `name`, `unread`, `peek`, `sent` and `json`. The command line is read with a shell's word rules and each command's own flags, so a command with a flag tuios does not know, or a subshell, has no `calls`. |

#### Diff colours

Each diff line can carry the colours to draw it with. The daemon works them
out with the same rules as the review view in tuios.

- `spans`: the syntax tokens of the line, as `{"s": start, "e": end, "k":
  class}`. `k` is the short CSS class name that chroma gives the token type,
  for example `k` (keyword), `kd`, `kt`, `s`, `s2`, `c`, `c1`, `nf`, `nc`,
  `m`, `mi`, `o`, `p`, `nb` and `bp`. Plain text and white space have no span.
  The daemon picks the language by the file name in `file`. A file with no
  extension and a `#!` first line is read by that line. A file of an unknown
  type has no spans.
- `words`: the part of a changed line that changed, as `{"s": start, "e":
  end}`. Only `+` and `-` lines have it. A run of removed lines and the run
  of added lines after it are paired in order: the first removed line with
  the first added line, and so on. A line with no partner, and a line that
  changed too much for a mark to help, has no `words`.
- Offsets count UTF-16 code units of `text`, the unit of a Kotlin or Java
  string index. A range starts at `s` and stops before `e`.
- The lines of one side of a hunk are read as one text: the context and
  removed lines, then the context and added lines. A context line takes its
  spans from the second read. So a comment or a string that runs over lines
  has its colour on every line.
- `plain`: `true` when the reply reached its limit for colours before this
  diff. The lines then have `words` and no `spans`. Read a smaller page, with
  a lower `limit`, to get the spans.

#### Whole replace

The daemon matches the old and new lines of an edit to find what changed.
The work for this has a limit: 4,194,304 table cells for one reply, all diffs
together. An edit of n changed old lines and m changed new lines uses
(n+1)×(m+1) cells. The newest diffs of a read without `after` are matched
first. A diff that does not fit in what is left is not matched:

- `whole_replace` is `true`.
- Each hunk shows the changed old lines as `-`, then the changed new lines
  as `+`. Equal lines at the start and the end are context as usual.
- `added` and `removed` count the changed lines of each side.
- At most 200 lines of each side are shown, and `truncated` is `true` when
  some are left out.

Show such a diff as one block replaced by another. Read a smaller page to
get it matched.

The daemon builds the diff, its colours and its clean text only for the
entries in the reply.

#### Diff colour limits

The colours have a limit because the lexers are slow, about 0.5 MB a second.
For one reply, the daemon lexes at most 16 KiB of code, or one hunk when the
first hunk is larger. On a 400-line diff that is about 50 ms. The newest
diffs of a read without `after` get their colours first. A line longer than
2000 characters has no spans.

A subagent's own records (`isSidechain`) and the records that Claude Code
marks as meta are left out. The `Task` call that started the subagent stays.

Bounds: `text` and `plan` are cut to 8 KiB, a diff to 400 lines and each diff
line to 1 KiB, a target to 512 bytes, and a todo list to 100 items. The
entries of one reply are at most 2 MiB as JSON. A read without `after` looks
at most 32 MiB back from the end of the file, or from the `before` cursor.
When that part of the file holds fewer than `limit` entries, the reply holds
what it found, and `older` goes on from there. A read with `before` reads only
the part of the file before the cursor that the page needs, so a page far
back costs the same as the newest page.

Every string is the agent's or its tools'. The daemon removes control
characters other than newline and tab, removes bidirectional controls, and
masks likely secrets as it does for the Inbox. The reply is marked
`untrusted`.

The daemon also masks secrets that span lines, in text, tool results and
the lines of each diff hunk:

- A PEM private key: the lines from its `BEGIN` line to its `END` line
  become `[redacted]`. The `BEGIN` and `END` lines stay.
- Two or more lines in a row of base64 alone, 40 characters or more each,
  become `[redacted]`. This is the body of a key with its `BEGIN` line out of
  view.
- Two or more `KEY=VALUE` lines in a row, with an upper case key, as in an
  `.env` file: each value becomes `[redacted]`. The key stays.

Who may read it: only the person. The call needs a `human_nonce` that
verifies by the rules of [reply-approval](#reply-approval), so a process
inside a pane and a link stream that the hub did not vouch for get
`not_human`. [Nonce scope](#nonce-scope) applies: a presence made with a session
reads only the panes of that session, and gets `not_human` for a pane of
another session. A restricted connection is refused with `forbidden`. Over a link
it needs `transcripts`, which the default grants and `respond` includes. A
client attached through a host sends the call to the far daemon over the link,
with the nonce of its attach there.

The [`transcript` event](#event-stream) says when to read again. Subscribe
with `types` that name `transcript`, and call `agent-transcript` with your
cursor when an event has a different one.

Errors: `invalid_params` when `window` is missing, `limit` is out of range,
or `after` and `before` are both given.
`not_human` without a live nonce. `no_transcript` when the pane is not joined
to a transcript or the file is gone. `unsupported_harness` when the pane's
harness keeps no transcript that the daemon reads. `window_not_found` and
`session_not_found` as for every verb.

### Agent review, triage and queue verbs

Every one of these verbs is built: `agent-activity` (see
[agent-activity](#agent-activity)), the delivery queue's three (see
[The delivery queue](#the-delivery-queue)), `compare-fan`, `verify-fan` and
`keep-fan`, which have sections of their own, `mark-attention` (see
[mark-attention](#mark-attention)), `get-approval` (see
[get-approval](#get-approval)) and the three review verbs (see
[review-diff](#review-diff)). `list-verbs`
describes each one's parameters and result. What is fixed now is who may call
them:

| Verb | What it does | A pane without `admin` | Over a link | The person only |
| --- | --- | --- | --- | --- |
| `review-diff` | The diff of what the agent in a pane changed, against its base or a fan sibling, marked `untrusted` | `read`, own session and fan group | `write` (file contents) | no |
| `review-note` | Add, edit, remove, list or clear review notes on a pane's changes | `write`; `add` and `edit` only on a pane the caller could type into | `write` | a note is the person's only with a live `human_nonce` |
| `review-stage` | Stage or unstage a file, a hunk or lines of a pane's worktree, and undo it; only the index changes | refused | `write` | no; a `human_nonce` that is given must be live |
| `review-revert` | Revert a hunk of a pane's diff in the working file, and undo it; the index does not change | refused | `write` | no; a `human_nonce` that is given must be live |
| `send-review` | Send the unsent notes through the delivery queue, one message for each agent they go to | `write`, and a typing verb: the target and each other receiver hold nothing the caller does not, and is not on `needs_input` unless the caller holds `respond` | `write` | "from the person" only with a live `human_nonce`; a note by anyone else is labelled with its author, and withheld when its author may not type there now |
| `compare-fan` | One row per attempt of a fan: branch, agent, state, changes, last check | `read`, own fan group | `list` | no |
| `verify-fan` | Run one check with `sh -c` in a window named `verify` in every attempt; the window holds no grants | `fan`, own fan group | `open` and `write` | no |
| `keep-fan` | Keep one attempt and remove the others, refusing a dirty one without `stash` or `force` | refused | `write` | admin or the person |
| `mark-attention` | Snooze, wake, mark unread or restore an Inbox item, or settle an agent | refused | `respond` | yes: `human_nonce` from a live attach, never from inside a pane |
| `agent-activity` | The pane's ring of hook events, and a recap of it, marked `untrusted` | `read`, own session and fan group | `list` | no |
| `queue-prompt` | Queue a message, typed when the agent comes to rest and never over a prompt | `write`, and a typing verb as for `send-review`; checked again against the caller's grants when typed | `write` | "by the person" only with a live `human_nonce` |
| `list-queued` | The messages waiting in a pane's queue | `read` | `list` | no |
| `cancel-queued` | Drop queued messages; a pane drops only what it queued | `write` | `write` | the person's entries need a live `human_nonce` |
| `get-approval` | A held approval or plan whole, with its risk rules, marked `untrusted`. Built: see [get-approval](#get-approval) | `read`; its `session` is the pane's own unless named | `list` | no |
| `list-checkpoints` | The checkpoints of a pane's work tree, one per turn that changed a file, marked `untrusted`. See [list-checkpoints](#list-checkpoints) | `read`, own session and fan group | `list` | no |
| `checkpoint-diff` | What one turn changed, marked `untrusted` | `read`, own session and fan group | `write` (file contents) | no |
| `restore-checkpoint` | Put a pane's work tree back to a checkpoint, after a safety checkpoint | `write`, only on a pane the caller could type into | `write` | no |
| `ship-commit` | Commit every change in a pane's work tree on its branch, as the person | `write`, only on a pane the caller could type into | `write` | no |
| `ship-merge` | Merge a worktree's branch into its base in the main checkout, undoing a conflict | `write`, only on a pane the caller could type into | `write` | no |
| `ship-push`, `ship-pr` | Push the branch, and open a pull request with gh, after a `confirm` token | `write`, and the person's `allow` in the Inbox | refused | the person outside every pane on an unrestricted connection goes ahead with the token alone. Every other caller waits for the person in the Inbox |
| `ship-status` | The branch's pull request and its checks | `read` | `list` | no |

A connection restricted with `restrict-connection` is held the same way: with
`read_only`, `review-note`, `send-review`, `queue-prompt`, `cancel-queued`
and `verify-fan` are refused, and `keep-fan` and `mark-attention` are refused
on any restricted connection.

### The delivery queue

`queue-prompt`, `list-queued` and `cancel-queued` are built. A queued message
is typed as a prompt once the agent in the pane has been at rest for a
second: `idle` or `done`, or `unknown` for a harness whose rules can never
show idle. One message is typed per rest, never over a pane on
`needs_input`, and never twice. After a message is typed, the next waits for a
rest reached after it, even if the queue emptied in between; a pane whose
harness cannot show working, and so may never change state, also reaches one
by printing something and then going silent for 5 seconds. [AGENT_STATE.md](AGENT_STATE.md#queued-messages)
describes the whole lifecycle.

To check picture support, call `queue-prompt` with `session`, `window` and
`check_images: true` alone. The daemon checks the link and the agent.
It returns `images: true` on success and queues nothing.
Send pictures only after this check succeeds.

`queue-prompt` params: `session`, `window` (default the focused window; it
must run an agent, and `human` is `no_keyboard`), `text` (at most 16 KiB,
required without `parts`), `parts`, `human_nonce`, `from`.

```json
{"id":1,"verb":"queue-prompt","params":{"session":"work","window":"build","text":"make the backoff jitter configurable"}}
{"id":1,"result":{"type":"prompt_queued","id":"q3-7f2a41","position":1,"queued":1,"delivering":false}}
```

`id` names the message in `list-queued` and `cancel-queued`, and in `answer_to` of
[`read-agent`](#read-agent). Its last part changes with each start of the daemon.
Treat the ID as one opaque word.

Use a random `client_id` of at most 128 bytes for each message.
If the reply is lost, send the same ID from the same sender to the same pane.
The daemon returns the first reply with `duplicate: true` and queues no
second message.

The sender depends on the kind of caller. For a link, the machine identifies
the sender. Unnamed links share one sender. For a pane, the pane identifies
the sender.

The daemon keeps up to 256 IDs per sender across all panes for 7 days,
including across restarts. It keeps up to 4096 IDs in total. When the
history is full, the daemon removes the oldest ID of a sender with the
most IDs.

With `host`, the daemon forwards your ID or creates one for the request.
It tries once more with that ID if the reply is lost and time remains.
A live upgrade carries the ID history with the queue.
Linked mail uses `delivery_id` and keeps the last 2048 receipts.
Use a unique ID for each message, even across sessions.

If an older host rejects the ID parameter, the sender tries once without it.
That send has no retry protection. Check the destination if its reply is lost.

`host` names a machine from `[hosts]`: the message is for a pane there. This
daemon passes it, with its parts, to that machine's daemon over the link, on
a connection of its own, and answers with the far daemon's result and `host`.
The far daemon queues it as `link:THIS-MACHINE`, held to its policy for this
machine: `write`, and `files` for a block or an image. Only a caller outside
every pane may send one, since the far daemon sees only the link. The
person's nonce is checked here and not sent on.

`parts` is the message as ordered parts, the form the reply composer sends:
`{"kind":"text","text":…}` for typed text, `{"kind":"paste","text":…,"n":1}`
for a pasted block, and `{"kind":"image","data":…,"n":1}` for an image, `data`
being the file in base64, where `n` is the block's number as the person saw
it. A message takes at most 64 parts, 8 images of 8 MiB each, and 8 MiB in
all. With `parts`, `text` is ignored, so
a client can send both and a daemon older than `parts` types the text. Such a
daemon answers without the `parts` count in the result.

```json
{"id":1,"verb":"queue-prompt","params":{"window":"build","parts":[{"kind":"text","text":"this fails: "},{"kind":"paste","text":"--- FAIL: TestJitter\n…","n":1}]}}
{"id":1,"result":{"type":"prompt_queued","id":"q4-7f2a41","position":1,"queued":1,"delivering":true,"parts":2}}
```

The daemon on the pane's machine chooses how each block travels when it types
the message, not when it queues it:

- When the whole message is 12 KiB or less and the pane takes a bracketed
  paste, each block is typed in its place, as one paste.
- Otherwise each block is written to a file in the paste folder beside the
  daemon's socket, and the typed text names it in the block's place:
  `[Pasted text #1: PATH, 42 lines]`. The file is mode 0600 in a 0700 folder,
  written through an `os.Root` at the folder and never through a link. It is
  kept for 24 hours and removed when the daemon stops.
- Each image is written there too, named by the type its bytes show. The
  harness's `[input] images` places its path: in a paste of its own between
  the text before and after it (`path_paste`, when the pane takes a bracketed
  paste), as `[Image #1] PATH` in the text (`path_text`), or nowhere:
  `images = "none"` refuses the message at `queue-prompt` with
  `invalid_params`.

The text parts with each block's label must fit 16 KiB. A pane's queue holds
at most 32 MiB and every queue together 128 MiB; past either, `queue_full`.
Over a link, a message with a block needs `files` in that machine's
`[hosts]` policy, at `queue-prompt` and again when it is typed. A message
whose file cannot be written is dropped, and an Inbox question says so on the
pane's blocking key.

`delivering` is true when the entry is next and the agent is at rest now, so
it is typed within about a second. Errors: `queue_full` when the pane already
holds `[agents.queue] max` entries, `no_keyboard`, `not_human` for a nonce
that does not verify, `forbidden`, `invalid_params`.

`list-queued` params: `session`, `window` (omit it to list every pane of the
session). Each entry has `id`, `session`, `window`, `name`, `at` (Unix
nanoseconds), `by`, `from` when given, `preview` (the first line, at most 80
characters, control characters left out) and `state` (`waiting`,
`delivering`, `stalled` or `asks`), next first within each pane. An entry in
`asks` waits for your answer in the Inbox, for example because tuios stopped
while it typed the entry. `waits` says why, and `text` is the whole message for a
caller outside every pane on this machine.

`cancel-queued` params: `session`, `window`, and `id` or `all`, and
`human_nonce`. It answers `cancelled` (the ids dropped) and `queued` (what the
pane holds now). Dropping a stalled entry leaves the next to the pane's next
rest.

Who queued an entry, `by`, is the daemon's own reading of the connection:
`human` only with a live `human_nonce`, `link:HOST` over a link (the peer the
link-peer handshake named, `*` for none), the pane's window id for a process
in a pane, and `shell` for anything else. What each is held to:

| Origin | At `queue-prompt` | When it is typed | May drop with `cancel-queued` |
| --- | --- | --- | --- |
| `human` | the nonce | nothing more | every entry |
| a pane | `write`, and the typing rules of `send-text` | its grants as they are then, against the target; a refusal drops the entry | only its own |
| `link:HOST` | `write` in its `[hosts]` policy | the policy as it is then; a refusal drops the entry | only its own; for a machine that gave no name, only what it queued on the same connection |
| `shell` | nothing new | nothing new | every entry but `human`'s |

For every entry the pane is checked for `needs_input` right before it is
typed. An entry being typed cannot be dropped. A pane on another machine,
whose calls arrive through its report channel, may neither queue nor drop:
both verbs answer `forbidden`.

### The reply history

`reply-history` and `add-reply-history` keep what the person sent to each
agent, for the reply editor's `up` and `ctrl+r`. The history is in the
daemon's memory only and ends with it: replies hold pasted logs and secrets.
Both verbs take a live `human_nonce`, so no pane and no caller without it
reads or adds to it. The history holds what was sent to the agents of every
session, so the nonce must prove the person for every session: an attach
nonce, or a presence made with no session. A presence made for one session is
refused. Over a link they need `respond`.

`add-reply-history` params: `target` (the key the client keeps the history
under, at most 512 bytes), `parts` (as `queue-prompt` takes them),
`human_nonce`. A target keeps 100 messages, and 64 targets are kept, the
least used going first. The same message again moves to the end. A message
keeps at most 256 KiB of pastes and images: past that the largest are
dropped, and `dropped` names them. The whole history holds at most 32 MiB;
past that the oldest messages of the least used targets go first.

`reply-history` params: `target`, `human_nonce`. It answers `entries`, oldest
first, each with `parts`, `at` (Unix ms) and `dropped`.

```json
{"id":1,"verb":"reply-history","params":{"target":"harness:claude-code:/work/api","human_nonce":"…"}}
{"id":1,"result":{"type":"reply_history","target":"harness:claude-code:/work/api","entries":[{"parts":[{"kind":"text","text":"rerun with -count=1"}],"at":1792181183703}]}}
```

The TUI's target is `harness:HARNESS:FOLDER` when it knows both, and
`pane:SESSION/WINDOW` otherwise.

### What a success means after a crash

A change to mail, a queue, a hold or a task card is in a file before the verb
answers, so a crash of the daemon right after the answer loses nothing. The verb
does not wait until the disk confirms it, so a power loss can lose the last
moment. When the daemon cannot write within 2 seconds, the verb still does its
work, and the result has `saved: false` and a `warning`: a crash can lose the
change. A result with no `saved` is safe from a crash. This holds for
`send-agent-message`, `read-agent-messages`, `release-agent-message`,
`queue-prompt`, `cancel-queued`, `send-review`, `answer-ask`, `take-hold`,
`release-hold` and the verbs that change a task card. For mail to another
machine, `saved` is about the outbox.

After the start, the daemon never types a prompt again that it may have typed
before. It asks the person. See
[SESSIONS.md](SESSIONS.md#mail-queued-prompts-and-holds-after-a-crash).

### Task verbs

A task card is one unit of work in a session: a title, the prompt for the
pane that takes it, a stage, and at most one holder, the window id of the pane
working on it. A window id is unique on the daemon, so the holder of a card
with a project can be a pane of another session of the same daemon. The
holder in a row then names that session in `session`, with the `name` and
`harness` the pane had when it claimed the card. A card without a project
takes a holder of its own session only. The daemon keeps the cards on the session's state, so they are
saved with it. After a restart they come back with every holder released and a
`released` history entry with reason `restart`, since no agent comes back from
a restart. A card is also released when its pane closes (reason `pane closed`)
and when the agent leaves its pane, which reports `none` (reason `agent left`).
`tuios task` wraps the verbs.

The stages are `todo`, `plan`, `doing`, `verify`, `review`, `shipped` and
`done`. `claim-task` moves a card in `todo` or `plan` to `doing`, and
`finish-task` moves it to `done` and clears its holder; every other move is
`set-task-stage`'s. A move to `done` there is a finish: it clears the holder
and the block and sends `task-finished`. Finishing a card that is done
already, or moving a card to the stage it is in, changes nothing and sends no
event.
`release-task` clears the holder and keeps the stage. `block-task` marks a card
stuck with a reason, keeping its holder and stage, and `clear` lifts the mark.

The daemon also moves a card on its own when it records a fact about the
card's work, unless `[tasks] auto_stage` is false. Each move fires only when
the card is in one of the move's stages, never on a blocked or done card, and
writes a `staged` history entry with `by` `tuios` and `reason`:

| Fact | Cards | From | To | `reason` |
| --- | --- | --- | --- | --- |
| A plan hold opens (`request-approval` with `kind` `plan`) | held by the pane | `todo`, `doing` | `plan` | `plan held for approval` |
| The plan is approved (`reply-approval` with a decision other than `deny`) | held by the pane | `plan` | `doing` | `plan approved` |
| `verify-fan` starts | stamped with the fan | `doing` | `verify` | `fan check started` |
| Every attempt's check ended and none passed | stamped with the fan | `verify` | `doing` | `fan check failed in every attempt` |
| The worktree's pull request is first seen open | held in the worktree's session, or stamped with its fan | `plan`, `doing`, `verify` | `review` | `pull request #N opened` |
| It is seen merged | the same | `plan`, `doing`, `verify`, `review` | `shipped` | `pull request #N merged` |
| It is seen closed without a merge | the same | `review` | `doing` | `pull request #N closed without a merge` |

A plan kept planning, or a hold that ends with no answer through tuios (it
timed out, or its caller went), leaves the card in `plan` until its pull
request opens, which is proof enough that the plan went through. A pull request
reaches every card held in the worktree's session, whatever pane holds it,
and with a fan each attempt's pull request reaches the fan's cards in turn.

A card is stamped with a fan when it is added in one of the fan's sessions, or
when `fan` is called with `task`. `fan` with `task` writes the fan's `group`
and `fan_id` onto the card and, with `[tasks] auto_stage` on, moves it from
`todo` or `plan` to `doing` (reason `fanned out to GROUP`, by the caller). It
leaves the card with no holder. A fan that stops partway stamps the card once
one session exists, and says so in the refusal's `detail`.
`claim-task` with `next` skips a card stamped with a fan of another session
while that fan has a session. `start-agent` with `task` claims the card for
the pane it opens, as `claim-task` would, as soon as the pane exists. Both
check the card, and that the caller may do what `claim-task` needs, before
they make anything: a refusal names `task` in its hint.

| Verb | What it does | A pane without `admin` | Over a link | Result `type` |
| --- | --- | --- | --- | --- |
| `add-task` | Add a card: `title` (required, at most 200 bytes), `prompt` (at most 16 KiB), `stage` (default `todo`), `project` (the repository's origin URL) | `task`, own session | `write` | `task_added` |
| `list-tasks` | The session's cards, oldest first. `stage`, `holder` and `open` (leave out `done`) narrow it. `all_sessions` lists every session's, in session name order, and takes no `session` or `holder`. `project` lists one repository's cards from every session; `hosts` with it also asks each linked machine for its own, and `hosts` with `all_sessions` adds every linked machine's project cards | `read` | `list` | `task_list` |
| `get-task` | One card with its `prompt`, `history` and `attachments` | `read` | `list` | `task` |
| `attach-task` | Put a file (`content`, base64, with `name`), several (`files`, each `name` and `content`, one change and one history entry), a `link`, or a pane the daemon takes (`screenshot` or `capture`, each with `window`, `scrollback`, `lines`) on the card, with `note`; `host` passes it on to the machine that owns a project card; `replace` puts it in the place of one with the same name. Refusals: `attachment_too_large`, `attachment_limit` | `task`; the card it holds, or the card it finished while it waits in `verify` or `review` | `write` | `task_attached` with `attachment` and `task` |
| `detach-task` | Take the attachment `name` off the card; its file goes when no card names it | as `attach-task` | `write` | `task_changed` |
| `get-task-attachment` | One attachment by `name`, with the file in `content` (base64); a link has none. A `pr` link adds `pr` (number, state, title, checks) or `pr_error`, read through `gh` at most once a minute. Refusal: `no_attachment` | `read` | `list` | `task_attachment` |
| `claim-task` | Take the card `id`, or with `next` the oldest card no pane holds that is not blocked or done, for `window` | `task`; for itself only | `write` | `task_claimed` |
| `finish-task` | Mark the card done. From the pane that holds it, the card is let go and goes to `verify` or `review` instead | `task`; only the card it holds | `write` | `task_finished` |
| `run-task-verify` | Run a board's verify `command` in the worktree of `window`, a pane here, for the machine that owns the card; with `probe`, only say whether the pane is here (`here`) | refused | `open` | `task_verify` with `exit`, `note`, `tail` |
| `set-task-stage` | Move the card to `stage` | `task`; only the card it holds | `write` | `task_changed` |
| `block-task` | Mark the card stuck with `reason`, or lift it with `clear` | `task`; only the card it holds | `write` | `task_changed` |
| `release-task` | Let the card go and keep its stage | `task`; only the card it holds | `write` | `task_changed` |
| `remove-task` | Remove the card and its history | refused | `write` | `task_removed` with `id` |
| `get-task-dispatch` | The dispatch settings: `paused`, `stopped` (why all dispatch stopped on its own), `quiet`, `quiet_now`, `boards` (each with `board`, `project` or `session`, `mode`, `failures`, `stopped`), and `board` for the board `project` or `session` names; with no `project`, `window` names a window of the session whose folder's origin is the project. A pane without the `admin` grant gets the boards of the sessions in its reach, and the board of its folder's project without `verify`, `preset` and `note` | `read` | `list` | `task_dispatch` |
| `set-task-dispatch` | `action`: `mode` (with `mode` `manual`, `pull` or `auto`, for the board `project` or `session` names; auto needs a preset), `preset` (`agent`, `model`, `effort`, `permission_mode`, `machine`), `cap` (`cap`, `machine_cap`), `pause`, `resume` (lifts the pause and every stop), `quiet` (with `quiet`, such as `22:00-07:00`, or `off`) or `verify` (with `verify`, a shell line or `off`, and `verify_timeout` in seconds) | `pause` only; `verify` is refused; the rest need `admin` | refused, except for the person on a client attached through the link (`human_nonce`) | `task_dispatch` |

A row also carries the card's lifecycle: `attempts` (times it went back to
todo after a failed verify or an errored agent), `note` (why the last one
did), `work` (`host`, `session`, `window`, `dir` where its agent worked) and
`verify` (`state` running, passed or failed, `exit`, `note`, `tail`, the last
2 KiB of the output, `started_at`, `finished_at`). The history action
`verified` records how a verify ended.

`add-task` also takes `harness`, the agent the card is for, and `ask_first`,
which keeps the card for a person. A row carries them, and `dispatched` when
dispatch made the card's last claim. On a board in pull mode, an agent that
finishes its card is given the board's next open card in the same state change
as the claim, and mail from `tuios` tells it. A board stops after 3 dispatched
cards in a row end without a finish; all dispatch stops when an agent reports
`limit_reached` (or `errored` with `kind` `usage_limit`, which lands as it). See [`tuios task`](CLI_REFERENCE.md#tuios-task).

Every verb but `list-tasks` and `remove-task` answers with the card's row at
the top level of the result: `id`, `session`, `title`, `preview` (the first
line of the prompt, at most 80 characters), `stage`, `stage_at`, `holder`
(`window`, `name`, `harness` and `state` read from the pane now, and
`held_at`; `null` when no pane holds it), `by`, `at`, `blocked` (`reason`,
`by`, `at`; `null` when it is not blocked), and `fan` (`fan`, `fan_id`: the
session's fan group and fan id) for a card added in a fan's session. `list-tasks`
answers `tasks`, one row each, and `session`, or `all_sessions: true` instead
for every session. Times are Unix nanoseconds, as `list-queued`
gives them.

Who made a change (`by`, and each history entry's `by`) is decided from the
connection, as for the queue: `human` only with a live `human_nonce`,
`link:HOST` over a link, the pane's window id for a process in a pane,
`plugin:ID` for a native plugin, and `shell` otherwise. A change tuios made on
its own has `by` `tuios`.

A pane claims only for itself: it leaves `window` out or names its own. It
finishes, stages, blocks or releases only the card it holds. A pane holding
`admin`, the person, a shell, a link and a plugin name the window on a claim
and change any card; outside a pane `window` is required. The pick and the
take of a claim happen in one state change, so two panes that claim `next` at
once take two cards.

A card with a `project` is on that repository's board. `project` is the
normalised origin URL (host and path, no user, port or `.git`), so two
spellings of one repository match, and a local path is `invalid_params`.
`list-tasks` with `project` answers `project` and `tasks`; with `hosts` the
rows from another machine carry `host`, and machines that did not answer are
in `hosts_down` (`host`, `error`). A `list-tasks` that came over a link lists
that daemon's own cards only and never asks its links, so two machines that
link each other list each card once.

The daemon that made a card owns it. `claim-task`, `release-task` and
`finish-task` with `host` and the owner's `session` are for a pane working on
a card another machine owns: its daemon checks the calling pane, then calls
the owner with `remote_window`, `remote_name` and `remote_harness`. The owner
records the holder as that window on the link's peer name (`holder.host`),
never a name from a param, and refuses `remote_window` outside a link and on a
card without a project. A claim by the pane that holds the card already
succeeds, so a retry after a lost answer is safe. The worker's daemon releases
the card on the owner when the pane closes or its agent leaves, best effort.
A refusal from the owner keeps its code, with the message prefixed `on HOST:`.

`claim-task` of a card another pane holds is `task_held`. An unknown `id`, or
`next` with nothing open to take, is `no_task`. Claiming a card that is done
or blocked is `invalid_params`, and so is a claim that names no pane.
`block-task` of a done card is `task_done`.

A client can read a card or a session and change it later. Another caller can
change it in between. The optional `if_` parameters make the daemon compare
first, under the lock that makes the change. `release-task`, `finish-task`,
`set-task-stage`, `block-task` and `remove-task` take `if_holder` (a window
id, or an empty string for no holder), `if_stage_at` and `if_session_id`.
`add-task`, `kill-session` and `rename-session` take `if_session_id`.
`cancel-queued` takes `if_no_question` with `window`. A condition that does
not hold is `condition_failed`, and nothing changes. Without the parameters
the verbs work as before. An older daemon refuses the parameter with
`invalid_params`, and the hint names it.

`attach-task` sends the file's bytes in `content`; the daemon never reads a
path. A file over `[tasks] attachment_max_mib`, or one that takes the
session's card files over `attachment_session_mib`, is
`attachment_too_large`, and a card that holds `attachments_per_card` already
is `attachment_limit`. A `name` already on the card with other content is
`invalid_params` unless `replace` is set; with the same content it is left as
it is and named in `unchanged`, so a retry succeeds. A name the card does not have is `no_attachment`. A state
push never carries a card's attachments; the row's `attachment_count` says how
many there are, and `get-task` lists them.

```json
{"id":1,"verb":"add-task","params":{"session":"work","title":"make the backoff jitter configurable","prompt":"Read api/retry.go and add a jitter option, with a test."}}
{"id":1,"result":{"type":"task_added","id":"t1","session":"work","title":"make the backoff jitter configurable","preview":"Read api/retry.go and add a jitter option, with a test.","stage":"todo","stage_at":1793000355960400000,"holder":null,"by":"shell","at":1793000355960400000,"blocked":null}}
{"id":2,"verb":"claim-task","params":{"session":"work","next":true,"window":"build"}}
{"id":2,"result":{"type":"task_claimed","id":"t1","session":"work","title":"make the backoff jitter configurable","preview":"Read api/retry.go and add a jitter option, with a test.","stage":"doing","stage_at":1793000361002300000,"holder":{"window":"3a42ab8f-…","name":"build","harness":"claude-code","state":"working","held_at":1793000361002300000},"by":"shell","at":1793000355960400000,"blocked":null}}
```

The events `task-claimed`, `task-finished` and `task-changed` follow every
change (see [Event stream](#event-stream)), and the selector key `task`
names the pane holding a card (see [Selectors](#selectors)).

## Event stream

The daemon can push events instead of a caller polling. A connection that issues
the `subscribe` verb is turned into a long-lived event stream; every other
connection never receives events. Each event is one JSON line carrying a
daemon-global monotonic `seq`, the daemon's `boot_id`, a `type`, and the fields
relevant to that type. Two subscribers always see the same `seq` for the same
event.

`boot_id` is a random id the daemon picks each time it starts. A restarted
daemon numbers events from 1 again, so a `seq` only identifies an event
together with the `boot_id` it came with. Keep both if you plan to resume.

A live upgrade ([daemon-upgrade](#daemon-upgrade)) keeps the `boot_id`, the numbering and the replay ring, so a subscriber the upgrade dropped resumes with `after_seq` as from any other disconnect.

Event types:

| Type | Meaning | Notable fields |
| --- | --- | --- |
| `window-created` | A window was created. | `session`, `window`, `pty_id`, `title` |
| `window-closed` | A window was removed. | `session`, `window`, `pty_id` |
| `window-exit` | A window's shell process exited. | `session`, `window`, `pty_id` |
| `window-retitled` | A window's title or name changed. | `session`, `window`, `title` |
| `window-focused` | A window became the focused window. | `session`, `window`, `pty_id` |
| `window-moved` | A window moved to another workspace. | `session`, `window`, `pty_id`, `workspace` |
| `window-minimized` | A window was minimized. | `session`, `window`, `pty_id` |
| `window-restored` | A minimized window was restored. | `session`, `window`, `pty_id` |
| `window-foreground` | The program a window runs changed: a command started at the shell's prompt, or ended. `title` is the program's name, absent when the shell is back. Sent only to a subscription that names it in `types`. | `session`, `window`, `pty_id`, `title` |
| `window-cwd` | A window's shell moved to another folder, as its OSC 7 report or its process says. `title` is the new folder. Sent only to a subscription that names it in `types`. | `session`, `window`, `pty_id`, `title` |
| `workspace-switched` | The session's current workspace changed. | `session`, `workspace` |
| `workspace-renamed` | A workspace's name was set, changed or cleared. `title` is the new name, absent when the name was cleared. | `session`, `workspace`, `title` |
| `layout-changed` | The panes on a workspace sit differently: a pane opened, closed, moved, was minimized, zoomed or resized, or the session changed size. Call `list-windows` to read the new rectangles. Sent only to a subscription that names it in `types`, and not kept for replay. | `session`, `workspace` |
| `agent-state` | A window's agent state changed, whichever tier changed it. A pane ceasing to be an agent reports `none`. | `session`, `window`, `pty_id`, `state` |
| `agent-meta` | What a pane reported about its agent changed: through `set-agent-meta`, the transcript, or a key that ran out. It carries no keys. Read `list-agents` again. Sent only to a subscription that names it in `types`. | `session`, `window` |
| `agent-seen` | The person looked at a pane whose agent finished a turn they had not seen (`action` `seen`), or marked it unread again (`action` `unread`). The agent state does not change. `list-agents`' `finished_unread` reads the same fact. | `session`, `window`, `action` |
| `agent-message` | A message was left in the session's ring. `window` is the recipient, or empty for a session-wide notice. Read the message itself with `read-agent-messages`. | `session`, `window` |
| `output` | A window produced output (activity signal only; the raw bytes still flow over the binary stream). | `session`, `window`, `pty_id`, `bytes` |
| `bell` | A window rang the terminal bell. | `session`, `window`, `pty_id` |
| `notification` | A window sent a desktop notification with OSC 9, OSC 777 or OSC 99. Each text field is capped at 512 bytes. For a pane attributed to a harness the notification may also move its agent state; see [AGENT_STATE.md](AGENT_STATE.md#notification-rules). | `session`, `window`, `pty_id`, `title`, `body` |
| `mode-changed` | A terminal mode toggled (for example alt-screen). | `session`, `window`, `mode`, `enabled` |
| `session-created` | A session was created. | `session` |
| `session-closed` | A session was terminated. | `session` |
| `session-labelled` | A session's display name was set, changed or cleared, by `set-session-name` or any other route. `title` is the new display name, absent when it was cleared. A rename (`rename-session`) raises `session-closed` and `session-created` instead. | `session`, `title` |
| `client-session-changed` | A daemon connection attached, detached or switched sessions. `session` is the session entered or left. `attached` is `true` when entering and `false` when leaving, including a disconnect while attached. A rename sends `attached: true` with the new name to each client in the session. | `client_id`, `pid`, `session`, `attached` |
| `gap` | Some events were not delivered to this connection. `reason` says why (see below). A gap has no `seq`. | `reason`, `dropped`, `boot_id` |
| `attention` | An Inbox item opened, changed or closed. `action` is `open`, `update` or `close`, and `attention` is the item as `list-attention` returns it. On `close` the item carries `closed`: `resolved`, `seen`, `read`, `dismissed`, `answered`, `superseded`, `window_closed`, `session_closed`, `evicted`, `host_removed`, `agents_disabled` (the person turned the agent features off) or `snoozed` (the person snoozed it; it opens again with the same id). An `answered` item also carries `answer` and `answered_by`; the close of a linked host's item never reads `answered` here. `session` and `window` are the item's, so the usual filters apply. An item of a linked host also sets `host`, and a subscriber that filters on a session, window or pane does not get it unless it subscribed with `hosts`. | `session`, `window`, `host`, `action`, `attention` |
| `host-changed` | A linked host's link changed state, or what it holds changed: its sessions, windows or agents. List the hosts again to see what. See [Following linked hosts](#following-linked-hosts). | `host`, `status` |
| `worktree-removed` | git removed a worktree that tuios made: by `remove-worktree`, or by the undo of a setup or a delegation that did not start. `path` is the folder that is gone. `session` is the worktree's session, which may be gone too. A plugin hook on `worktree.removed` runs on it, with `data.path`. | `session`, `path` |
| `prompt` | A shell that marks its commands with OSC 133 shows its prompt after anything else: at start, or after a command. A prompt drawn again changes nothing and raises nothing. | `session`, `window`, `pty_id` |
| `command-started` | A shell with OSC 133 marks started a command. `cmdline` is cut to 512 bytes, with likely secrets masked. | `session`, `window`, `pty_id`, `cmdline` |
| `command-finished` | That command finished. `exit_code` is absent when the shell sent no status; a prompt with no finish mark ends the command that way. `command_seq` counts the pane's finished commands. | `session`, `window`, `pty_id`, `cmdline`, `exit_code`, `duration_ms`, `command_seq` |
| `agent-activity` | One entry of an agent pane's activity ring, as [agent-activity](#agent-activity) returns it. Opt-in: only a subscription whose `types` names it receives it. Not replayed on a resume. | `session`, `window`, `entry` |
| `transcript` | The transcript that a pane is joined to grew, or the entry a Pi session has selected changed. Read it again with [agent-transcript](#agent-transcript). `cursor` is the cursor that a read to the end returns now. When you hold that cursor, there is nothing new. An event for a document or for a Pi session carries no `cursor`: read with the cursor of your last reply. The event carries nothing from the file. It fires at most once for each read the daemon makes, after the 150 ms debounce. Opt-in: only a subscription whose `types` names it receives it. Not replayed on a resume. | `session`, `window`, `cursor` |
| `daemon-upgraded` | A live upgrade replaced the daemon's image. Raised once, by the image that took the panes over. `title` is the build the panes came from, `body` the build that has them now. `state` is `upgraded`, `fallback` when the new binary could not take them and the previous one did, or `recovered` when the new image died before it was up and the handoff's keeper started the previous binary in its place, under a new daemon pid. No hook runs for it. | `title`, `body`, `state` |
| `transfer` | A copy the daemon runs (see [Files and transfers](#files-and-transfers)) changed. `action` is `created`, `state`, `ended` or `removed`, and `transfer` is its row as `transfer-list` returns it. `removed` says a copy that ended left the list, by `transfer-clear` or 30 minutes after it ended, and carries its last row. A state is said once per change; a folder copy going between `running` and `verifying` for each file is not a change. A copy the daemon takes back from its journal at start says `state` once. | `action`, `transfer` |
| `transfer-progress` | A copy's row while its bytes move, at most four a second per copy. Opt-in: only a subscription whose `types` names it receives it. Not replayed on a resume. | `action` (`progress`), `transfer` |
| `transfer-file` | One file of a copy ended. `action` and `file.state` are `done` (copied and checked), `same` (there already with the same bytes), `skipped` (there and different, left as it was), `conflict` (made there during the copy, left as it was) or `failed`. `file` has `id`, `pane`, `rel`, `state`, `sha256`, `code` and `error`. Opt-in: only a subscription whose `types` names it receives it. Not replayed on a resume. | `action`, `file` |
| `task-claimed` | A pane took a task card. `task` is the card's row as `list-tasks` gives it, and `window` the pane that took it. See [Task verbs](#task-verbs). | `session`, `window`, `task` |
| `task-finished` | A task card was marked done. `window` is the pane that held it, empty when none did. | `session`, `window`, `task` |
| `task-changed` | A task card was `added`, `staged`, `blocked`, `unblocked`, `released`, `attached`, `detached` or `removed` (`action`). An attach or a detach carries the attachment's name in `reason`. A release tuios made on its own carries `reason`: `pane closed`, `agent left` or `restart`; a stage move it made on its own carries the fact (see [Task verbs](#task-verbs)); a block carries its reason too. `removed` carries the card's last row. | `session`, `action`, `reason`, `task` |
| `fan-verdict` | A judge recorded its verdict on a fan with `set-fan-verdict`. One event for each attempt: `session` is the attempt, `title` the session the verdict picks. Read it with `compare-fan`. | `session`, `title` |
| `task-dispatch` | A board's dispatch mode or a switch changed, or dispatch stopped on its own (`action` `stopped`, `reason` such as `3 failures in a row` or `usage limit reported by claude-code`). `dispatch` is the whole status as `get-task-dispatch` gives it. It names no session. | `action`, `reason`, `dispatch` |
| `keep-awake` | The daemon took or dropped its hold that keeps the machine awake, the number of working agent panes changed while `keep_awake` is `agents`, or `keep_awake` changed. `mode` is `off`, `on` or `agents`, `state` is `held` or `released`, `working` counts the working agent panes on this machine, and `reason` says why the machine could not be held awake, when it could not. See [get-keep-awake](#get-keep-awake). It names no session. | `mode`, `state`, `working`, `reason` |
| `hold-changed` | A hold was `taken`, `renewed` or `released` (`action`). `hold` is its row as `list-holds` gives it. A release carries `reason`: `released`, `ttl`, `pane_closed` or `forced`. See [Holds](#take-hold-release-hold-check-hold-and-list-holds). It names no session. | `action`, `reason`, `hold` |
| `theme` | A TUI client shows another theme. `theme` has `id` (`none` when no theme is in force and the terminal's own colours show), `background` (`#rrggbb`, absent when the client does not know it yet), `light` (absent with no `background`) and `preview`. `preview` is `true` for each theme the theme picker or the theme editor shows on the way to a pick. When the picker closes, one event with `preview` `false` gives the theme that stays: the pick, or the theme from before a cancel. Opening the picker sends nothing. `client_id` and `pid` name the client, because each client has its own theme. The `after-theme-change` hook runs for the events with `preview` `false` only. Opt-in: only a subscription whose `types` names it receives it. | `session`, `client_id`, `pid`, `theme` |
| `tml-event` | What a person did on a TML surface that its owner hears: an `emit` action in the document, or the close, which is the surface's last event. `tml` has `surface`, `name` (the emit's name, or `close`), `value` (absent when null), `reason` (on a close: `closed`, `program` or `dismissed`) and `version`. `window` is the TML window. Opt-in: only a subscription whose `types` names it receives it, and a `tml-open` with `events` gets the events of its own surface. | `tml` |
| `option-set` | `set-option` recorded a value for a session. `key` is the option's path and `value` the value. It fires whether or not an attached client applied the value. Opt-in: only a subscription whose `types` names it receives it. | `session`, `key`, `value` |
| `tml-surface` | A TML surface opened, changed or closed, for a client that draws it from verbs (guios), which gets no attach pushes. `tml_surface` has `surface`, `title`, `version`, `doc_version`, `ops` (the JSON Patch on the state that made `version` from `version` - 1, when a patch did and it is at most 64 KiB) and `closed`. A client that holds `version` - 1 applies `ops`; any other reads the surface with `tml-get`, which a changed `doc_version` also asks for. `window` is the TML window. Opt-in, and not kept for replay: a resume over one is marked with a `gap` |
| `plugin-ui` | What the native plugins of this machine ask of the person and show, for a client that draws them from verbs (guios), which gets no attach pushes. `plugin_ui` has `asks` (each plugin that waits for approval: `id`, `name`, `version`, `source`, `trust`, `grants` and `runs`, as the approval dialog shows them; answer with the herdr method `plugin.approve`) and `cells` (each dock cell: `plugin`, `id`, `side`, `text`, `action` and `pane`), both in full on each change, or `notice` and `level` for one message from a plugin. A subscription that names it gets the state at once. It reaches only a subscriber outside every pane and not over a link. Opt-in |

### What fires when

A mutation reaches the daemon's canonical state by one of two routes. Either the
daemon mutates its own state (every headless mutation, and the ones it owns even
with a client attached), or an attached TUI performs the mutation and syncs the
result back. Both routes converge on the same state, and the window lifecycle
events are derived from that convergence by diffing the state before and after
it, so:

- Every window lifecycle event fires **exactly once** per mutation, with the same
  payload fields and the same relative ordering, whether or not a client is
  attached. There is no separate "headless only" set of events.
- Lifecycle events fire for mutations a **human drives from the TUI**, not just
  for ones a control-plane verb requested. Creating a window with the keyboard
  raises `window-created` exactly as `new-window` does.
- The PTY-driven events (`output`, `bell`, `notification`, `mode-changed`, `window-exit`) hang
  off the PTY rather than off window state, so they have always fired on both
  routes and are unaffected.

Ordering within a single mutation is stable: closes, then creates, then
per-window changes (`window-retitled`, `window-moved`,
`window-minimized`/`window-restored`), then `workspace-renamed`, then
`session-labelled`, then `workspace-switched`, then `window-focused`. Focus comes last because it is usually a consequence of an
earlier event in the same batch, so a consumer building a model from the stream
already knows about the window being focused by the time it is told to focus it.

Two cases are worth stating plainly because they are easy to guess wrong:

- `window-retitled` fires for an **explicit rename** (the `set-window` verb or
  the TUI's rename) and, separately, when the **shell changes its own title** via
  an OSC escape sequence. The shell-driven case is reported by the PTY, not by
  the state diff, so a shell retitling itself raises the event once, not twice.
- A change that is not a lifecycle change raises nothing. Window geometry,
  z-order, and alt-screen flags move constantly as a TUI renders and re-tiles;
  none of them produce events, so an attached client does not flood the stream.

Restoring a session (daemon cold start, or `tuios resurrect`) raises
`session-created` followed by a `window-created` for each restored window, since
from a subscriber's point of view those windows come into existence at that
moment. A plain subscribe carries what happens from the subscription onward,
and the ack's `seq` is the baseline. Use `list-windows` to establish initial
state, then follow the stream. A subscriber that reconnects can ask for what it
missed with `after_seq` (see "Resuming a stream" below).

### subscribe

Open the event stream on this connection.

Params:

- `session` (optional): only events from this session. Omit it for events from
  every session. This is unlike most verbs, where an omitted session means the
  most recently active one.
- `window` (optional): only events about this window id. The filter compares
  window ids, so a window name matches nothing.
- `types` selects event types. An empty list omits types that require an explicit request. See `tuios subscribe --help`.
- `queue` (optional): per-connection queue size; defaults to 256. A size above 4096 is lowered to 4096.
- `after_seq` (optional): resume. Replay the retained events with a higher
  `seq` before streaming live. Use `0` to request all retained events that match the filter.
- `boot_id` (optional, needs `after_seq`): the boot id `after_seq` came with.
- `hosts` (optional): also deliver the `agent-state`, `session-created` and
  `session-closed` events this daemon relays from its linked hosts, each with
  `host` set, and let `session` and `window` match events of other machines.
  Without it, an event about another machine reaches only a subscriber that
  names no session, window or pane, and only an `attention` or `host-changed`
  event. See [Following linked hosts](#following-linked-hosts).
- `steady_titles` (optional): leave out a `window-retitled` event when the title
  did not change, or when only the frame of a spinner in it did. Send it only
  when `hello` has `steady_titles`. An older daemon refuses it.

Request:

```json
{"id": 1, "verb": "subscribe", "params": {"session": "work", "types": ["output", "bell"]}}
```

Ack response (the stream begins after this line):

```json
{"id": 1, "result": {"type": "subscribed", "seq": 42, "boot_id": "9f2c41d07a3e8b65"}}
```

Subsequent lines are events, for example:

```json
{"seq": 43, "type": "output", "session": "work", "window": "1f3c...", "pty_id": "9ab2...", "bytes": 64, "boot_id": "9f2c41d07a3e8b65", "time": 1737200000000000000}
```

A second `subscribe` on the same connection is rejected with `invalid_request`.

### Resuming a stream

The daemon keeps up to 4096 events for replay. It does not save `output`,
`agent-activity`, `transcript`, `transfer-progress`, `transfer-file`,
`layout-changed`, `tml-event` or `tml-surface` for replay.
Save the `seq` and `boot_id` of the last numbered event you read.
Pass both values when you reconnect.

```json
{"id": 1, "verb": "subscribe", "params": {"types": ["agent-state"], "after_seq": 118, "boot_id": "9f2c41d07a3e8b65"}}
```

The ack then carries `replayed`, the number of events that follow before the
live stream:

```json
{"id": 1, "result": {"type": "subscribed", "seq": 131, "boot_id": "9f2c41d07a3e8b65", "replayed": 3}}
```

Every replayed event has a `seq` above `after_seq` and at or below the ack's
`seq`, and every live event has a higher one, so no event is delivered twice.
The replay honours the same `session`, `window` and `types` filter as the live
stream.

When the replay cannot be everything the caller missed, a gap marker comes
first. Read current state again after a gap (`list-agents`, `list-windows`)
rather than assuming you saw every change:

| `reason` | Meaning | What follows |
| --- | --- | --- |
| `evicted` | Events after `after_seq` have already left the ring. | The events the ring still holds, then live. |
| `boot_changed` | `boot_id` names another daemon start, or no `boot_id` was passed and `after_seq` is above anything this daemon has assigned. The numbers are not comparable. | Live events only. |
| `not_retained` | After `after_seq` the daemon published a selected event type it does not keep. | The daemon replays matching events it kept, then sends live events. |

Passing this daemon's own `boot_id` with an `after_seq` it has not reached yet
is refused with `invalid_params`, and so is `boot_id` without `after_seq`.

### Slow subscriber policy

Each subscribed connection has a bounded queue. When it is full the daemon drops
the event and counts the drop rather than blocking; the next event delivered to
that connection is preceded by a gap marker:

```json
{"type": "gap", "dropped": 12, "reason": "overflow", "boot_id": "9f2c41d07a3e8b65"}
```

so the connection learns it fell behind (the `seq` values also jump). One slow
reader never stalls the daemon or any other subscriber. A client that reconnects
after an overflow can resume from the last `seq` it read and get the dropped
events back from the ring, as long as they were not `output` events and have
not been evicted.

### When the access of a subscriber changes

The daemon checks an open stream again when a grant, a link policy or the reach
of a connection changes. Events that the caller may not see any more stop, and
the other events go on. When the caller may not subscribe at all any more, the
daemon writes one last line and closes the connection:

```json
{"type": "subscription-ended", "reason": "access_changed", "body": "The access changed, and this event stream ended. subscribe is refused: ...", "boot_id": "9f2c41d07a3e8b65"}
```

`body` says what is missing. The line has no `seq`, and `types` does not
take its name. A program outside every pane on this machine is not affected.

### unsubscribe

Close this connection's event stream. Params: none.

```json
{"verb": "unsubscribe"}
```

Response: `{"result": {"type": "unsubscribed"}}`. Closing the connection also
tears the stream down.

### wait-for

Block until a condition matches, then return a `wait_result`; return a `timeout`
error if the condition does not match in time. This is sugar over a short-lived
subscription and replaces a caller's capture-pane poll loop.

Params: `condition` (required), `session`, `window`, `pattern` (regex, for
`window-output`), `source` (`visible` or the default recent/scrollback content,
for `window-output`), `idle` (quiet-period milliseconds, for `window-idle`;
default 500), `until` (agent state names, comma-separated, for `agent-state`),
`thread` (any message id in a thread, to narrow `agent-message` to that
thread), `any_session` (bool, for `agent-state` only: watch every session and
take no `session` or `window`), `command_seq` or `command_id` (for `command-finished` with a
`window`), `select` (a selector, for `agent-state` only:
watch the agent panes it matches in every session, including panes that open
during the wait; takes no `session`, `window` or `any_session`), `every` (bool,
with `select`: match only when at least one pane matches and all of them are in
an `until` state, and answer with them in `panes`), `name` (the hold, for
`hold-released`), `pid` (the process, for `pid`), `path` (an absolute path,
for `file`), `timeout` (milliseconds;
default 30000, at most 86400000, which is 24 hours).

A wait ends when its caller closes the connection. It does not wait for its
timeout then.

Conditions:

- `window-output` matches `pattern` against the target window's captured
  content. Checked once immediately, then re-checked as the window produces
  output.
- `window-exit` resolves when the target window's shell process exits. The
  result carries `exit_code` (-1 when a signal stopped the process) and
  `signal` when a signal stopped it. Both are omitted when the status is not
  known, such as for a window on another machine, or on Linux before 6.15 for
  a program whose parent died before a live upgrade's keeper brought the
  daemon back. An older client ignores them.
- `window-idle` resolves after the target window produces no output for `idle`
  milliseconds.
- `session-exists` resolves when a session named `session` exists.
- `agent-state` resolves when a window's agent state becomes one of the states
  named in `until` (checked once immediately, so a pane already in the state
  resolves at once). With `window` it watches that pane and fails with
  `window_not_found` if the pane closes mid-wait; without `window` any window
  in the session matches, which is the "tell me when any agent here needs
  input" shape. With `any_session` any window in any session matches,
  including sessions created during the wait; passing `session` or `window`
  with it, or using it with another condition, is `invalid_params`. The result
  names the `session`, the `window` and the `state` that matched.
- `agent-message` resolves when a message arrives. With `window` it watches
  that inbox, matches the first unread message already there, and fails with
  `window_not_found` if the inbox's window closes mid-wait. Without `window` it
  matches any message left in the session after the wait began. `thread`
  narrows either form to one thread. The result names the message (`message_id`,
  `kind`, `from`, `subject`) and never carries its body: read it with
  `read-agent-messages`.
- `command-finished` waits for shell integration marks (OSC 133). Without
  `window`, the next finish in the session matches. With `window`, give
  at most one of these parameters.
  - `command_seq` matches any count above the given count. If several
    commands already finished, the daemon returns the latest one.
  - `command_id` matches only the command with this ID. Copy it from
    `list-windows` or `run`. The ID identifies a command the shell marked,
    including one with an empty command line. `command_running` in
    `list-windows` is true until the command ends. After a reconnect,
    repeat the wait with the same ID. The next start expires the ID.
    A different command or a replacement pane returns `condition_failed`.
    The daemon does not reserve IDs for future commands.
  - With neither parameter, the next finish in the pane matches.
  A shell exit during the wait returns `pty_not_found`. The result includes
  `window`, `cmdline`, `duration_ms`, `command_seq` and `command_id`.
  The daemon omits `exit_code` when the shell sends no status.
- `hold-released` resolves when no one holds the hold `name`: at once when it
  is free, else when its holder releases it, its ttl ends or its holder pane
  closes. The result carries `name` and `was_held`. A timeout names the holder
  and the reason.
- `pid` resolves when the process `pid` exits, and at once when no process
  has that pid. Any process the daemon can see counts, not only its own
  children. The kernel says when the process exits: a pidfd on Linux 5.3 and
  later, kqueue on macOS and the BSDs, and the process handle on Windows. An
  older Linux kernel and other platforms check once a second. The result
  carries `pid` and `was_running`. The exit status is not known, because only
  the parent of a process can read it.
- `file` resolves when the file at `path` exists. With `pattern` it resolves
  when a line of the file matches, the line it ends in so far included. The
  folder of the file may not exist yet. The daemon watches the nearest folder
  that exists, and the file's writes once it is there, so nothing polls. A
  file that is replaced or cut short is read again from its start. The result
  carries `path`, `existed` (whether the file was there when the wait began)
  and with `pattern` `line`, the first 200 bytes of the line that matched. A
  file wait reads the file: a pane needs the `files` grant and a path in its
  own folder, or the `admin` grant. A restricted connection may not make it,
  and over a link the link needs `files` and
  the path keeps to the link's read roots and deny list.

Request:

```json
{"id": 1, "verb": "wait-for", "params": {"condition": "window-output", "session": "work", "pattern": "build succeeded", "timeout": 60000}}
```

Response on match:

```json
{"id": 1, "result": {"type": "wait_result", "condition": "window-output", "matched": true, "window": "", "pattern": "build succeeded"}}
```

Response on timeout:

```json
{"id": 1, "error": {"code": "timeout", "message": "timed out waiting for output matching build succeeded"}}
```

## A client built on these verbs: the tmux shim

`tuios tmux` and the `tmux` link `tuios tmux-shim` installs answer tmux
commands by calling the verbs above on the caller's own session. They add no
verb and change none, and the wire is unchanged: an older daemon serves the
shim as well as a new one. The mapping, for a reader of a daemon log:

| tmux | verbs |
|------|-------|
| any target | `list-windows`, `list-workspaces` (a pane `%N` is a window, N derived from its id; a window `@N` is workspace N) |
| `split-window`, `new-window` | `new-window` with `workspace`, `focus`, `cwd`, and `command` running `tuios tmux-pane`; `new-window -n` adds `set-workspace-name` |
| `send-keys` | `send-text`, with tmux key names turned into bytes by the shim |
| `capture-pane -p` | `capture-pane`, `source` visible, and recent when `-S` reaches into history |
| `kill-pane`, `kill-window` | `close-window` |
| `select-pane`, `select-pane -T` | `focus-window`, `set-window` with `name` |
| `select-window`, `rename-window` | `select-workspace`, `set-workspace-name` |
| `respawn-pane -k` | `pane-grants`, then a request on the pane holder's unix socket. From a pane without `admin`, only the caller's own pane is respawned |

Every call names the caller's session, so nothing the shim does reaches
another. It holds no authority the caller's own tuios CLI does not. See
[TMUX_SHIM.md](TMUX_SHIM.md).

## Examples from a shell

Create a detached session, drive it, and read it back:

```sh
SOCK="${XDG_RUNTIME_DIR:-/run/user/$(id -u)}/tuios/tuios.sock"

# List windows in the most recently active session.
printf '{"id":1,"verb":"list-windows"}\n' | socat - "UNIX-CONNECT:$SOCK" | jq .

# Run a command in a pane and read the output.
printf '{"verb":"send-text","params":{"text":"date\n"}}\n' | socat - "UNIX-CONNECT:$SOCK"
printf '{"verb":"capture-pane","params":{"source":"recent","lines":5}}\n' \
  | socat - "UNIX-CONNECT:$SOCK" | jq -r .result.content

# Block until a build finishes instead of polling capture-pane.
printf '{"verb":"wait-for","params":{"condition":"window-output","pattern":"build succeeded","timeout":120000}}\n' \
  | socat - "UNIX-CONNECT:$SOCK" | jq .

# Watch every window's activity as newline-delimited events.
printf '{"verb":"subscribe","params":{"types":["output","bell","window-exit"]}}\n' \
  | socat - "UNIX-CONNECT:$SOCK" | jq -c .
```

`tuios subscribe` does the last one without socat, and resumes with
`--after-seq` and `--boot-id`.

The tuios CLI speaks this protocol directly. `tuios ls`, `tuios list-clients`,
`tuios kill-session`, `tuios send-keys`, `tuios capture-pane`,
`tuios list-windows`, `tuios session-info`, `tuios set-config`, and
`tuios get-config` are all verb protocol clients.

