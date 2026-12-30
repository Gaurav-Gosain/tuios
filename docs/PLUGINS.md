# tuios plugins

A plugin is a folder with one manifest and any programs you like. tuios runs the
programs. The programs call tuios through the command line or the JSON socket.

> **A plugin is not sandboxed.** An enabled plugin runs with your rights. It can
> read your files, change your dotfiles and run any program. Grants limit what a
> plugin can ask of tuios. They stop mistakes and misled tools. They do not stop
> a program that tries to escape. Install only plugins you trust.

## Write a plugin in ten minutes

You need a shell and a running tuios. The fastest start is
`tuios plugins new NAME`, which creates a working folder with a manifest, a script,
a README, and a GitHub workflow. Run `tuios plugins dev PATH` (for example
`tuios plugins dev ./NAME`) to run the folder and reload it when you save a file.

This plugin, written by hand, shows the last commits of the folder you work in,
in a popup.

Make a folder with two files. `tuios-plugin.toml`:

```toml
api = 1
id = "me.commits"
name = "Commits"
version = "0.1.0"

[[process]]
id = "show"
run = "pane"
title = "Last commits"
placement = "popup"
command = ["./show.sh"]
```

`show.sh`:

```sh
#!/bin/sh
cd "$TUIOS_PLUGIN_CWD" || exit 1
git log --oneline --graph -30 | less
```

Install it from a terminal outside tuios:

```sh
chmod +x show.sh
tuios plugins install .
```

tuios shows what the plugin runs and asks. Say yes. Open the command palette in
tuios and choose **Commits: Last commits**. Press `q` to close the popup.

To change the plugin, edit `show.sh` and open the popup again. tuios uses the
folder in place. When you change the manifest, tuios asks for your approval
again. Run `tuios plugins install .` to answer.

To remove the plugin, run `tuios plugins uninstall me.commits`. tuios keeps your
folder.

## Themes

A plugin can bring themes. Name each file in the manifest:

```toml
[[theme]]
file = "themes/dusk.json"
```

A theme file has the format of `docs/THEMES.md`. When the plugin is enabled, its
themes load with your own, and the theme picker and `[appearance] theme` take
them. A theme file of your own in `~/.config/tuios/themes/` with the same id
wins over a plugin's.

A plugin of files only runs no program and asks for no grant. It needs no
approval beyond the install. `tuios plugins install themes` installs the themes
that ship with tuios.

## Quick look previewers

A `[[previewer]]` is a command that quick look runs for a type of file. Quick
look shows what it prints.

```toml
[[previewer]]
id = "docx"
match = ["*.docx"]
command = ["./bin/docx-preview", "{path}", "{width}"]
output = "ansi"
```

It has `id` and the keys of `[[quick_look.previewer]]` in the config:
`match`, `mime`, `folder`, `command`, `output` and `timeout`. See
[Previewers in quick look](CONFIGURATION.md#previewers-in-quick-look). The tab
in quick look shows `PLUGIN/ID`, such as `yourname.docs/docx`.

- A program with a `/` in its name is found from the plugin folder. A program
  without one is found on `PATH`.
- A previewer runs a program, so the plugin waits for your approval. The
  approval lists each previewer.
- It runs only while the plugin is enabled and approved.
- The previewers of your config come first. So a previewer of your own wins
  over the one of a plugin.
- A previewer gets no `TUIOS_` variable, such as `TUIOS_PLUGIN_TOKEN`. It
  cannot call tuios as the plugin or as a pane.

## Screen savers

A plugin can bring a screen saver as a frames file: text frames with times and
colours. tuios plays it, and no program runs, so a plugin of savers needs no
approval beyond the install. A tool, such as an editor for ASCII art, can write
the file.

```toml
[[saver]]
id = "blink"
file = "savers/blink.txt"
```

Choose it with `effect = "plugin/ID/SAVER"` in `[screensaver]`, such as
`plugin/you.faces/blink`. `tuios plugins check` reads each frames file and
names the line that is wrong.

### The frames file

```text
tuios-saver 1
size 7 3
fps 4
color e #5fd7ff
color m bright_red

frame
 o   o
   ^
 \___/
colors
 e   e

 mmmmm

frame 300
 -   -
   ^
 \___/
```

- The first line is `tuios-saver 1`.
- `size COLS ROWS` comes once, before the first frame: at most 400 by 200.
- `fps N` sets the time of each frame after it, from 1 to 50. The default is 10.
- `color LETTER COLOUR` names a colour: `#rrggbb`, or an ANSI name from `black`
  to `bright_white`, which follows the theme.
- `frame` starts a frame of ROWS lines. `frame MS` shows it for MS milliseconds.
- `colors` after a frame gives a letter per cell, in ROWS lines. A space keeps
  the default colour.
- A line that starts with `#` outside a frame is a comment.
- A file has at most 2,000 frames and 4 MB. The drawn frames can have at most
  16 MB. Each colour change adds about 20 bytes.
- The file must be in the plugin folder. A link to a file outside the folder
  stops the plugin from loading.
- tuios centres the frames on the screen and loops them until a key or the
  mouse.

## Publish a plugin

A plugin is a git repository. People install it with
`tuios plugins install OWNER/REPO`, and `tuios plugins update` follows its default
branch. To publish a version, push a tag such as `v0.1.0`. People install it with
`tuios plugins install OWNER/REPO@v0.1.0`. The workflow that `tuios plugins new`
writes runs `tuios plugins check` on each push, and attaches an archive of the
plugin and its checksum to the release of each tag.

Keep `version` in the manifest in step with the tag. Change the manifest only
when you must: a new grant or a new command asks every person again.

## Commands

Run these from a terminal outside tuios. From a tuios pane, `install`, `update`, `uninstall`, `approve`, `enable`, `disable`, `link`, `unlink` and `build` ask the person first, in a dialog at an attached client. See [Changes asked from a pane](#changes-asked-from-a-pane).

| Command | What it does |
|---|---|
| `tuios plugins install SOURCE` | Get, build and enable a plugin. `SOURCE` is the name of a tuios plugin such as `pr-status`, `owner/repo[/dir][@ref]`, a git URL or a folder. |
| `tuios plugins update [ID...]` | Move plugins to the newest commit of their ref. Shows the commits and asks. `--check` changes nothing. |
| `tuios plugins uninstall ID` | Stop a plugin, close its panes and remove it. |
| `tuios plugins list` | Show each plugin, its state and the reason for that state. |
| `tuios plugins info ID` | Show what a plugin runs and what it asks for. |
| `tuios plugins approve ID` | Allow a plugin that waits, or deny it with `--deny`. |
| `tuios plugins enable ID`, `disable ID` | Start or stop a plugin. |
| `tuios plugins link DIR`, `unlink ID` | Add a folder to the list of plugins, or remove it. |
| `tuios plugins build ID` | Run the build commands again. |
| `tuios plugins run ID ACTION` | Run an action. `--wait` prints its output. |
| `tuios plugins open ID PANE` | Open a pane of the plugin. |
| `tuios plugins log [ID]` | Show the last runs and their output. |
| `tuios plugins stats` | Show what each plugin costs: processes and memory now, and runs and run time since the daemon started. |
| `tuios plugins new NAME` | Make a plugin folder that works, with a GitHub workflow. `--id` sets the id. |
| `tuios plugins check [PATH]` | Read a plugin folder as tuios would and say what is wrong. Exits 1 when it cannot load. A CI job can run it. |
| `tuios plugins dev PATH` | Install a folder in place and reload it when a file changes. It asks once at the start. |

`tuios --skill plugins` prints this page's rules for an agent.

### What the install shows

Before `tuios plugins install` changes something, it shows a report and asks `Continue?`. `tuios plugins update` shows the same report, and `tuios plugins info ID` shows it for a plugin that is installed. The dialog for a change from a pane shows it too.

| Line | What it says |
|---|---|
| `from` | The repository, the ref and the folder in the repository, or the folder on this machine. |
| `commit` | The full commit that tuios installs and writes to `plugins.lock`. |
| `works` | Whether the plugin works with this tuios: `min_tuios` against this version, and `platforms` against this machine. A plugin with a WASM part or a newer `api` does not install, and the error says why. |
| `kind` | A process plugin, which runs programs, or a plugin of files only, such as themes and screen savers. It also counts the cells in the dock. |
| `network` | `[permissions] network`. A plugin of files only uses no network. A plugin that runs programs and does not declare it can use the network. |
| `licence` | The licence that tuios finds in a `LICENSE`, `LICENCE`, `COPYING` or `UNLICENSE` file of the plugin folder, or of the repository above it. tuios knows the MIT, Apache, BSD, ISC, MPL, GPL, LGPL, AGPL, Unlicense and CC0 texts, and an `SPDX-License-Identifier` line. |

Then it lists the build commands, what runs when the plugin is enabled, and the grants. The declarations are what the author says. Grants are not a sandbox, and tuios does not stop a program that uses the network.

`--yes` installs without the question, for a script. The report still prints. tuios asks again, also with `--yes`, when the manifest is different from the one approved in `plugins.lock`.

## The manifest

`tuios-plugin.toml` is at the top of the plugin folder. tuios refuses a key it
does not know, so a typo fails at once.

| Key | Required | Meaning |
|---|---|---|
| `api` | yes | The plugin API version. Write `1`. |
| `id` | yes | Letters, digits, `.`, `-` and `_`. Use `yourname.plugin`. |
| `name` | yes | The name people see. |
| `version` | yes | The version of the plugin, such as `0.1.0`. |
| `description` | no | One sentence. |
| `min_tuios` | no | The oldest tuios that runs this plugin. |
| `platforms` | no | `linux`, `macos`, `windows`. Leave it out for every platform. tuios runs a tuios plugin on Linux and macOS only today. |
| `[permissions] grants` | no | The grants the plugin asks for. Leave it out for none. |
| `[permissions] network` | no | `true` when the programs of the plugin use the network, `false` when they do not. The install shows it. tuios does not enforce it. A plugin that sets it sets `min_tuios` to the next release. |
| `[[build]] command` | no | A command that `install` runs in the plugin folder. |
| `[[process]]` | no | A program that tuios runs. See below. |
| `[[cell]]` | no | A dock cell (`id`, `side`: `left`, `center`, or `right`). Requires the `ui` grant. See [Show something](#show-something). |
| `[[theme]] file` | no | A theme file in the plugin folder, such as `themes/dusk.json`. See [Themes](#themes). |
| `[[saver]]` | no | A screen saver frames file (`id`, `file`). See [Screen savers](#screen-savers). |
| `[[previewer]]` | no | A command that quick look runs for a type of file. See [Quick look previewers](#quick-look-previewers). |
| `[herdr] manifest` | no | Take the commands from a `herdr-plugin.toml`. |

A `[[process]]` has `id`, `run` and `command`. `run` says when it runs:

| `run` | When it runs | Other keys | Cost when idle |
|---|---|---|---|
| `action` | When a person runs it from the palette, a key or `tuios plugins run` | `title`, `description`, `contexts`, `platforms` | None |
| `pane` | When a person opens it from the palette or `tuios plugins open` | `title`, `description`, `placement`, `width`, `height`, `platforms` | None |
| `event` | Each time an event in `on` happens, such as a focus. The command runs and exits | `on`, `platforms` | None. A run when the event happens |
| `startup` | Once, when the daemon starts or you enable the plugin | `platforms` | A process and a reaper for as long as it runs |
| `spawn` | Before each new shell pane starts. It can change the program, the arguments, the folder and the variables of the pane | `platforms` | None. A run before each new shell pane |

`placement` is `popup`, `overlay`, `split`, `tab` or `zoomed`. A `command` is an
argv array. No shell reads it. A program with a `/` in its name is found from the
plugin folder. A program without one is found on `PATH`.

The events are `pane.created`, `pane.closed`, `pane.focused`, `pane.moved`,
`pane.exited`, `pane.agent_detected`, `pane.agent_status_changed`, the same for
`tab` (`created`, `closed`, `renamed`, `moved`, `focused`) and `workspace`
(`created`, `updated`, `closed`, `renamed`, `moved`, `reordered`, `focused`), and
`worktree.created`, `worktree.opened` and `worktree.removed`. tuios sends
`worktree.removed` when git removes a worktree that tuios made, with the folder
in `data.path` of `TUIOS_PLUGIN_EVENT_JSON`. It does not send
`worktree.created` or `worktree.opened` yet. A plugin runs at most 20 event
commands in 10 seconds. tuios drops the rest.

### Spawn hooks

A `spawn` process needs the `admin` grant. It reads one JSON object on stdin:

```json
{"program": "/bin/zsh", "args": [], "cwd": "/home/me/src", "session": "work", "pane_id": "3f2a..."}
```

It prints one JSON object on stdout, or nothing. Each key is optional. A key
that is not there changes nothing.

| Key | Meaning |
|---|---|
| `program` | The shell to start instead. |
| `args` | The arguments after the program. tuios puts its shell integration arguments first. |
| `cwd` | The folder for the pane. tuios ignores a path that is not a folder. |
| `env` | Variables to set, as an object of names and values. They replace the variables of an approved `.tuios-env` file. |
| `unset` | Names of variables to remove. |

- All the spawn hooks of one pane have 200 ms together. After that, tuios stops the hooks and starts the pane without a change. The daemon log says which hook was too slow.
- A hook that exits with an error or prints text that is not JSON changes nothing. The daemon log shows the error.
- Hooks run in the order of the plugin id. A later hook wins.
- A hook cannot set or remove a `TUIOS_*` or `HERDR_*` variable.
- A hook runs for shell panes only. A pane that runs a command does not run it.

**Use an action, a pane or an event when you can.** They cost nothing until a
person uses them or the event happens. A `startup` process stays in memory and wakes up for as long as it runs.
Use one only when the plugin must watch something all the time.

## The environment

Every process of a tuios plugin gets these variables.

| Variable | Value |
|---|---|
| `TUIOS_BIN` | The tuios binary that runs the plugin. Use it instead of `tuios`, which depends on `PATH`. |
| `TUIOS_SOCKET` | The socket of that daemon. The command line reads it. |
| `TUIOS_PLUGIN_ROOT` | The plugin folder. |
| `TUIOS_PLUGIN_CONFIG_DIR` | A folder for the plugin's settings. An update keeps it. |
| `TUIOS_PLUGIN_STATE_DIR` | A folder for the plugin's data. An update keeps it. |
| `TUIOS_PLUGIN_ENTRY` | The `id` of the `[[process]]`, for an action or a pane. |
| `TUIOS_PLUGIN_EVENT` | The event that ran an `event` process, such as `pane.focused`. |
| `TUIOS_PLUGIN_EVENT_JSON` | The event as JSON. |
| `TUIOS_PLUGIN_EVENT_SEQ` | The number of the event. A later event has a higher number. tuios starts the run of each event at once, so two runs can end in either order. Compare the numbers to keep the newest. |
| `TUIOS_PLUGIN_SESSION` | The session of the focused pane. `-s` takes it. |
| `TUIOS_PLUGIN_PANE` | The focused pane. `-w` takes it. |
| `TUIOS_PLUGIN_CWD` | The folder of the focused pane. |
| `TUIOS_PLUGIN_CONTEXT_JSON` | All of the above context as JSON, with the agent and the selected text. A click on a dock cell from a client attached to another machine adds `attached_host`, the `[hosts]` name of that machine. |
| `TUIOS_PLUGIN_ID`, `TUIOS_PLUGIN_TOKEN` | Who the process is. A pane of the plugin does not get these. Do not print the token. |

A plugin process starts from the daemon's environment less the pane, session
and agent variables of the command that started the daemon, as a pane does.

A background process runs in the plugin folder, with no terminal and stdin
closed. tuios keeps the first 64 KiB of its output. `tuios plugins log` shows it.
A pane starts in the plugin folder too.

## Call tuios

The command line is the base. `"$TUIOS_BIN" list-verbs` lists every verb of the
JSON socket. `"$TUIOS_BIN" call VERB` calls one. Add `--json` to read a listing
in a script. An error says what happened, and its last line says what to do next.
`tuios --skill errors` lists every code.

```sh
"$TUIOS_BIN" list-agents -s "$TUIOS_PLUGIN_SESSION" --json
"$TUIOS_BIN" capture-pane -s "$TUIOS_PLUGIN_SESSION" -w "$TUIOS_PLUGIN_PANE"
```

## Grants

A plugin holds only the grants you allowed, in every session. It is in no pane.

| Grant | What the plugin can do |
|---|---|
| none | What every pane may do. |
| `read` | Reads every session and pane on this machine. |
| `write` | Types into your panes and shells, so it can run commands as you. It stops at an agent's approval prompt. |
| `fan` | Starts agents in new sessions. |
| `ui` | Shows cells, panels, messages and prompts. It cannot type or read panes. |
| `admin` | Does all that you can do in tuios. It needs `--grant admin`. |

A plugin never holds `respond`, and it never acts as you. Ask for the least you
need. A plugin that only opens a pane needs no grant. A plugin that shows a status
needs `ui`.

## Show something

A plugin with the `ui` grant shows text in the dock and sends messages. Name each
cell in the manifest:

```toml
[permissions]
grants = ["ui"]

[[cell]]
id = "status"
side = "right"    # left, center or right
```

Set the cell from any command, then let the command exit. The daemon keeps the
text, so no process waits. Set a cell when its value changes. tuios draws on a
change only, and the same text costs nothing.

```sh
"$TUIOS_BIN" plugin-cell set status "CI ok" --action open
"$TUIOS_BIN" plugin-cell clear status
"$TUIOS_BIN" plugin-notify "The build failed" --level error
```

- `--action` names an action of the plugin. A click on the cell runs it.
- `--pane` names a pane of the plugin. A click on the cell opens it, as the palette does. The pane gets `TUIOS_PLUGIN_CELL` with the id of the cell. Only a click opens it, so the plugin cannot open the pane itself. Set `--action` or `--pane`, not both.
- A cell is one line of at most 512 bytes. SGR colour stays. tuios drops other
  control sequences, and cuts the cell to 24 cells on the dock.
- A plugin can name up to 8 cells. The daemon allows 8 UI updates per second. It rejects extra `plugin-notify` calls. It combines extra `plugin-cell` updates and draws the latest values when the limit resets.
- tuios puts the plugin's name before a message. A message can have the level
  `info`, `warning` or `error`.
- While a message shows, it can hide cells on the right of the dock.
- The cells go when the plugin stops. A new daemon starts with no cells. Set them
  again from a `startup` process or the next action.
- To place a cell yourself, add `plugin/ID/CELL` to a list in `[dock]`.

With `ui`, a plugin asks you for text or a choice in the palette. The
command prints your answer:

```sh
env=$("$TUIOS_BIN" prompt pick "Deploy to?" --item stg=Staging --item prod=Production) || exit
```

`tuios prompt --help` has the exit statuses.

`"$TUIOS_BIN" tml show FILE -s "$TUIOS_PLUGIN_SESSION"` opens a panel. With `ui`, a
plugin opens, changes and closes its own panels. A `pane()` action in a panel of
a plugin does nothing. `tuios --skill tml` has the components.

## What tuios promises

- **`api = 1` stays.** A plugin written for `api = 1` keeps working in every later
  tuios that reads `api = 1`. These names keep their meaning: the manifest keys,
  the `TUIOS_*` variables, the `tuios plugins` commands and the JSON verbs.
- **New things are additions.** A tuios can add a key, a grant, a `run` value or a
  variable in `api = 1`. It does not change what an old one means. A plugin that
  uses a new one sets `min_tuios`.
- **A removal has a warning first.** A name that goes away stays as an alias for
  at least one minor release. `tuios plugins info` shows a warning, and the list
  below records it. Only a new `api` number removes a name.
- **An older tuios never guesses.** When a manifest has a newer `api`, a key, a
  grant or a `run` value that this tuios does not know, tuios refuses the plugin.
  It says what is wrong and tells you to run `tuios update`. It does not crash,
  and it does not ignore a grant.
- **A changed manifest asks again.** tuios asks for your approval when what the
  plugin runs or asks for changes. A new `api` number alone does not ask.
- **Before v1.0, the rest can move.** The output of `tuios plugins list` is for
  people. Use `--json` in a script.

## What changed in the API

| tuios | Change | What to do |
|---|---|---|
| next | New: `run = "spawn"`. A spawn hook changes a new shell pane before it starts. It needs `admin`. | A plugin that uses it sets `min_tuios`. |
| next | New: `tuios plugin-cell set --pane`. A click on the cell opens a pane of the plugin, with `TUIOS_PLUGIN_CELL`. | A plugin that uses it sets `min_tuios`. |
| next | tuios sends `worktree.removed`, with `data.path`. | A plugin that needs it sets `min_tuios`. |
| next | New: `tuios plugins update`. | Nothing. |
| next | New: `tuios plugins stats`. | Nothing. |
| next | New: `[[theme]]`. A plugin of files only needs no approval. | Nothing. |
| next | New: `[[saver]]` and the frames file. | Nothing. |
| next | New: `tuios plugins new`, `check` and `dev`. `check` warns on an old key such as `schema`. | Run `tuios plugins check` in your CI. |
| next | New: `run = "event"` with `on`, `TUIOS_PLUGIN_EVENT` and `TUIOS_PLUGIN_EVENT_JSON`. | Move hooks out of a `herdr-plugin.toml`. |
| next | New: `tuios plugins install NAME` for the plugins of the tuios release. | Nothing. |
| next | The sketch plugin draws in the agents thread and in quick look, as text and as a picture. An install from its folder or from GitHub builds its program. A plugin of the tuios release runs no build command. | Nothing. |
| next | `tuios plugins install ci` installs the CI plugin with its program from the release. | Nothing. |
| next | tuios draws eight Mermaid types itself. `tuios plugins install sketch` brings the rest to `tuios mermaid` and to TML panels. | Nothing. |
| next | New: the `ui` grant, `[[cell]]`, `tuios plugin-cell` and `tuios plugin-notify`. | A plugin that uses them sets `min_tuios`. A plugin that held `write` only to open a panel can ask for `ui`. |
| next | `api` replaces `schema`. `schema = 1` still works and `tuios plugins info` warns. | Write `api = 1`. |
| next | New variables: `TUIOS_BIN`, `TUIOS_PLUGIN_ROOT`, `TUIOS_PLUGIN_CONFIG_DIR`, `TUIOS_PLUGIN_STATE_DIR`, `TUIOS_PLUGIN_ENTRY`, `TUIOS_PLUGIN_SESSION`, `TUIOS_PLUGIN_PANE`, `TUIOS_PLUGIN_CWD`, `TUIOS_PLUGIN_CONTEXT_JSON`. | Use these instead of `HERDR_PLUGIN_*` in a tuios plugin. |

## Not in this tuios yet


These parts are planned. The names are the ones the plan uses, and they can change
until a release has them. A manifest that uses one is refused today.

| Part | Names | What it adds |
|---|---|---|
| A timer | `run = "interval"`, `every = "60s"` | Runs a command on a timer that exists only while the plugin is enabled. |
| Suggested keys | `[[key]]` | Offers a key. It is off until you accept it. |

## Reference

### Install

`tuios plugins install` gets a plugin with git, builds
it and enables it:

```bash
tuios plugins install owner/repo          # github.com, default branch
tuios plugins install owner/repo@v0.3     # a tag, a branch or a full commit
tuios plugins install https://gitlab.com/a/b.git@main    # any git URL: https, ssh, git@ or file
tuios plugins install ./my-plugin                        # a folder on this machine, used in place
```

tuios gets the source into a temporary folder. Then it shows the commit, the
folder, the build commands and what the plugin runs, and asks. Add `--yes`
to skip the question. Add `--no-enable` to leave the plugin off, and `--no-build` to
skip the build. You need `git` on your `PATH`.

tuios writes the source, the ref and the exact commit to `plugins.lock`
beside `config.toml`. Each install builds into a new folder,
`$XDG_DATA_HOME/tuios/plugins/<id>/<commit12>-<nonce>/`, where `<commit12>`
is the first 12 characters of the commit. The folder does not move after
the build. The state file `$XDG_DATA_HOME/tuios/plugins/%state.toml` names
the folder that runs on this machine. It stays out of `plugins.lock`, so
you can share `plugins.lock` between machines. The build output also goes
to `build.log` in the plugin's state folder. tuios refuses a manifest or a
plugin folder that is a link to a place outside the repository.

tuios writes the state file and `plugins.lock` only after the build works.
Then the daemon restarts the plugin from the new folder. The restart does
not change `config.toml`. tuios keeps the new folder and the one before
it, and the folders that open plugin panes run from. It removes the other
folders of the plugin. When a build fails or you stop it, the plugin runs
from its old folder. When tuios cannot restart the plugin, it keeps the old
folders and tells you to restart the daemon.

### Plugins of the tuios release

Each tuios release carries its own plugins. `tuios plugins install pr-status`
takes the plugin from the release of the tuios that runs, and needs no git and
no build. tuios checks each file against the `checksums.txt` of the release, and
`plugins.lock` pins the version and a hash of the files. On another machine,
`tuios plugins install` gets the same files or nothing. On a release build the
name means the release plugin, also when a folder of that name is in the folder
you run it in; give that folder as `./pr-status`.

The release carries these plugins: `ci`, `ovnfs`, `pr-status`, `sketch` and
`themes`. The `ci` and `sketch` plugins come with their programs from the
release, so they need no Go.

`tuios plugins update` moves these plugins to the release of the tuios that
runs. `tuios update` does that after it installs a new tuios. A failure keeps
the old plugin running. When a package manager updates tuios, run
`tuios plugins update` after it. A tuios that you built yourself has no release,
so install the plugin from its folder:
`tuios plugins install Gaurav-Gosain/tuios/plugins/pr-status`.

### Update

`tuios plugins update` moves each installed plugin to the newest commit of the
ref it follows. Give ids to update only those. tuios shows the new commits, the
build commands and what the plugin runs, and asks. `--yes` skips the question.

tuios asks again, also with `--yes`, in three cases. With no terminal, tuios
refuses these updates.

- What the plugin runs or asks for changes. tuios shows the lines that change.
- The history of the branch was rewritten.
- The tag that the plugin follows points to a different commit, or the tag is
  gone and a branch of that name now gives the commit.

A change to code alone does not ask again with `--yes`. Read the commits.

When the plugin's folder did not change, tuios says "up to date". The update
builds into a new folder, so a failed build changes nothing that runs. The
daemon then restarts the plugin. An open plugin pane keeps its old folder until
you open it again. A plugin that is off stays off.

`--check` shows the same facts and changes nothing. When tuios cannot reach a
source, that plugin stays at its commit, tuios goes on to the next one, and the
command exits 3. A plugin from a folder has no update. A plugin pinned to a
commit stays there. `tuios plugins install` of a plugin that is installed from
the same source and ref tells you to run `update`. To follow another ref, run
`tuios plugins install SOURCE@REF`.

### Uninstall

`tuios plugins uninstall ID` undoes the install.
It disables the plugin, stops its processes and closes its panes. Then it
removes the plugin from `plugins.lock` and from the state file, removes its
approval, and removes `$XDG_DATA_HOME/tuios/plugins/<id>/`. Instead of the
id, you can give the source you installed from, such as
`owner/repo`. tuios keeps the config and state folders of
the plugin. For a plugin installed from a local folder, tuios keeps that
folder. tuios refuses a plugin that it did not install. For a linked
folder or a folder in `[plugins] dirs`, use `tuios plugins unlink ID`. Run
the command from a terminal outside tuios.

`tuios plugins install` with no source installs each plugin in
`plugins.lock` at its pinned commit. Use it on a new machine that has your
config folder. It does not enable a plugin. `[plugins] enabled` does that.
With `--yes`, you trust the person who wrote `plugins.lock`: tuios builds
each plugin without a question. tuios asks again, also with `--yes`, when a
manifest is different from the approved one in `plugins.lock`.
The hash check keeps the question honest about the manifest. It is not a
sandbox: the build and the plugin run with your rights.

The daemon never fetches and never builds. It only reads `plugins.lock` and
the checkouts.

### Approval

A native plugin runs only after you allow it on this machine.
`tuios plugins install` asks you, and records your answer in the state
folder. A native plugin that comes some other way waits for you: from
`plugins.lock` on another machine, from `tuios plugins link`, or from a
plugin folder. `tuios plugins list` shows it as "waiting for approval".
When you attach, tuios asks in a dialog:

- To allow it, type `allow` and press Enter. For a plugin that asks for
  `admin`, type `admin`. No key or click alone allows a plugin.
- **Deny** keeps it off. `tuios plugins list` shows "denied". A click on
  Deny asks for a second click.
- **Not now** closes the dialog. The plugin keeps waiting. Enter and esc
  start on Not now.

The dialog takes no key and no click until you stop typing for half a second.
The answers are dim during that time. What you were typing into a pane answers
nothing.

`tuios plugins approve ID` asks the same question in a terminal, and
`--deny` denies. Before it writes an answer, it asks each tuios daemon
that runs whether the command runs outside its panes and plugins, also
under `--server`. With no daemon to ask, it refuses. `tuios plugins
install` writes the approval the same way, and with no daemon to ask it
leaves the plugin waiting for the dialog. When the manifest changes, tuios asks again. Only you can
answer: a pane or a plugin that answers is refused.

The processes of a native plugin hold the grants you allowed, in every
session:

A plugin with `write` types into a pane whatever that pane holds, your own
shells included, so it can run commands as you. tuios refuses its keys for
a pane that waits on a prompt tuios knows of: an agent's approval that the
harness reports or a screen rule finds. tuios checks again right before the
Enter of `send-text --submit`, `ask-agent` and `run`. tuios does not know a
plain question in a shell, such as `read -p`, `sudo`, `rm -i` or an ssh
host key question, and a plugin with `write` can answer it. A plugin with
`read` can also watch a pane and type in the moment before tuios sees a new
prompt. A plugin never holds `respond`. A plugin cannot queue with
`queue-prompt` or `send-review`. A herdr plugin holds
the default grants of `[agents.permissions]`. A pane that a native plugin
opens holds no more than the plugin.

tuios knows a plugin's process by its process session, which the kernel
records. tuios runs each plugin command under a small tuios process, the
reaper, which leads the session and stays until nothing the command started
is left. A process that the plugin starts is the plugin's too, also after
its parent exits and with its environment changed. A process that starts a
new session leaves the plugin. This check stops mistakes and misled tools.
It does not stop a program that tries to escape. No plugin process can act
as the person.

Each process of a native plugin also gets `TUIOS_PLUGIN_ID` and
`TUIOS_PLUGIN_TOKEN`. On Linux and macOS the daemon reads them from the
environment of each process that connects, on every socket. A process
that left the plugin's session but kept them is still held to the
plugin's grants, and is never you. The tuios command line also sends them
with `pane-grants`, and fails when the daemon does not take them. The
token works for one daemon start. A process that removes the variables
and leaves the session is not held by them. The command line presents the
token only to the plugin's own daemon (`TUIOS_SOCKET`), so a call with
`--server` to another daemon works. A plugin's own panes get no token:
their pane grants hold them.

A connection that the kernel placed in a plugin when it connected stays
that plugin's for as long as it is open. When the plugin stops, it holds
nothing. Stopping a plugin kills every process in its session, also a
child that moved to a process group of its own.

A terminal that a plugin starts, with `tuios attach` in it, runs with the
plugin's variables, so tuios holds it as the plugin. Without `admin` the
attach is refused: the client protocol reaches every pane.

A native plugin holds `admin` only when you approved it on this machine.
`tuios plugins install --grant admin` and `tuios plugins approve --grant
admin` ask each tuios daemon that runs
whether the command runs outside its panes and plugins. It does not start a
daemon to ask. Then it records the approval in the state folder.
`plugins.lock` alone never gives `admin`. A plugin installed from a folder
is checked against its approved manifest too. After you change its
manifest, install it again.

The approval covers the manifest and the files that the plugin's commands
name as arguments, such as `bin/status` or `probe.sh`. When one of them
changes, the plugin loses `admin` at its next start, until you approve it
again. The approval does not cover:

- files that those files load, such as a sourced `lib.sh`, a Python module
  or `node_modules`;
- an argument that is not a plain file name, such as
  `sh -c "./probe.sh --flag"`, `go run .` or `python -m pkg`;
- programs on your `PATH`, config and data files, and files written while
  the plugin runs;
- a command that already runs when one of its files changes.

tuios reads the approval only when you own the file and its folder, and
nobody else can write them.

The approval stops a lock file from another machine, a hand edit, a changed
plugin, and a pane or plugin that runs `tuios plugins install --grant admin`,
also with its pane variables cut or with `--server`. It does not stop a
command run over `ssh`, a process that points `XDG_RUNTIME_DIR` somewhere
else, or a program that writes the approval file itself. It stops a process
that leaves its pane with `setsid` only when the daemon runs as a systemd user
service. See
[A program that was started from a pane](AGENT_STATE.md#a-program-that-was-started-from-a-pane). Any program that runs as you can do the
last, as it can write `config.toml`.
On Windows and the BSDs, the kernel does not tell tuios which process
calls. There tuios does not run the commands of a native plugin yet.

### Where tuios finds plugins

tuios looks in five places, in this order:

1. The folders and manifests that `[plugins] dirs` in `config.toml` names.
   `tuios plugins link DIR` adds one.
2. The tuios plugins folder: `$XDG_CONFIG_HOME/tuios/plugins/<folder>/`.
3. The plugins in `plugins.lock`, which `tuios plugins install` writes.
   `tuios plugins list` shows them as `managed`, with the source and the
   commit.
4. herdr's registry: `$XDG_CONFIG_HOME/herdr/plugins.json`, else
   `~/.config/herdr/plugins.json`.
5. herdr's managed checkouts: `~/.config/herdr/plugins/github/*`.

tuios only reads herdr's files. It does not write to them. When two places
have the same plugin id, the first one wins. `tuios plugins list` shows the
other one with the error `plugin_id_shadowed`.

### Changes asked from a pane

A command such as `tuios plugins install` that runs in a tuios pane asks the person first:

1. The command asks the daemon, and waits.
2. Each attached client of this machine shows a dialog. The dialog shows the plugin, its folder, what it runs, its grants and the pane that asks. When the command names a source, the dialog shows that name and says that tuios did not check it.
3. The person presses Down, then Enter, to say yes. Any other answer is no.
4. The command makes the change, and prints the result.

The Yes is for the plugin as the dialog showed it. When its manifest or a file in its folder changes after the Yes, tuios refuses the change. For a plugin with build commands, a file may appear or change only in `bin/`, or in a path that a build command names after `-o` or `--output`. For a plugin with no build commands, every new or changed file refuses the change. Run the command again, so the person sees the plugin as it is now. A plugin whose build writes other files installs only from a terminal outside tuios.

Only a key that the person presses at the client answers the dialog. Keys that a pane types, `send-keys`, a paste, and a pane's own `answer-ask` do not answer it.

The command makes no change when the person says no, presses Esc, or does not answer in two minutes. It also makes no change when no client is attached. The message then says what to do.

A pane cannot install, update, approve, enable or link a plugin that asks for `admin`. Run that command from a terminal outside tuios. `tuios plugins dev` also runs only outside tuios.

### Nothing runs until you enable it

To find and list a plugin runs none of
its code. A plugin runs only when its id is in `[plugins] enabled`.
`tuios plugins install` adds the id after you say yes. herdr's own `enabled`
flag has no effect in tuios. A plugin that herdr installed stays off.

```bash
tuios plugins list
tuios plugins info example.notes
tuios plugins enable example.notes
tuios plugins disable example.notes
```

Install, enable and disable a plugin from a terminal outside tuios, or from a
pane after the person says yes in the dialog. The daemon refuses
`plugin.enable`, `plugin.disable`, `plugin.link` and `plugin.unlink` from a
pane without that yes, from a process that a plugin started, and from another
machine. A change to `config.toml` that removes a plugin from
`enabled` applies at once. A change that adds a plugin, or a folder to
`dirs`, waits for `tuios config apply` or a daemon restart.
`tuios plugins enable ID` applies only the plugin that it names.

### An enabled plugin runs with your rights

Its startup commands, actions
and event hooks run outside every pane, as your user, as they do in herdr.
Enable only plugins that you trust. A process that a plugin starts cannot
enable a plugin or answer as you, also after its command exits. While the
command runs, its processes hold the default pane grants
(`[agents.permissions]`). A plugin pane is an ordinary pane. It holds the grants that a pane
started by its caller holds. A TML form that a herdr plugin's commands open is the plugin's own: a hook,
another plugin or a pane cannot change or close it.

### What runs in a herdr plugin

A herdr manifest names `[[startup]]`, `[[actions]]`, `[[events]]` and `[[panes]]` tables. A tuios manifest names the same things with `[[process]]`.

| Entry | When it runs |
| --- | --- |
| `[[build]]` | Only when you run `tuios plugins install` or `tuios plugins build ID`. tuios shows each command before it runs it. |
| `[[startup]]` | Once, when the daemon starts, and when you enable the plugin while the daemon runs. Disable the plugin or stop the daemon to stop it. |
| `[[actions]]` | From the command palette, a [command key](KEYBINDINGS.md#command-keys) of type `plugin_action`, `tuios plugins run ID ACTION`, `herdr plugin action invoke` or `plugin.action.invoke`. |
| `[[events]]` | When the herdr event stream sends the event that the entry names. See [Events](AGENT_STATE.md#events). |
| `[[panes]]` | From the command palette, `tuios plugins open ID PANE`, `herdr plugin pane open` or `plugin.pane.open`. |
| `[[link_handlers]]` | Not yet. `tuios plugins info` lists them. |

To bind an action to a key, add a command key of type `plugin_action`. The
`command` is the action id. When an enabled and a disabled plugin have an
action with the same id, the bare id runs the enabled plugin's action. Write
it as `PLUGIN_ID.ACTION_ID` when two enabled plugins have the same id. When no
plugin has the action, tuios starts and shows a config problem. This is herdr's `[[keys.command]]` entry
under a different table name. tuios does not read herdr's config file, so copy
the entry into `config.toml`:

```toml
[[keybindings.command]]
key = "prefix+alt+l"
type = "plugin_action"
command = "example.layout.apply"
description = "Apply layout"
```

A manifest that starts with a UTF-8 byte order mark loads.

A command is an argv array. No shell reads it. A program with a `/` in its
name is found from the plugin folder, as in herdr. A program without one is
found on `PATH`.

A background command runs in the plugin folder, with no terminal and stdin
closed. tuios keeps the first 64 KiB of its stdout and stderr in a log of 200
runs. `tuios plugins log` shows it. A pane reads the log only with
`admin`, because a command can print what the pane may not see. At most 32 commands run at once, and at
most 8 for one plugin. tuios kills an action or event command after 10
minutes. One plugin runs at most 20 event hooks in 10 seconds. tuios drops
and logs the hooks past that limit.

The commands of every plugin get herdr's variables. A tuios plugin uses the `TUIOS_*` names above. The herdr variables are: `HERDR_PLUGIN_ID`, `HERDR_PLUGIN_ROOT`,
`HERDR_PLUGIN_CONFIG_DIR`, `HERDR_PLUGIN_STATE_DIR`,
`HERDR_PLUGIN_CONTEXT_JSON`, `HERDR_SOCKET_PATH`, `HERDR_BIN_PATH` and
`HERDR_ENV`. An action also gets `HERDR_PLUGIN_ACTION_ID`. A hook gets
`HERDR_PLUGIN_EVENT` and `HERDR_PLUGIN_EVENT_JSON`. A pane gets
`HERDR_PLUGIN_ENTRYPOINT_ID`. The herdr link is first on `PATH`, so a plugin
that runs `herdr` reaches tuios. The config folder is
`$XDG_CONFIG_HOME/tuios/plugin-config/<id>` and the state folder is
`$XDG_STATE_HOME/tuios/plugins/<id>`. tuios does not share them with herdr.

### Pane placement

| herdr placement | In tuios |
| --- | --- |
| `popup` | A popup, at the `width` and `height` of the entry |
| `overlay` | A popup, 90% by 90% |
| `split` | A new pane on the workspace of the target pane. A tiling client puts it beside the focused pane. |
| `zoomed` | As `split`, then zoomed |
| `tab` | A new pane on the first empty workspace |

A popup needs an attached client. `popup.close` closes the popup that the
caller runs in, else the popup of the focused session.

`plugin.list` lists every plugin that tuios found. A plugin whose manifest
does not load has a warning that starts with `manifest unavailable:`.
