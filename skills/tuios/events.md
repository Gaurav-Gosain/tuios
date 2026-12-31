# Events, verbs and the socket

Every command in this skill is a wrapper over the daemon's verb protocol. This
topic is for the parts with no wrapper, and for watching many things at once.

## The whole contract

```sh
tuios list-verbs
tuios list-verbs capture-pane
tuios list-verbs --json
```

`list-verbs` is every verb, every parameter with its type and accepted values,
the shape of what comes back, the stable error codes and the request envelope.
If you are unsure what something takes or returns, ask it. A verb with no
wrapper is reached by writing newline-delimited JSON to `$TUIOS_SOCKET` and
reading one JSON line back per request:

```json
{"id":1,"verb":"list-agents","params":{"session":"work"}}
```

`tuios call VERB '{...}'` sends one verb and prints its reply as JSON, for a
program that can start a process but cannot open the socket. A verb error
exits 1, bad input 2 and a daemon it cannot reach 3. It refuses the verbs
that hold the connection open, such as `subscribe`.

```sh
tuios call list-windows '{"session":"work"}'
```

A parameter the verb does not take is refused, not ignored, and the failure
lists what it does take. `invalid_params` naming a parameter you believed in
means the daemon is older than you think.

Everything works the same whether the session is attached locally, over SSH, in
tuios-web, or attached to nobody: one daemon, one socket, and no verb routes
through a client except the few that say `needs_client`.

## The event stream

```sh
tuios subscribe --types window-created,window-exit
tuios subscribe --types agent-state,attention
tuios subscribe --types client-session-changed
tuios subscribe --hosts --types agent-state
tuios subscribe --types transfer,transfer-progress,transfer-file
```

```
{"boot_id":"9f2c41d07a3e8b65","seq":133,"type":"subscribed"}
{"seq":134,"type":"window-created","session":"work","window":"86e5e19f-...","boot_id":"9f2c41d07a3e8b65","time":1786611217427984525}
```

For a person, `--format text` prints one readable line per event and sends
the ack to standard error:

```sh
tuios subscribe --format text --types agent-state
```

```
12:04:31  work api  working -> needs_input  Allow Bash?
```

`--state` keeps only the agent-state events with those new states, and sets
`--types agent-state` when you give no `--types`. `--once` exits after the
first event that passes the filters. `--count N` counts the same lines, gap
lines included. `--timeout MS` stops the stream, and with `--once` or `--count`
it exits 1 if the limit is not met:

```sh
tuios subscribe --state needs_input,errored --once --timeout 60000
```

Without `-s` it covers every session. Events start from the moment you
subscribe, so subscribe before you start the thing you want to watch. Useful
types: `agent-state`, `attention` (the Inbox changed), `notification` (a pane
sent OSC 9, 777 or 99), `command-started`, `command-finished` (with `exit_code`,
`duration_ms`, `command_seq`), `prompt`, `window-created`, `window-exit`.
`client-session-changed` carries `client_id`, the kernel peer `pid`, and the
`session` the client entered or left. `attached` is true when entering and false
when leaving, including a disconnect while attached. Pair it with
`tuios list-clients --json` to follow daemon connections (`tuios --skill clients`). A session rename
sends one with the new name for each client in the session.
`tuios list-verbs subscribe` lists them all, and a type that is not one of
them is refused. `agent-activity` (one entry of
a pane's activity ring, as `entry`: a prompt, a tool call, its result or a
finished turn) is opt-in: it arrives only when `--types` names it, and a
resumed stream does not replay it, so read `tuios agent-log` after a gap.
`transcript` (a pane's joined transcript grew or Pi's selected entry changed; a linear log's event carries the
`cursor` of `agent-transcript`, a document's or Pi's carries none, so read with
the cursor of your last reply) is opt-in in the same way. It is for a client that shows
the conversation to the person. `transfer-progress` (a copy's row while its bytes
move, at most four a second) and `transfer-file` (one file of a copy ended) are
opt-in in the same way. `layout-changed` (the panes on `workspace` opened,
closed, moved or changed size) is opt-in and not replayed. Read `tuios
list-windows` after it to get the new rectangles.

Every type, and what it reports:

| Type | When |
| --- | --- |
| `window-created`, `window-closed` | A pane opens or closes |
| `window-exit` | A pane's program exits |
| `window-retitled`, `window-moved`, `window-focused` | A pane's title, workspace or focus changes |
| `window-minimized`, `window-restored` | A pane is minimized or restored |
| `window-foreground` | The program a pane runs changes. Opt-in |
| `window-cwd` | A pane's shell moves to another folder: `title` is the new folder. Opt-in |
| `workspace-switched`, `workspace-renamed` | The workspace on screen, or a workspace name, changes |
| `layout-changed` | The panes on a workspace sit differently. Opt-in |
| `mode-changed` | A client switches between window and terminal mode |
| `session-created`, `session-closed` | A session is made or ends |
| `session-labelled` | A session's display name is set, changed or cleared (`title`); a rename raises `session-closed` and `session-created` instead |
| `client-session-changed` | A client enters or leaves a session |
| `agent-state`, `agent-message`, `agent-activity` | An agent changes state, gets mail, or logs activity |
| `agent-meta` | The meta of a pane's agent changes. Read `list-agents` again. Opt-in |
| `agent-seen` | A finished pane is looked at (`action` `seen`) or marked unread again (`action` `unread`) |
| `transcript` | The transcript a pane is joined to grows, or Pi's selected entry changes |
| `attention` | The Inbox changes |
| `notification`, `bell` | A pane sends a notification or a bell |
| `prompt`, `command-started`, `command-finished` | Shell integration marks in a pane |
| `output` | A pane writes output. High volume |
| `host-changed` | A host link connects or drops |
| `worktree-removed` | git removed a worktree tuios made: `path` is the folder, `session` its session, which may be gone |
| `keep-awake` | The daemon took or dropped the hold that keeps the machine awake (`state` `held` or `released`), or `keep_awake` changed (`mode`). `working` counts the working agent panes |
| `hold-changed` | A hold was `taken`, `renewed` or `released`, or its line changed: `waiting` (`action`). `hold` is its row, with `name`, `reason` and `label`, the holder. A release carries `reason`: `released`, `ttl`, `pane_closed` or `forced` |
| `transfer`, `transfer-progress` | A copy the daemon runs is created, changes state, ends, or leaves the list (`action` `removed`, after `transfer-clear` or 30 minutes after it ended); its progress, opt-in (`tuios --skill files`) |
| `transfer-file` | One file of a copy ended: `file` has `id`, `rel`, `state` (`done`, `same`, `skipped`, `conflict` or `failed`), `sha256`, `code`, `error`. Opt-in |
| `task-dispatch` | A dispatch mode or switch changes (`action`): `dispatch` is the whole status, and `reason` says why dispatch stopped by itself |
| `task-claimed`, `task-finished` | A pane took a task card, or finished it: `task` is the card's row, `window` the pane (`tuios --skill tasks`) |
| `task-changed` | A task card was `added`, `staged`, `blocked`, `unblocked`, `released`, `attached`, `detached` or `removed` (`action`). A release tuios made carries `reason`: `pane closed`, `agent left` or `restart`; an attach or a detach carries the attachment's name |
| `tml-event` | A person ran an `emit` on a TML surface, or the surface closed: `tml` has `surface`, `name`, `value`, `reason` (on a close) and `version`. Opt-in |
| `fan-verdict` | A judge recorded its verdict on a fan: one event per attempt, `session` is the attempt and `title` the session it picks. `tuios fan compare` shows the verdict |
| `option-set` | `set-option` (`tuios set-config`) recorded a value for a session: `key` and `value`. Opt-in |
| `tml-surface` | A TML surface opened, changed or closed: `tml_surface` has `surface`, `version`, `doc_version`, `ops` (the state patch, when small) and `closed`. For a client that draws surfaces from verbs. Opt-in |
| `plugin-ui` | What the native plugins ask of the person and show: `plugin_ui` has `asks` (each plugin that waits for approval) and `cells` (each dock cell), in full on each change, or one `notice`. A subscription gets the state at once. Only for a subscriber outside every pane. Opt-in |
| `daemon-upgraded` | A live upgrade (`tuios daemon upgrade`) replaced the daemon: `title` is the build the panes came from, `body` the build that has them, `state` is `upgraded`, `fallback`, or `recovered` when the new image died and the previous binary took the panes back under a new daemon pid |
| `theme` | The theme a client shows changes, a preview in the theme picker included: `theme` has the id, the background, and whether it is light or a preview. Opt-in |
| `gap` | Events were lost. See below |

The hook names (`after-new-window` and the rest) are not event types. The
daemon fires six hooks from these events: `window-created`, `window-closed`,
`window-focused`, `workspace-switched`, `agent-state` and `command-finished`.

## Resuming a dropped stream

Save the last numbered event's `seq` and `boot_id`. Use your saved values when you reconnect.

```sh
tuios subscribe --types agent-state --after-seq 134 --boot-id 9f2c41d07a3e8b65
```

The daemon normally replays matching events it kept after `--after-seq`.
It then sends live events. A `gap` line gives the `reason`.

- `boot_changed` means the boot ID differs, or you omitted it and the sequence number is too high.
  The daemon skips replay.
- `evicted` means the oldest events you requested have left the buffer.
- `not_retained` means the daemon published a type you selected but did not save it for replay.
  Examples include `output` and `layout-changed`.
- `overflow` means the live queue filled and the daemon dropped events.

For `evicted` and `not_retained`, the daemon still replays matching events it kept.
With the current boot ID, a sequence number above the current maximum returns `invalid_params`.
Check the saved pair before you retry.

After a gap, read the current state with `tuios list-agents` or `tuios list-attention`.
For layout changes, use `tuios list-windows`.
After a live upgrade (`tuios daemon upgrade`), reconnect with the saved pair and check for gaps.

A line with `"type":"subscription-ended"` is the last one: your access changed
and you may not subscribe any more. `body` says what is missing. Do not
resubscribe in a loop. Ask the person for the access.

To follow a list without missing a change, list first, then subscribe from the
listing's `seq` and `boot_id` (`list-attention --json` carries both).

## When to use which

Mail is a stored ring rather than an event, because an agent making one-shot
calls is never subscribed when someone writes to it. `wait-for` is the same
machinery with the bookkeeping done for you. Reach for `subscribe` only when you
need to watch several things at once, as a conductor does
(`tuios --skill recipes`).
