# Errors, and a daemon that is not running

Read the whole error before you try again. For a missing pane, check
`tuios list-windows`. For a missing session, check `tuios ls`. If a wait
for output ends too soon, check the pane with `tuios capture-pane`.
`tuios list-verbs --json` carries the same catalogue with a line per code.

## The codes

Over the socket every failure carries a stable code in the error envelope:
`invalid_request`, `unknown_verb`, `invalid_params`, `session_not_found`,
`session_exists`, `window_not_found`, `no_windows`, `pty_not_found`,
`lease_expired`, `plugin_needs_approval`, `plugin_admin_not_approved`,
`plugin_id_shadowed`,
`needs_client`, `cannot_render`, `option_not_found`, `command_failed`, `timeout`, `not_ready`,
`agent_blocked`, `prompt_stalled`, `loop_refused`, `rate_limited`,
`no_keyboard`, `forbidden`, `not_human`, `prompt_changed`, `condition_failed`, `not_resumable`,
`no_shell_integration`, `not_at_prompt`, `confirm_required`, `no_transcript`,
`full_screen`,
`unsupported_harness`,
`protocol_mismatch`, `unknown_host`, `host_unreachable`, `host_refused`, `port_closed`, `port_unreachable`,
`pane_ended`, `unknown_pane`, `not_worktree`, `worktree_dirty`, `worktree_detached`, `worktree_nested`, `worktree_not_locked`, `worktree_lock_live`, `git_failed`, `fan_exists`,
`repo_not_found`, `no_machine`, `branch_exists`, `not_repo`, `no_notes`, `hunk_changed`, `index_changed`,
`whole_file_only`, `agent_writing`, `revert_changed`, `no_checkpoint`, `nothing_to_commit`, `no_trash`,
`merge_conflict`, `checkout_dirty`, `no_remote`, `gh_unavailable`, `queue_full`,
`task_held`, `task_done`, `no_task`, `attachment_too_large`, `attachment_limit`, `no_attachment`, `held`,
`no_buffer`, `no_recording`, `no_pipe`, `no_row_ids`, `risk_unacknowledged`, `edit_unreviewed`, `agents_disabled`, `busy`, `too_many_connections`,
`no_file`, `file_exists`, `no_permission`, `hash_mismatch`, `source_changed`,
`cross_device`, `disk_full`, `no_transfer`, `same_session`, `pane_not_movable`,
`upgrade_refused`, `upgrade_not_answered`, `daemon_upgrading`, `upgrade_try_again`, `invalid_tml`, `no_surface`, `too_many_surfaces`,
`internal`. `internal` is a failure inside the daemon
that none of the others names; its message says what went wrong. The CLI folds
the same information into its messages.

## What each asks of you

A retry without a change fails the same way, except for `busy`, `too_many_connections`, `timeout`, `daemon_upgrading` and `upgrade_try_again`. The first two clear when other requests finish or other connections close. After `daemon_upgrading` the upgraded daemon answers a call that reads or waits, but a call that changes something may have partly run, so check what it did first (see the table below). After `upgrade_try_again` nothing ran, so make the call again.

| Code | What to do |
| --- | --- |
| `invalid_request` | The line was not a valid request, or the connection was in the wrong state for the verb. Check the JSON envelope (`tuios --skill events`). |
| `unknown_verb` | The daemon has no such verb. The hint names the closest one. `tuios list-verbs` lists them all. |
| `session_not_found` | No session has that name. The hint lists the live ones. Run `tuios ls`, or pass `-s "$TUIOS_SESSION"` for your own. |
| `session_exists` | A session already has that name. Pick another name. Do not assume you own the old session. |
| `window_not_found` | The `-w` target matched no pane. The hint lists the panes. Run `tuios list-windows -s "$TUIOS_SESSION"` and use a name or an id from it. |
| `no_windows` | The session has no panes. Open one with `tuios new-window`. |
| `pty_not_found` | The pane's program has exited, so nothing can read or type there. Close the pane, or open a new one. |
| `lease_expired` | An E frame on a `stream-pane` connection: you sent no L frame within the lease time, so the pane went back to the size its clients ask for. Send an L frame to hold the size again, and keep sending one before the lease runs out. |
| `plugin_needs_approval` | A plugin's error in `tuios plugins list` or `tuios plugins info`: it waits for the person's approval on this machine and does not run. Ask the person (`tuios ask-human`); only they approve a plugin. |
| `plugin_admin_not_approved` | A plugin's error: the approval does not cover its admin grant, or the files its commands name changed. Ask the person to run `tuios plugins approve ID --grant admin` in a terminal outside tuios. |
| `plugin_id_shadowed` | A plugin's error: another plugin with the same id was found first, so this copy does not run. Remove one of the two, or give one a new id. |
| `command_failed` | The attached client could not do what the verb asked. The message says why. |
| `timeout` | A `wait-for` condition did not match in time. Read the pane with `capture-pane` before you wait again, then wait with a larger `--timeout`. |
| `edit_unreviewed` | An allow for a held edit did not name in `edit_sha` the digest of the body the hold serves. Nothing was answered. Only the person allows an edit, from a client that shows its diff. |
| `risk_unacknowledged` | An allow for an approval that matches a risk rule did not name those rules in `risk_ack`. Nothing was answered. Read the rules with `get-approval`, or let the person answer. |
| `internal` | The daemon failed in a way no other code names. The message says what went wrong. Run `tuios logs`, and tell the person. |
| `invalid_params` | The daemon does not take a parameter you sent. If you believed in it, the daemon is older than you think: ask `list-verbs`. |
| `option_not_found` | The hint carries the closest option; `list-options` describes them all. |
| `needs_client` | Tiling, directional focus and popups need an attached client. Splitting, zooming, swapping and resizing a pane do not. Reading, writing, waiting, creating and moving never do. |
| `not_ready` | The target agent is mid-turn, or `unknown`. Wait for it, or look at it and pass `--force`. |
| `agent_blocked` | The target is on `needs_input`. Read its prompt with `peek-prompt` and ask the person. Do not type at it. |
| `prompt_stalled` | The text was typed and the agent showed no sign of taking it. Look at the pane before sending it again. |
| `loop_refused` | You addressed yourself, or would close a cycle of asks. Restructure. |
| `rate_limited` | Stop sending. Two agents are probably answering each other. |
| `no_keyboard` | `human` has no pane. Use `ask-human` or mail to `human`. |
| `queue_full` | The pane already holds `[agents.queue] max` queued messages. Wait for the agent to take them, or drop one with `tuios queue rm`. |
| `task_held` | Another pane holds the card you claimed. Nothing changed. Take another with `tuios task claim --next`, or wait for `task-changed` released. |
| `cannot_render` | The daemon is tuios-server, which has no drawing code. A verb that draws, such as `capture-pane` on a TML pane, fails. Run the daemon with tuios. `list-verbs` marks such a verb with `render.available` false. |
| `held` | Another holder has the hold. Nothing changed. The message names the holder, the reason and the age. Wait with `tuios wait-for hold-released NAME`, or ask the holder. Do not release it with `--force` unless the person asks. |
| `stale_hold` | Your hold ended before the call. Nothing changed. Another agent can have changed the thing. Look at it, then take the hold again. |
| `task_done` | You blocked a card that is done. Nothing changed. Move it to another stage first with `tuios task stage ID STAGE`. |
| `no_task` | No card has that id, or `claim --next` found none open: every card is held, blocked or done. `tuios task ls` lists them. Stop, or wait for `task-changed` added. |
| `attachment_too_large` | The file is over `[tasks] attachment_max_mib`, or the session's card files would be over `attachment_session_mib`. Nothing was attached. Attach a smaller file, or ask the person to raise the limit. |
| `attachment_limit` | The card holds `[tasks] attachments_per_card` attachments. Nothing was attached. Detach one with `tuios task detach ID NAME` first. |
| `no_attachment` | The card has no attachment by that name. Nothing changed. `tuios task attachments ID` lists the names. |
| `no_pipe` | From `pipe-pane` with no target, or `stop-pipe-pane`: the pane has no pipe, or its pipe ended. Nothing changed. `tuios pipe-pane --list` shows the pipes that run. |
| `no_recording` | From `record-pane stop` and `record-pane mark`: the pane is not being recorded, or its recording ended. Nothing changed. `tuios record-pane list` shows the recordings that run. |
| `no_buffer` | From the paste buffer verbs: no buffer has that name, or there are no buffers. Nothing was read, pasted or deleted. `tuios list-buffers` shows the names. |
| `busy` | The daemon had no room for the request now: other large requests held its memory, or the pane has not read the last large input. From `transfer-start`: another copy writes that path now. Nothing was done. Try again after a short wait, or when that copy ends. |
| `too_many_connections` | The daemon already serves as many connections as it takes, and closed yours. Nothing was done. Close some clients or commands, then try again. |
| `agents_disabled` | The person turned the agent features off with `[agents] enabled = false`, and the verb is one of them. Nothing was done. Do not retry. Tell the person. |
| `not_repo` | From `review-diff` and `review-note`: no git repository is under the pane, or its process runs on another machine. Nothing was read. |
| `no_notes` | From `send-review`: no unsent notes. Add one with `tuios review note`, or name sent ones with `--id` to send them again. |
| `hunk_changed` | From `review-stage` or `review-revert`: the file or the hunk is not in the diff now as it was read. Nothing was changed. Read the diff again with `review-diff` and the same `index`, `base` and `context`. |
| `index_changed` | From `review-stage` undo: the index changed after the call. Nothing was changed. Read the diff again. |
| `whole_file_only` | From `review-stage`: a rename, a binary file or a very large file is staged only whole. Nothing was changed. Leave `hunk` and `lines` out. `review-revert` does not revert such a file. |
| `agent_writing` | From `review-revert`: an agent that made a line of the hunk works now. Nothing was changed. Revert it once the agent is at rest, or send it a note with `review-note` and `send-review`. |
| `revert_changed` | From `review-revert` undo: the file changed around the hunk since the revert, or the daemon no longer keeps that revert. Nothing was changed. Read the diff again with `review-diff`. |
| `no_checkpoint` | From `checkpoint-diff` and `restore-checkpoint`: the pane has no checkpoint by that number. The hint lists the ones it has. Nothing was changed. |
| `nothing_to_commit` | From `ship-commit`: the work tree has no change. From `ship-push` and `ship-pr`: the branch has no commit. Nothing was changed. |
| `merge_conflict` | From `ship-merge`: the merge conflicted and was undone. The hint lists the files. Rebase the branch in the worktree, resolve them there, and merge again. |
| `checkout_dirty` | From `ship-merge`: the main checkout has changes, a merge in progress, or another branch checked out. Nothing was merged. Tell the person. Do not clean their checkout. |
| `no_remote` | From `ship-push` and `ship-pr`: no remote, or not the one named. Nothing was pushed. |
| `gh_unavailable` | From `ship-pr` and `ship-status`: gh is not installed or not logged in. Nothing was pushed. Tell the person to run `gh auth login`. |
| `forbidden` | Your pane's grants (`tuios --skill grants`), a link's policy on another machine, or sending as `human` from a pane. The message names what was needed. Tell the person; do not look for another way. |
| `no_trash` | The machine has no trash that tuios can use, so a delete there removes the file for good. Tell the person. Delete only if they say so. |
| `not_human` | Only the person may do this: `dismiss-attention`, `respond` (unless your pane holds `respond`) and `reply-approval`. Change your own state, or ask the person. |
| `prompt_changed` | The prompt moved or was answered before `respond` landed. Nothing was pressed. |
| `condition_failed` | An `if_` parameter names a condition that does not hold now. Nothing changed. Read the state again, then decide. |
| `not_resumable` | The pane has no conversation `resume-agent` can bring back. Nothing was typed. |
| `no_shell_integration`, `not_at_prompt` | From `run`: the shell sends no OSC 133 marks, or is busy. Nothing was typed. Use `send-text` and a marker, or `wait-for command-finished`. |
| `full_screen` | From `clear-history`: a full-screen program uses the pane. Nothing was cleared. Wait for the program to exit. |
| `no_row_ids` | From `pane-history`: the pane's emulator gives its history rows no ids. Nothing was read. Read the history with `capture-pane`. |
| `confirm_required` | A write by selector, or a `ship-push` or `ship-pr`. The hint lists the panes, or what would be sent, and a token. Check them, then call again with the token. |
| `no_transcript`, `unsupported_harness` | From `agent-transcript`: the pane is not joined to a transcript, or its harness keeps none this daemon reads. From `read-agent`: there is no conversation it can read yet. Read the pane with `capture-pane`. |
| `protocol_mismatch` | The caller's protocol version is outside what this daemon accepts. Use a matching tuios. |
| `unknown_host` | No host by that name. Names are matched exactly and never guessed. |
| `host_unreachable` | The host is not answering: its link is down or does not answer. Nothing was queued except mail. `tuios hosts` says why. |
| `host_refused` | The link is up and cannot take another connection. Close one. |
| `port_closed` | From `port-connect` and `tuios forward`: nothing listens on that port on the far machine's loopback. Start the program that serves it, or check the port. |
| `port_unreachable` | From `port-connect` and `tuios forward`: the port did not answer for another reason, such as a timeout or a firewall. The message has the system's error. |
| `pane_ended` | The window's pane ran on another machine and is gone for good: that machine's daemon no longer has it (it restarted), or the link stayed down past the time it was kept for. Nothing was sent. Do not retry: close the window and start the program again on that machine. `list-windows` shows it exited, with `host_ended` saying why. |
| `unknown_pane` | A pane id on the far machine is gone. Drop it. |
| `worktree_not_locked`, `worktree_lock_live` | From `unlock-worktree`. Nothing was changed. `worktree_not_locked` means git does not hold the worktree locked. `worktree_lock_live` means a live process holds the lock: the pid in the reason still runs, or a pane works in the worktree. Ask the person before you pass `--force`. |
| `not_worktree`, `worktree_dirty`, `worktree_detached`, `worktree_nested`, `git_failed`, `repo_not_found` | From the worktree verbs and `start-agent`. A dirty worktree is left alone until you pass `--stash` or `--force`. A worktree on a detached HEAD holding commits no branch has is refused — removing it would lose those commits; commit them onto a branch, or pass `--force` to lose them. A worktree holding a nested git repository in an ignored or untracked path is refused — removing it would delete that repository with its history, and no stash can save it; remove the nested repository first, or pass `--force` to lose it. `repo_not_found` means that machine has no checkout of the origin: pass `--clone`. |
| `no_machine` | From `place-agent`, and `start-agent -s any:` or `fan --host any`: no machine can start the agent now. The message gives each machine's reason. Fix one machine (sign the agent in, clone the repository, wait for an agent there to finish), or name a machine. Nothing was started. |
| `branch_exists` | From `new-worktree` with `new_branch`: the branch, its worktree folder or its session exists already. Nothing was made. Choose another branch. |
| `fan_exists` | From `fan`: a fan by that name is in that repository. Nothing was started. Pick another name, or pass `--join` with a session of that fan to add attempts to it. |
| `no_file`, `file_exists`, `no_permission` | From the file verbs and `transfer-start`: the path is not there, the destination is there and the call did not say what to do with it, or the user the daemon runs as may not touch it. Nothing was changed. For `file_exists`, ask the person, then pass `conflict`. |
| `hash_mismatch` | A copy's bytes did not match the original's sha256. The copy was removed, and the transfer copies that file once more by itself. A second mismatch fails the transfer: the disk or the file may be changing. `tuios cp` exits 6. |
| `source_changed` | A file changed on its machine while it was copied: its size or time is not what the copy started from. Nothing was put in place for it. Copy it again when nothing writes it. `tuios cp` exits 6. |
| `cross_device` | `file-rename` cannot move a path to another disk. Copy it with `transfer-start` and `move`. |
| `disk_full` | The disk had no room. What was written stays in the part, and `transfer-resume` goes on from it once there is space. |
| `no_transfer` | No transfer has that id. A finished transfer leaves the list 30 minutes after it ends. |
| `upgrade_refused` | From `daemon-upgrade`: the new binary failed its check, the daemon holds something a live upgrade cannot hand over (a pane on another machine, a running fan check, a capturing popup), or the platform has no live upgrade. Nothing was changed. The message says which. Tell the person. |
| `upgrade_not_answered` | From `daemon-upgrade` in your pane: nobody answered the dialog at an attached client within 60 seconds, or it closed with no answer. Nothing was changed. Ask the person to choose Yes when you run it again, or to run `tuios daemon upgrade` from a terminal outside tuios. |
| `daemon_upgrading` | A live upgrade replaced the daemon while your call ran or waited, and the connection closed. Your pane and its program are as they were. A call that reads or waits can be made again: the upgraded daemon answers it. A call that changes something, such as `fan` or `send-text`, may have partly run, so check what it did before you make it again. |
| `upgrade_try_again` | A live upgrade was under way when this call came, and the daemon did not run it. Nothing was done. The connection closes after it. Make the call again on a new connection: the upgraded daemon answers it. A `tuios` command does this by itself. |
| `same_session`, `pane_not_movable` | From `move-window` with `to_session`: the window is already in that session, or it is a popup, a scratch pane, a TML pane or a pane on another machine. Nothing moved. |
| `invalid_tml` | A TML document does not parse or validate. The error lists each problem with a JSON Pointer to the node and the fix. Run `tuios tml validate`. |
| `no_surface` | No open TML surface has that id. It closed, or the id is wrong. |
| `too_many_surfaces` | The caller holds as many open TML surfaces as it may: one caller holds 8, and the person 32 per session. Close one first. |

## The exit codes of tuios cp

`tuios cp` and `tuios transfers wait` fold the codes into exit codes
(`tuios --skill files`):

| Exit | What it means |
| --- | --- |
| `0` | Every file was copied, or was there with the same bytes |
| `1` | The copy failed. The message names the cause and the fix |
| `2` | The command line is wrong: `invalid_params`, or `unknown_host` |
| `3` | Done, but some items were not copied: links, pipes, devices, files made at the destination during the copy, or files that differ with no `--conflict` given |
| `4` | `forbidden`: your pane grants or the host's link policy. That is the person's decision. Tell them |
| `5` | `host_unreachable` or `host_refused` for `--timeout`. The copy still waits in the daemon |
| `6` | `hash_mismatch` twice, or `source_changed` |
| `130` | Cancelled |

## When the daemon is not running

`tuios ls` tells a script which situation it is in by its exit code: 0 is a
running daemon (even one with no sessions), 3 is no daemon, and 1 is a failure.
With no daemon, sessions saved on disk are listed anyway:

```
saved: on disk only, with no daemon running to hold it.
```

`tuios attach` starts the daemon and restores the saved sessions before
attaching. From a script, `tuios start-server` restores without taking over the
terminal. A restored session keeps its names, workspace names, window ids and
window names, and is marked:

```
restored: the layout came back from saved state, and the shells are new.
```

The shells are new: scrollback is empty, whatever ran is gone, and mail and
agent state died with the old daemon. Treat a restored session as panes to be
started again, addressed by the ids and names you already know. An agent
conversation can come back with `resume-agent` (`tuios --skill state`).

A live upgrade is different: `tuios daemon upgrade` swaps the daemon's binary with every pane's program still running, so your process, its pid and its pane id stay as they were and nothing is restored. A call in flight ends with `daemon_upgrading`: call again if it only read or waited, and check what it did first if it changed something. An event stream drops and resumes with `--after-seq` and the same `boot_id`. Run `tuios daemon upgrade` only when the person asks: it restarts what every session runs under. From your pane it waits while tuios asks the person in a dialog at their client, for up to a minute. Anything but their Yes refuses with `daemon-upgrade is for the person`, followed by why. When nobody answered the dialog in time, the code is `upgrade_not_answered`: ask the person to choose Yes, then run it again. Every other refusal is `forbidden`. After "The person answered No", do not ask again unless they do. After no client attached, ask them to attach, then run it again. Nothing is changed. Do not try to answer the dialog yourself: nothing a pane sends counts. Never add `--or-restart` on your own: when the daemon cannot be upgraded live, it restarts it, which ends every program in every pane, yours included.

## The person's setup

`startup.daemon` ships on, so a plain `tuios` attaches to a daemon session. What
decides whether you have a socket is `TUIOS_ENV`, so guard on that. For a
session that will not start, `tuios --standalone` and `TUIOS_NO_DAEMON=1` skip
the daemon for a run and for a shell. `tuios logs` shows the daemon's log.
