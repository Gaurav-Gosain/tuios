# Project Tapes (`.tuios.tape` autorun)

A project tape is a `.tuios.tape` file in a project directory. When the focused
shell inside TUIOS enters a directory that carries one, TUIOS can build a project
session and layout from it, the same way a `.envrc` file works for direnv.

Because a tape is arbitrary command execution (`Type "curl x | sh" Enter` is a
legal tape), the feature is built around a trust boundary: **an untrusted tape is
inert.** TUIOS only stats it, reads it once, hashes it, and shows it to you.
Nothing runs until you review the content and choose to run or trust it.

## Contents

- [Quick start](#quick-start)
- [The trust model](#the-trust-model)
- [The review dialog](#the-review-dialog)
- [Config: `autorun` modes](#config-autorun-modes)
- [The tape header](#the-tape-header)
- [The tape body](#the-tape-body)
- [Scope: what running a tape does](#scope-what-running-a-tape-does)
- [Security properties](#security-properties)

## Quick start

1. A `.tuios.tape` lives in a project you `cd` into inside TUIOS.
2. About 400ms later a passive banner slides in and a `tape ?` badge appears in
   the dock. Nothing has executed. Your shell never lost a keystroke.
3. Press `Ctrl+B` `T` `t` (or open the command palette with `Ctrl+P` and choose
   **Tape: review the project tape**). A dialog shows the tape's path, its trust
   status, what it will build, and its full content.
4. Read it, then choose an action:
   - **`r` Run once**: run it now without remembering the decision.
   - Press `t` or `Enter` to trust this version of the file and run it.
     On later visits, tuios uses your `autorun` setting.
   - Press `n` to stop prompts for this path. On a trusted tape, `n` revokes trust instead.
   - Press `Esc` or `q` to close the dialog. The dock badge stays visible.
5. In `ask` mode, press `Ctrl+B T t` to review a trusted tape again.
   Press `r` or `Enter` to run it.
   In `auto` mode, tuios runs a trusted tape on the first visit.

## The trust model

Trust is granted per **(canonical path, content hash)** pair, using direnv's
model:

- The path is the `realpath` of the tape; the hash is SHA-256 of its exact bytes.
- **Any edit to the file changes the hash and silently reverts it to untrusted.**
  A `git pull` that changes a trusted tape shows up as an untrusted, "changed
  since you trusted it" encounter, never a silent run.
- Approval and execution use the **same in-memory bytes**. TUIOS reads the file
  once, hashes that buffer, shows that buffer, and runs that buffer. The file on
  disk is never re-read between review and execution, so swapping the file (or a
  symlink target) after you approve changes nothing about what runs.

Trust decisions live in `$XDG_DATA_HOME/tuios/tape-trust.toml` (mode 0600). It is
per-machine state and does not travel with dotfile syncing.

### Ineligible tapes

tuios checks the file after it resolves symbolic links.
The file must be a regular file of at most 64 KiB.
On Unix, you must own the file. The group and other users must have no write permission.
These checks apply to the file itself. They do not check its parent directories.

If a check fails, the dialog shows the reason and offers only *Dismiss*.

### Denied tapes

**Never** records a deny entry keyed by **path only** (no hash), so editing the
file cannot prompt you again. A denied path produces no banner, no badge, and
no dialog. The store records each denied path in a `[[denied]]` entry.

## The review dialog

By default (`auto_review = false`), the dialog opens only when you ask for it
with `Ctrl+B T t` or the command palette. To open the dialog automatically for reviewable tapes, set `auto_review = true` under `[tape]`.
The dialog shows the following details.

- the tape's canonical path and trust status (including "changed since you
  trusted it" when a trusted tape was edited);
- a one-line summary of what running it does (e.g. `session "myproject"`), from a
  cheap header parse that executes nothing;
- the **full tape content**, scrollable with `↑`/`↓`. This is the security
  boundary: you approve what you can see.

## Config: `autorun` modes

```toml
[tape]
autorun = "ask"        # off | ask | auto
auto_review = false    # auto-open the review dialog on detection
show_status = true     # show the RUNNING pill while any tape plays
```

- **`off`**: no scanning, no indicators, feature invisible.
- **`ask`** (default) shows the badge and a banner unless `auto_review` opens the dialog. Choose a run option to start the tape.
- **`auto`**: a trusted, unedited tape runs automatically on entry. An untrusted
  or changed tape behaves exactly as in `ask`: banner, badge, dialog, never an
  autorun. There is no mode in which unreviewed content executes.

The environment variable `TUIOS_TAPE_AUTORUN` overrides the config for one run
(`TUIOS_TAPE_AUTORUN=off tuios ...`), useful for CI or poking at hostile code.

### `auto_review` (opt-in, default off)

By default a detected tape is passive: a banner and a dock badge, and you open
the review dialog yourself. Set `auto_review = true` to have the review dialog
open **automatically** when you enter a directory with a reviewable tape, saving
the keypress that opens it.

It never weakens the trust boundary: the auto-opened dialog still requires you to
choose Run once / Trust and run / Never / Not now. The behavior matrix:

| Mode | Tape | `auto_review = false` (default) | `auto_review = true` |
|------|------|--------------------------------|----------------------|
| `off` | any | nothing | nothing |
| `ask` | untrusted / trusted / changed | passive banner + badge | dialog opens automatically |
| `auto` | trusted, unedited | runs automatically (no dialog) | runs automatically (no dialog) |
| `auto` | untrusted / changed | passive banner + badge | dialog opens automatically |
| any | **denied** | nothing | nothing (deny is respected) |
| any | **ineligible** | passive notice | passive notice (no dismiss-only popup) |

The dialog auto-opens at most once per directory per session (the same
once-per-directory rule as the banner), only for the focused window, and never
while a tape is running. An ineligible tape keeps its passive one-line notice
rather than popping a dialog you cannot act on.


### `show_status` (default on)

While a tape plays, tuios shows a RUNNING pill with the progress, and
`tuios tape exec` shows the message "Remote: running a tape". Set
`show_status = false` to hide both. Use it when you record the screen with a
tape, so the recording shows the app and not the player. A tape that fails
still shows its error.

## The tape header

A project tape has an optional declarative header at the very top, before any
body command:

| Directive | Meaning | Default |
|-----------|---------|---------|
| `Session "name"` | Target session name | project directory basename |
| `Scope session\|current` | Where the tape runs | `session` |
| `Workspace N` | Workspace numbers start at 1. Use 0 to keep the current workspace. | none |
| `Require "command"` | Skip with a notice if a binary is missing | - |

Header directives must precede any body command; a directive that appears after a
body command is treated as body. A tape with no header runs with the defaults.

## The tape body

The body is a small, explicit layout language, a defined subset tuned for
building a project layout, not the full [recorder tape language](TAPE_SCRIPTING.md)
(whose one-command-per-line grammar cannot express `Type "x" Enter`,
`Split vertical`, or `Focus "name"` the way a project tape needs). One command per
line, keyword case-insensitive:

| Command | Effect |
|---------|--------|
| `Type "text" [Enter]` | Type text into the focused pane; optional `Enter` submits it |
| `Run "cmd"` | Shorthand for `Type "cmd" Enter` |
| `Enter` | Submit a line in the focused pane |
| `Split vertical\|horizontal\|left\|right\|up\|down` | Split the focused pane into a new tiled pane (`v`/`h` accepted). A side names where the new pane goes |
| `NewWindow ["name"]` | Create a new tiled pane |
| `RenameWindow "name"` | Name the focused pane (`Rename` is an alias) |
| `Focus "name"` | Focus a pane by name (`FocusWindow` is an alias) |
| `Sleep <duration>` | Pause, for example `500ms` or `1s` (`Wait` is an alias) |
| `EnableTiling` / `DisableTiling` | Toggle tiling |

Blank lines and lines starting with `#` are ignored, as is any unrecognized
command. A settle delay is inserted after each `Split`/`NewWindow` so the
asynchronously created pane is ready before the next command types into it.

A typical project tape:

```
# .tuios.tape for myproject
Session "myproject"
Require "pnpm"

RenameWindow "edit"
Type "nvim ." Enter

Split vertical
RenameWindow "serve"
Type "pnpm dev" Enter

Split horizontal
RenameWindow "sh"

Focus "edit"
```

## Scope: what running a tape does

### `Scope session` (default): session per project

When a tape runs, TUIOS:

1. Derives a session name (explicit `Session`, else the project basename).
2. **If a session with that name already exists, it switches to it and does not
   rebuild.** The session is the durable artifact; the tape is its constructor,
   run once. Re-entering the project never duplicates panes.
3. Otherwise it creates the session, seeds a window whose shell starts at the
   project root, builds the layout from the tape body, and switches you there.

This is the tmux-sessionizer model: re-entry is always "take me to the myproject
session", whether that means building it or just switching. Because the tape
always starts from a known state (fresh session, one window at the project root),
a keystroke script is deterministic instead of composing with whatever windows
happened to be open.

Session scope requires a daemon-backed session (`tuios new ...`). Outside one,
TUIOS falls back to running the tape in the current session and says so.

### `Scope current`: opt-in, best-effort

`Scope current` applies the tape to the current session, starting from the
focused window. It composes with whatever state exists, so it is honest
best-effort, good for tiny tapes ("split once, run `make watch`").

### Requirements

`Require "pnpm"` skips the whole tape with a notice if `pnpm` is not on `PATH`,
rather than typing a command into a shell that cannot run it.

## Security properties

- Only a trusted, unedited tape ever runs without a keypress (`auto` mode).
- Run once and Trust and run act on content you reviewed in the dialog.
- Execution uses the exact bytes hashed at review time, never a fresh read.
- A denied path never prompts or runs.
- A tape edited since it was trusted reverts to untrusted and re-prompts; it does
  not silently run the old trusted version.
- Detection is suppressed entirely while a tape is running, and a project root
  handled this run does not re-trigger, so a tape that `cd`s onward cannot chain
  another run.
- Remote (SSH) shells are ignored: TUIOS cannot read or verify a remote file, so
  it neither prompts nor runs.
