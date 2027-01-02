# tuios in Rex

[Rex](https://www.superlogical.com/rex) is a terminal multiplexer app. tuios
adds actions to Rex's command palette that work on the tuios session shown in
the focused Rex pane.

## Install

```sh
tuios integration install rex
```

This does four things:

1. It writes `tuios.lua` next to Rex's `init.lua`. Rex finds `init.lua` at
   `REX_CONFIG`, else `$XDG_CONFIG_HOME/rex/init.lua`, else
   `~/.config/rex/init.lua`.
2. It adds one line to `init.lua`:
   `require("tuios").setup{} -- added by tuios integration`. Nothing else in
   the file changes. When `init.lua` already requires tuios on a line of your
   own, that line is kept and no line is added.
3. It runs `rex config check`. When Rex refuses the config, both files are put
   back as they were and the command prints Rex's message.
4. It runs `rex config reload`, then the `tuios_check` action inside Rex, and
   prints which tuios the actions run and whether Start an Agent finds its
   agent.

The first time it rewrites `init.lua`, the file as it was is kept as
`init.lua.tuios.bak`. A `tuios.lua` with changes of your own is left alone;
`--force` replaces it and keeps yours as `tuios.lua.tuios.bak`. An older
`tuios.lua` that tuios wrote is replaced.

```sh
tuios integration install rex --backend   # also turn on backend mode and set the Startup command
tuios integration status rex      # the files, whether Rex loaded them, what tuios_check says
tuios integration uninstall rex   # removes the marked line and tuios.lua, then reloads
```

## Open Inbox in a Rex block

Rex Server 1.1.0-preview.5 supports the tuios Inbox block. After you install the
integration, open the block in a Rex session.

```sh
rex block new dev.tuios.inbox
```

Inbox shows questions from programs that report a blocked status to this Rex
server. You can use it without a tuios session. If a tuios daemon runs, Inbox
also reads its questions, including questions from linked hosts.

| Action | Key | Mouse |
| --- | --- | --- |
| Select a question | Up or Down, or `k` or `j` | Click a row or turn the wheel. |
| Select an answer | Left or Right, or Shift+Tab or Tab | Click an arrow in the footer. |
| Scroll through a long question | Page Up or Page Down | Click PgUp or PgDn. |
| Send a Rex choice | Press the number or Enter. | Click the answer. |
| Enter text or review a tuios answer | Press the number or Enter. | Click the answer. |
| Refresh or reconnect | `r` | Click Refresh. |

Rex sends a numbered choice immediately to the program in the Rex block.
Inbox checks the owner, the terminal text and the question before it sends
the choice. For sign-in and unrecognized questions, open the original block.
When no question waits, Inbox shows what each agent does.

For a tuios question, confirm the answer in the Rex app. Cancel to send
nothing. The local app uses the same daemon permissions as
[Answer an agent](#answer-an-agent). A linked host must also allow replies.
If you start the daemon after you open Inbox, press `r`.

To disable the blocks, set `blocks = false` in `require("tuios").setup{}`.
Reload the Rex config.

## Review a plan in Rex

Open a Markdown file on the Rex server. Give its absolute path in the JSON
object after the block name.

```sh
rex block new dev.tuios.plan '{"file":"/project/plan.md"}'
```

Select a line with Up or Down, the wheel or a click. Use Left or Right
to select a heading. On a wide block, click a heading in the outline.
Press `c` or click Comment. Choose the author and enter the comment.
Press `a` to change the author. Press `n` to go to the next comment.

You can also set the author when you open the plan. Set `agent` to the
Rex block ID. For a tuios pane, set `window` and `session`. Add `host`
for a linked machine. The plan must be in the Git repository for that pane.

Plan sends the line, its text and your comment. A queued note waits for
the tuios agent. Sent means the destination accepted the note. Read means
the recipient returned the receipt in the note. An agent can skip that step.
When the original text disappears, Changed shows the original and current
text. Check the file if a line moved or disappeared.

## Review changes in Rex

```sh
rex block new dev.tuios.changes '{"dir":"/project","agent":"block:ID"}'
rex block new dev.tuios.changes '{"session":"Studio","window":"Routes","host":"pier"}'
```

Use an absolute Git directory on the Rex server or name a tuios pane.
Omit `host` for a local pane. Set `base` to a Git reference to choose a comparison.
For a directory, use `"base":"index"` to see unstaged edits.

Select a line with Up, Down, the wheel or a click. Use Left or Right to change files.
Press `c` to send a note to the author. Press `n` for the next note.
Set `agent` to the Rex block ID or press `a` to choose the author.
A pane receives its own review notes.

Press `s` to stage the selected change. Press `u` to discard it.
Confirm in the Rex app. A local change must match the unstaged lines.
Refresh with `r` after a conflict or to check a linked machine.

## Assign ideas in Rex

```sh
rex block new dev.tuios.ideas '{"file":"/project/ideas.md"}'
```

Use an existing Markdown file with a task such as `- [ ] Check the tide tables`.
Press `i` to add an idea. Press `x` to tick or clear it.
Press Enter to send the ticked ideas. If no idea has a tick, Enter sends the selected idea.
Choose a running agent in the Rex app. The file keeps the ticks.
Rex saves assignments with the block. Each count covers the agent's entire worktree.

## Check usage in Rex

```sh
rex block new dev.tuios.usage
rex block new dev.tuios.usage '{"host":"pier"}'
```

Usage shows the remaining allowance, the reset time and a forecast at the current rate.
It uses the local quota readers or the linked daemon.
Press `r` for a new reading. The block does not refresh on a timer.

## Restore a turn in Rex

```sh
rex block new dev.tuios.turns '{"dir":"/project"}'
rex block new dev.tuios.turns '{"session":"Studio","window":"Routes"}'
```

For a local Git directory, press `w` to save the current files.
Set `agent` to a Rex block ID to keep a separate history for that agent.
Git keeps the trees under `refs/tuios/rex/` until you remove those references.
For a tuios pane, Turns uses the daemon's checkpoints. Add `host` for a linked machine.

Select a turn. Press Enter to list its files.
Press `u` to restore the turn. Check the directory in the confirmation.
A restore saves the current files first. It can remove newer files, including untracked files.
Git keeps the index and branch unchanged. Ignored files stay in place.

## Follow agents in Rex

```sh
rex block new dev.tuios.agents
```

Each card shows the current step, time in that state and available Git counts.
Use the arrows or click a card. Press Enter to send a message.
Use Inbox for questions. Press `r` to refresh.

## Run a TML file in Rex

Give the absolute path of the file on the Rex server.

```sh
rex block new dev.tuios.tml '{"file":"/project/board.tml"}'
```

Use the keys, controls and forms in the app. Save the file to reload it.
Each reload starts the app again. Only state that the app saves persists.
Press Enter to open a closed app again.

The block uses the permissions of `tuios tml run`. The editor can recognize
an unchanged file that you made on this machine. Other apps ask before
they run a program, read a data file or open a link. Check the full request
before you allow it. An edit ends that permission. Commands run on the
Rex server. Use absolute paths for data files.

## The actions

The actions are tuios's own: every row of the tuios command palette that
runs as a key would, read from `tuios actions --json` each time Rex loads its
config. A new tuios action shows in Rex's palette with no change to
`tuios.lua`. Each is named `tuios_` and the tuios action name, and titled
`tuios:` and the palette row, such as `tuios_prefix_inbox`, "tuios: Agents:
What Needs You". `rex actions | grep tuios_` lists them all. Among them:

| Action | Palette title | What it does |
| --- | --- | --- |
| `tuios_goto_picker` | tuios: Go To: An Agent, Session, Workspace or Pane | Opens tuios's go-to picker, with each agent's state |
| `tuios_prefix_inbox` | tuios: Agents: What Needs You | Opens the agents view, as `Ctrl+B i` does |
| `tuios_prefix_mail` | tuios: Agents: Mail for You | Opens the agents view on your mail |
| `tuios_prefix_next_attention` | tuios: Agents: Go to the Oldest Waiting | Moves the focus to the oldest item that needs you |
| `tuios_new_window`, `tuios_layout_bsp`, `tuios_prefix_review`, `tuios_prefix_selection`, `tuios_screenshot`, ... | | The window, layout, review, copy mode and screenshot rows of the tuios palette |
| `tuios_user_NAME` | tuios: your label | Your own `[[actions]]` and `[[keybindings.command]]` entries, `user:NAME` |

Your own actions come from tuios's `config.toml` as Rex's server finds it
(`$XDG_CONFIG_HOME/tuios`, else `~/.config/tuios`). A dash in the name is an
underscore in Rex, since a Rex action name has only lowercase letters, digits
and underscores: `user:open-in-editor` is `tuios_user_open_in_editor`. Two
names that come out the same, such as `a-b` and `a_b`, keep the first, and
`tuios_check` names the other. The palette title is your `label` as you wrote
it. An action offered only on a card, a file or another target that is not a
pane is left out, since Rex runs it on the focused pane. When tuios cannot
read `config.toml`, Rex still gets the built-in actions and `tuios_check`
says why. Run `rex config reload` after you add an action.

These are written in `tuios.lua`:

| Action | Palette title | What it does |
| --- | --- | --- |
| `tuios_start_agent` | tuios: Start an Agent | Asks for the agent, the machine, the folder and the first prompt, then starts the agent in a new tuios pane and focuses it. See "Start an agent" |
| `tuios_switch_session` | tuios: Switch or Attach a Session | Lists the tuios sessions. The tuios client in the focused pane switches to the session you pick. From a pane with no tuios client, a new Rex window attaches it |
| `tuios_open_pane` | tuios: Show a Pane Here | Lists the tuios panes on this machine, and shows the one you pick in a new Rex split, with `tuios pane-view`. Pick "All panes of SESSION" to show each pane of a session. See "Show tuios panes in Rex" |
| `tuios_mirror_session` | tuios: Mirror a Session | Opens a new Rex window with one split for each pane of a tuios session, each shown with `tuios pane-view` |
| `tuios_answer` | tuios: Answer an Agent | Lists the agents that wait on an approval or a question, shows the answers of the one you pick, and sends the answer you pick. See "Answer an agent" |
| `tuios_inbox` | tuios: Inbox | Lists the tuios Inbox. Answers an agent or a question, opens mail, or shows the pane. No tuios client needs to be open. See "The Inbox in Rex" |
| `tuios_next` | tuios: Go to the Agent That Needs You | Shows the agent that has waited longest for you: Rex focuses its block, or opens it in a new split |
| `tuios_mail` | tuios: Mail for You | Lists the mail that agents sent you. Pick a message to reply to it |
| `tuios_task` | tuios: Task Cards | Lists the task cards of the session. Marks a card done, lets it go, moves it to a stage, or gives it to an agent |
| `tuios_checkpoint` | tuios: Restore a Checkpoint | Lists the turns of an agent, and puts the files back as they were at the end of the turn you pick |
| `tuios_review` | tuios: Review an Agent's Changes | Shows what an agent changed in a floating layer, leaves a note on a line, or sends the notes to the agent |
| `tuios_rail` | tuios: Agents and Panes | Lists the agents and the panes of this machine. Rex focuses the block that shows the one you pick, or shows it in a new split. See "See every agent and pane" |
| `tuios_rail_view` | tuios: Show the Rail | Shows the tuios rail in a narrow split on the left. A click on a row shows that pane in Rex. See "See every agent and pane" |
| `tuios_paste_buffer` | tuios: Paste a Buffer | Lists the tuios paste buffers, and pastes the one you pick into the focused block. See "Paste buffers" |
| `tuios_theme` | tuios: Use a tuios Theme in Rex | Imports a tuios theme into Rex, and gives its colours to each block that shows a tuios pane. See "Theme" |
| `tuios_key` | tuios: Run a Key Action | Runs one tuios key action for the focused block. The keys of the tuios mode run it. See "The whole prefix map" |
| `tuios_check` | tuios: Check the Rex Integration | Says which tuios the actions run, its version, the focused pane's session, whether the default agent is found, and whether Rex has the actions this tuios lists. With `fix=true` in backend mode, it also sets the Startup command of the Rex app |

### Start an agent

`tuios_start_agent` asks each question in Rex's palette:

1. The agent. The list holds the harnesses tuios knows, with the default
   (`harness` in `setup`) first. Type a command to start another program.
2. The machine, only when tuios's `[hosts]` table has a machine.
3. The folder. The list holds the folders of the session's panes, with the
   focused pane's folder first. Type a path to start somewhere else. On
   another machine you type the folder, and an empty field means the home
   folder.
4. The first prompt. An empty field starts the agent with no prompt.

The action takes `harness`, `name`, `prompt`, `folder` and `machine` as
arguments, and asks only what they leave out. An empty value counts as
given, so `prompt=` starts with no prompt. The harnesses tuios knows are the
choices `rex actions --json` shows for `harness`. Rex does not hold a value
to that list, so any program start-agent can run works too.

```sh
rex do tuios_start_agent harness=codex name=review prompt='Review the diff.' folder=~/src/app
```

When no Rex app can show a question (`no_client` or `unsupported`), a run
with no argument opens tuios's New agent sheet in the focused pane. A run
with arguments starts the agent with the defaults for the rest: the default
harness, this machine, the focused pane's folder and no prompt. When you
close a question, nothing starts. `timeout`, `busy` and `failed` stop the
action with a message, as for "Answer an agent".

### Switch or attach a session

`tuios_switch_session` lists the tuios sessions on this machine. Each row
shows the number of panes and whether a client is attached. The session the
focused pane shows says "shown here". Type a new name to create a session.

- When the focused Rex pane shows a tuios client, that client switches to
  the session, as the go-to picker does (`tuios switch-session`).
- Otherwise, a new Rex window runs `tuios attach` for the session.

`session` skips the question, and `create=true` creates a missing session:

```sh
rex do tuios_switch_session session=api
```

The go-to picker (`tuios_goto_picker`) is tuios's own, drawn in the focused
pane. It also lists the agents, the workspaces and the panes.


### Show tuios panes in Rex

`tuios_open_pane` lists the tuios panes on this machine. The pane you pick
shows in a new Rex split beside the focused block. The split runs
`tuios pane-view`, so the pane gets Rex's scrollback and selection, and its
agent state shows in Rex. A TML pane, such as `tuios tml show --pane` opens,
shows its surface, and takes your keys and clicks. Close the split, and the
pane keeps running in tuios.

The list also has one row "All panes of SESSION" for each session. Pick it
to show each pane of that session, as `tuios_mirror_session` does.

`tuios_mirror_session` opens a new Rex window with one split for each pane
of a tuios session, up to 8. It takes the session of the focused pane. When
the focused pane shows no tuios session, Rex asks which one.

```sh
rex do tuios_open_pane session=work window=build
rex do tuios_mirror_session session=work
```

### The Inbox in Rex

`tuios_inbox` lists the tuios Inbox of every session on this machine and on
each linked host, in the order `tuios list-attention` gives. Each row shows
the pane's name, the question or the first line, the kind, the session and how
long it has waited. Rex shows the list in every connected Rex app, also the
iPhone app, and the first answer wins. No tuios client needs to be open.

What a pick does depends on the item:

| Item | What Rex shows next |
| --- | --- |
| An approval, a plan or a question of an agent | The answers of the prompt, as `tuios_answer` shows them |
| A question from `tuios ask-human` | Its answers, then "Show the pane" and "Close this item" |
| Mail | Each message, newest first. Pick a message to reply to it. "Mark as read" closes the item |
| A finished turn, an error, a conversation to resume | "Show the pane" and "Close this item" |

"Show the pane" focuses the Rex block that shows the pane. When no block shows
it, a new split shows it with `tuios pane-view`. Reading mail in Rex does not
mark it read. The mail stays in the Inbox until you reply or pick "Mark as
read".

`tuios_mail` is `tuios_inbox` with only the mail. A reply goes to the agent
that sent the message, from `human`, in the same thread.

`tuios_next` shows the agent that has waited longest for you: an approval, a
plan, a question or an error. It asks nothing. When nothing waits, it says so
and opens nothing.

An answer, a reply and "Close this item" act for you, so tuios takes them from
Rex only with `respond_from_shell = true` under `[daemon]`. See "Answer an
agent". Without it, the action says what to add and changes nothing. The
answer to a question goes with the question's request id. When the question
was answered or closed in between, tuios refuses the answer.

With arguments, the actions ask nothing:

```sh
rex do tuios_inbox id=12 answer=yes       # answer question 12 with yes
rex do tuios_inbox id=14 do=dismiss       # close item 14
rex do tuios_mail id=9 reply_to=31 text='yes, merge it'
rex do tuios_next
```

`tuios list-attention --json` prints the item ids.

### Task cards, checkpoints and review

`tuios_task` lists the task cards of the session in the focused pane. Pick a
card, then what to do: mark it done, let it go, move it to a stage, give it to
an agent, or show the pane that holds it.

`tuios_checkpoint` lists the agents on this machine, then the checkpoints of
the one you pick, newest first. Rex asks once more before tuios changes the
files. A restore keeps a safety checkpoint of the files as they were.

`tuios_review` lists the agents, then offers three things. "Read the changes"
opens what the agent changed in a floating layer over the window, in `less`.
Press `q` to close it. "Leave a note on a line" asks for `FILE:LINE` and the
note. "Send the notes to the agent" sends the unsent notes, which the agent
reads when its turn ends.

```sh
rex do tuios_task id=t1 do=stage stage=review
rex do tuios_checkpoint session=work window=build n=3
rex do tuios_review session=work window=build do=note note='retry.go:12 make it a setting'
```

### Answer an agent

`tuios_answer` answers an agent that waits on an approval or a question:

1. It lists the agents that wait, oldest first, from `tuios list-attention`.
   Each row shows the pane's name, the question, the session and how long
   the agent has waited. Pick one.
2. It reads the prompt with `tuios peek-prompt` and shows the answers the
   prompt takes. An approval shows Allow, Allow always and Deny. A question
   shows its numbered options. Type an answer opens a text field when the
   prompt takes text.
3. It sends the answer you pick with `tuios respond`, with the id of the
   prompt it showed you. When the prompt changed in between, tuios refuses
   the answer and presses nothing.

It sends only the answer you pick. It works from any Rex pane, also a pane
that does not show tuios. Rex shows each question in every connected Rex
app, and the first answer wins.

tuios takes an answer from Rex only when you allow it. Add this to tuios's
`config.toml`, then restart the tuios daemon, which reads it when it starts:

```toml
[daemon]
respond_from_shell = true
```

This lets each program that runs outside a tuios pane answer for you, Rex's
server too. It answers the prompt of an agent, answers a `tuios ask-human`
question and closes an Inbox item. A password prompt, a live upgrade and a
plugin change still need a tuios client. A program in a tuios pane is refused
either way. Without the
setting, the action says what to add and sends nothing. An approval that
matches a rule of `[agents.approvals.risk]` is refused too. Answer it in the
tuios agents view.

When nobody answers a question, the action stops and sends nothing:

| Reason | What the action says |
| --- | --- |
| `cancelled` | Nothing. You closed the question. |
| `timeout` | Nobody answered the question in time. |
| `no_client` | No Rex app is connected to show the question. |
| `unsupported` | No connected Rex app can show a question. Update the Rex app. |
| `busy` | Each Rex app already shows another question. Answer that one, then run this again. |
| `failed` | Rex could not show the question, and Rex's reason. |

Each message ends with the reason in brackets, such as `(no_client)`, for a
script.

With arguments, the action asks only what they leave out. `window` (with
`session`, or as `HOST:SESSION:WINDOW`) skips the list of agents.
`answer` skips both questions, and needs `window` and the `prompt_id` that
`tuios peek-prompt --json` prints. `choose` takes the option number in
`value`, and `text` takes the text in `value`.

```sh
tuios peek-prompt -w review --json     # prints the prompt_id
rex do tuios_answer window=review answer=approve prompt_id=75f8b9fadb5b5dfc
```

### See every agent and pane

`tuios_rail` lists the agents and the panes of this machine, with the
state of each one. The agents that wait come first. Pick one. When a Rex
block shows the pane, Rex focuses that block. Otherwise, the pane shows in
a new split beside the focused block.

```sh
rex do tuios_rail
rex do tuios_rail session=work window=build
```

`tuios_rail_view` keeps the tuios rail open in a narrow split on the left
of the window. The split runs `tuios rail-view`. It is the rail of the
tuios client. It reads the same config: the sections and their order, the
width, the keys and the theme. It shows the sessions with their hosts, the
terminals, the agents and the files. The rail selects the session `rex`
when it exists, and the terminals section lists the panes of the selected
session. The files section lists the folder of the focused Rex block.

| Row | Click or `Enter` |
| --- | --- |
| A pane or an agent | When a Rex block shows the pane, Rex focuses that block. Otherwise, the pane shows in a new split beside the other blocks. |
| A session | When Rex blocks show all its panes, Rex focuses the first one. Otherwise, its panes open in a new tab, in the tuios layout. |
| A session of a host | Rex focuses the block that shows it, or opens a new split that shows it over the host link. |
| A file | Opens the file in your editor in a new split. The editor is `editor` under `[appearance.sidebar]`, else `$EDITOR`. |
| A folder | Lists that folder in the files section. |
| The `+` of the terminals section | Makes a new pane in the selected session and shows it in a new split. |
| The `+` of a host | Makes a new tuios session on that host and shows it. |
| The `+` of the sessions section | Makes a new tuios session and shows it. |
| A filter, a sort or a fold | Changes the section, as in the tuios rail. |

The keys of the tuios rail work in the rail-view. Reply to an agent opens
the tuios answer prompt. The mail key opens the mail of the session in a
Rex block. `q` closes the rail-view. Turn the mouse wheel over a section to
scroll it. When the window already has the rail, `tuios_rail_view` focuses
it.

```sh
rex do tuios_rail_view
rex do tuios_rail_view ratio=0.25
```

`ratio` is the part of the window width that the rail gets. With no
`ratio`, the rail gets the width of the tuios rail in your config.

With Autobalance splits on (Settings > Interface > Splits & Focus), Rex for
Mac makes the panes of a tab the same width when a pane opens. After each
split that a tuios action opens, the action puts the rail back at its width.
The action then takes about one second longer. A split that you open with a
key of Rex itself can still make the rail wider. Drag the border back.

### When tuios is updated

`tuios.lua` reads the list at each config load, so `rex config reload` picks
up the actions of a new tuios. `tuios integration install rex` reloads too.
`tuios integration status rex` says when the list Rex loaded is not the one
the tuios on disk gives, and to reload.

When tuios cannot give the list (none is found, or one older than this
`tuios.lua`), Rex still loads the config, with the go-to, agents view, mail,
oldest waiting, Start an Agent, Switch or Attach a Session, Answer an Agent
and check actions. `tuios_check` says why.

### Keys

Keys are off until you name them. `keys = "suggested"` binds one key,
`ctrl+cmd+t`, that enters the `tuios` key mode. In the mode, one letter
runs a tuios action:

| Key | Action |
| --- | --- |
| `ctrl+cmd+t`, then `a` | `tuios_inbox`: the Inbox, with no tuios client |
| `ctrl+cmd+t`, then `j` | `tuios_next`: go to the agent that has waited longest |
| `ctrl+cmd+t`, then `r` | `tuios_answer`: answer an agent |
| `ctrl+cmd+t`, then `g` | `tuios_goto_picker`: go to an agent, session, workspace or pane |
| `ctrl+cmd+t`, then `s` | `tuios_switch_session`: switch or attach a session |
| `ctrl+cmd+t`, then `m` | `tuios_mail`: your mail, with no tuios client |
| `ctrl+cmd+t`, then `n` | `tuios_start_agent`: start an agent |

The mode ends after one of these keys. `Escape` also ends it. In the mode,
a key that is not in the table does nothing, so you cannot type into the
terminal by mistake. Outside the mode, the letters do what they did before.

`ctrl+cmd+t` holds `cmd`, which a Mac never sends to a program in a
terminal, so no key of tuios's (such as `ctrl+b`) or of your shell's is
taken. It is not a default key of Rex for Mac (its Mac Actions page) or a
macOS `ctrl+cmd` shortcut. A key you bound in Rex's settings, or with
`rex.bind` above the require line, is replaced by the newest binding, so
put your own `rex.bind` lines after it. `rex keymap` lists the mode and
its keys.

```lua
require("tuios").setup{
  bin = "tuios",          -- the tuios program; see "Finding tuios"
  harness = "claude",     -- the agent tuios_start_agent starts when no harness is given
  keys = "suggested",
}

-- The set with changes: another key to enter the mode, false to leave a
-- key out, tuios/KEY for a key in the mode, and a key outside the mode.
require("tuios").setup{
  keys = {
    suggested = true,
    mode = "cmd+shift+t",
    tuios_mail = false,
    tuios_new_window = "tuios/w",
    tuios_prefix_inbox = "cmd+shift+a",
  },
}

-- Only keys of your own, with no mode.
require("tuios").setup{
  keys = { tuios_prefix_inbox = "cmd+shift+a", tuios_prefix_next_attention = "cmd+shift+j" },
}
```

`mode = false` binds the keys in the mode and no key to enter it. Bind
`client.mode.enter` with `{ name = "tuios", once = true }` yourself then.

### The whole prefix map

`keys = "prefix"` puts every key of the tuios prefix map in the `tuios` mode.
Press `ctrl+cmd+t`, then the key that you press after `ctrl+b` in tuios.

```lua
require("tuios").setup{ keys = "prefix" }

-- The prefix map, and the suggested keys where the prefix map does not use the letter.
require("tuios").setup{ keys = { prefix = true, suggested = true } }
```

| In tuios | In Rex |
| --- | --- |
| `ctrl+b c` | `ctrl+cmd+t`, then `c` |
| `ctrl+b P` | `ctrl+cmd+t`, then `shift+p` |
| `ctrl+b #` | `ctrl+cmd+t`, then `shift+3` |
| `ctrl+b t x` | `ctrl+cmd+t`, then `t`, then `x` |

- The keys come from `tuios keybinds list --json` each time Rex loads its
  config. A key that you change in tuios's config.toml changes in Rex after
  `rex config reload`.
- Rex names a key by the key on a US keyboard and its modifiers. `#` is
  `shift+3`, and an upper-case letter is `shift` and the letter.
- A key of a sub-map, such as `t x`, is a Rex key sequence. The first key
  starts the sequence. `Escape` cancels it.
- Each key runs `tuios_key` with the tuios action name. The tuios client in
  the focused block runs the action, as its key does.
- A suggested key on a letter that the prefix map uses is left out, and
  `tuios_check` names it in `key_clash`. A key that you name yourself in
  `keys` replaces the prefix key.
- `tuios_check` gives the number of prefix keys in `prefix_keys`. When Rex
  refuses a key, or tuios cannot list its keys, `prefix_note` says why.

#### Keys in a block that shows a tuios pane

A block that runs `tuios pane-view`, such as a backend block, has no tuios
client. For these keys, Rex does the work itself:

| tuios action | Default key | What Rex does |
| --- | --- | --- |
| `split_vertical`, `split_horizontal` | `\|`, `-` | Opens a split to the right or down, with a new tuios pane in the session of the block |
| `new_window` | `c` | Opens a split along the longer side, with a new tuios pane |
| `close_window` | `x` | Closes the block (`pane.close`) |
| `prefix_fullscreen` | `z` | Zooms the block (`pane.zoom`) |
| `prefix_selection`, `prefix_scrollback` | `[`, `s` | Starts Rex's copy mode on the pane's history (`pane.copy_mode.enter`) |
| `paste_buffer` | `]` | Pastes the newest tuios paste buffer that tuios named, as `tuios paste-buffer` does |
| `choose_buffer` | `#` | Asks which tuios paste buffer to paste |
| `focus_up`, `focus_down`, `terminal_focus_left`, `terminal_focus_right` | arrows | Moves the focus to the next block in that direction |
| `prefix_next_window`, `prefix_prev_window` | `n`, `p` | Moves the focus to the next or the previous block |
| `swap_up`, `swap_down`, `swap_left`, `swap_right` | `t` then `K`, `J`, `H`, `L` | Moves the block in that direction |
| `equalize_splits` | `=` | Makes the splits the same size (`pane.balance`) |
| `prefix_rename_window`, `window_prefix_rename` | `r` | Renames the block (`pane.rename`) |
| `window_prefix_float` | `t` then `f` | Makes the block float (`pane.float`) |
| `prefix_detach` | `d` | Closes the block, and the pane keeps running, as `tuios_detach_block` does |

The palette rows of these actions do the same, such as
"tuios: Toggle Fullscreen" in a backend block. Any other key action in such
a block needs a tuios client that shows the session.

### Paste buffers

`tuios_paste_buffer` lists the tuios paste buffers, newest first, with the
start of the text of each. Pick one, and it goes into the focused block:

- A block that shows a tuios pane gets it through `tuios paste-buffer`.
  The pane's bracketed paste mode applies.
- A block with a tuios client gets it in the focused pane of that client.
- Any other Rex block gets the text as a Rex paste.

```sh
rex do tuios_paste_buffer
rex do tuios_paste_buffer buffer=deploy
```

A copy in tuios, a yank in tuios copy mode and `tuios set-buffer` add a
buffer. A copy in Rex does not add a tuios buffer.

## Theme

`tuios_theme` gives Rex the colours of a tuios theme:

1. It writes the theme as a Ghostty theme file, `rex-themes/tuios-THEME`,
   in the folder of tuios's config.toml (`tuios config path`).
2. It sets the colours of each Rex block that shows a tuios pane.
3. It asks the Rex app to import the file and use it (`client.theme.import`).
   Rex then shows the theme in Settings > Themes.

With no argument, it uses the theme that config.toml sets. `theme` names
another one:

```sh
rex do tuios_theme
rex do tuios_theme theme=dracula
```

The import needs a Rex app on the machine of the Rex server, such as Rex for
Mac. A `rex do` from a shell needs `-C` with the app's client, and Remote
Control on in the app. With no app, the action still writes the file and sets
the colours of the blocks. The result then has `imported` false and
`import_note` says what to do. Import the file yourself in
Settings > Themes > Import Theme.

The colours of a block stay until Rex restarts the block. Run `tuios_theme`
again after a new block opens or after you change the tuios theme.

With the bridge on (`[rex] bridge = true`), you do not need to run it. The
bridge reads the theme from config.toml:

- It sets the colours of each block that shows a tuios pane, also of a
  block that opens later.
- It asks each Rex app to import the theme, once for each theme. A bridge
  that connects again does not import the same theme again.
- An app with Remote Control off refuses the import. The daemon log then
  says so, and the bridge asks again when it connects the next time.
- When you change the theme in config.toml, the bridge does all of this
  again for the new theme.

Rex applies block colours at once only to a block that no app owns. A block
that an app shows follows the colours of that app, so the import is what
changes it.

The bridge shows in Rex's client list as `tuios bridge`.

`tuios theme export --format ghostty` prints the same file, for Rex or for
Ghostty:

```sh
tuios theme export --format ghostty > ~/.config/ghostty/themes/tuios
```

The names of the earlier `tuios.lua`, `tuios_agents`, `tuios_mail` and
`tuios_next_waiting`, still bind the same actions. A key for an action Rex
does not have is left unbound, and `tuios_check` names it, so a key for an
action a later tuios drops never stops Rex loading the rest of `init.lua`.

## tuios as the backend of Rex

In backend mode, Rex is the screen and tuios keeps the programs. Each new
Rex split or tab is a pane of a tuios session. Rex shows the pane with
`tuios pane-view`. The pane keeps running when Rex stops or crashes. When
Rex starts again, each block shows the same pane again, with its history.

Backend mode is off by default. Turn it on in `init.lua`:

```lua
require("tuios").setup{ backend = true }

-- Another tuios session for the panes, and no keys.
require("tuios").setup{ backend = { session = "work", keys = false } }
```

The panes go in the tuios session `rex`, unless `session` names another.
tuios makes the session when it does not exist.

### Keys in backend mode

Backend mode takes the keys of Rex for Mac that open a split or a tab. A
split or a tab that you open the usual way is then a tuios pane.

| Key | Action |
| --- | --- |
| `cmd+d` | `tuios_split` to the right |
| `shift+cmd+d` | `tuios_split` down |
| `shift+cmd+right`, `left`, `down`, `up` | `tuios_split` in that direction |
| `cmd+enter` | `tuios_split` along the longer side of the block |
| `cmd+t` | `tuios_new_tab` |

`keys = false` leaves the keys of Rex as they are. The actions still work
from the palette and from `rex do`.

### Actions in backend mode

| Action | What it does |
| --- | --- |
| `tuios_split` | Opens a new split beside the focused block, with a new tuios pane. The pane starts in the folder of the focused block. When the shell in the block reports a folder on another machine, such as over ssh, the pane starts in the folder of the program in the block. |
| `tuios_new_tab` | Opens a new Rex tab with a new tuios pane. |
| `tuios_detach_block` | Closes the focused block. The pane keeps running. |
| `tuios_reopen` | Shows a pane of the backend session in a new split. Use it for a pane that no block shows. |
| `tuios_sync` | Shows each pane of the backend session that no block shows. Each tuios workspace opens in a new Rex tab, with the splits in the tuios layout. It then asks what to do with the blocks whose pane ended: close them or keep them. |

```sh
rex do tuios_split direction=down
rex do tuios_split folder="$HOME/src/app"
rex do tuios_reopen
rex do tuios_sync
rex do tuios_sync close=true
```

`close=true` closes the blocks whose pane ended, and does not ask.

### When a pane ends

| You do this | The pane |
| --- | --- |
| Close the block or the tab | Ends at once. Undo Close in Rex does not bring it back. |
| Run `tuios_detach_block` | Keeps running. `tuios_reopen` shows it again. |
| Stop Rex, or Rex crashes | Keeps running. Rex shows it again when it starts. |
| Exit the shell in the pane, such as with Ctrl+D | Ends. The block closes, also a block that Rex brought back after a restart. |

tuios knows a close from a crash. A block that is gone while the Rex server
still answers is a close. When the server does not answer, tuios keeps the
pane.

Rex keeps a block that you close for about one minute, so that Undo Close
can bring it back. tuios ends the pane at once all the same. To keep a
pane, run `tuios_detach_block` before you close its block. While a block
shows a pane, tuios runs one `rex events` process for each Rex server, and
it sees each close from there.

### History

When a block shows a pane, the block gets the history of the pane, up to
10000 lines. `tuios pane-view --history N` sets another limit. Each line
shows one time, also after a Rex restart: Rex starts each block again with
an empty screen, and tuios writes the history into it.

### New blocks that Rex opens itself

The keys and actions cover the splits and tabs that you open. Rex opens a
block of its own too, such as the first block of a new window. The Startup
command of Rex for Mac makes each of these a tuios pane.

`tuios integration install rex --backend` sets it for you:

1. It writes `backend = true` into the marked `setup{}` line of
   `init.lua`. A `require` line of your own is left alone, and the
   command tells you to add `backend = true` yourself.
2. It runs `tuios_check fix=true` in the Rex app. The check sets Startup
   command to the full path of tuios, such as
   `/opt/homebrew/bin/tuios pane-view --new`. A backend session other than
   `rex` adds `-s NAME`.

The Rex app must be open for step 2. When it is not open, the command
prints the Startup command to set. Run `tuios_check fix=true` from the Rex
palette later, or set it by hand:

1. Open Settings, then Terminal, then Shell.
2. Set Startup command to the command that `tuios_check` gives in
   `startup_command`.
3. Open a new Rex window. `tuios list-windows -s rex` shows a new pane.

`tuios_check` always gives `startup_command` in backend mode.
`startup_set` says whether the check set it, and `startup_note` says why
not.

### Test it on a Mac

1. Install the integration: `tuios integration install rex`.
2. Add `backend = true` to the `setup{}` line in `init.lua`, then run
   `rex config reload`.
3. Press `cmd+d`. A new split opens. `tuios list-windows -s rex` shows its
   pane.
4. In the split, run `seq 1 3000`.
5. Quit the Rex app, then run `rex server stop`. `tuios list-windows -s rex`
   still shows the pane.
6. Open Rex again. The split shows the same pane. Scroll up: each number
   from 1 to 3000 shows one time.
7. Run `kill -9` on the Rex server process, then open Rex again. The split
   shows the same pane again.
8. Run `tuios set-agent-state needs_input -s rex -w PANE -m "Run make?"`
   with the pane id. The tuios inbox lists the question, and Rex shows the
   state on the block.
9. Run `tuios_detach_block` from the palette. The split closes, and the
   pane is still in `tuios list-windows -s rex`. Run `tuios_reopen` and
   pick it.
10. Close the split with its close button. Within two seconds, the pane is
    gone from `tuios list-windows -s rex`.
11. Press `cmd+d`, then press `cmd+w` in the new split. Within two
    seconds, the pane is gone from `tuios list-windows -s rex`.
12. Run `tuios integration install rex --backend` with the Rex app open.
    It prints the Startup command it set. Settings, Terminal, Shell shows
    the same command. Open a new Rex window. Rex starts this
    block through `/usr/bin/login`. Run `tuios_detach_block` in it. The
    block closes, and the pane is still in `tuios list-windows -s rex`.
13. Open one more Rex window, and close it. Within two seconds, its pane is
    gone from `tuios list-windows -s rex`.

## Keep Rex and tuios in step

The Rex bridge keeps each Rex block that shows a tuios pane in step with
that pane. The tuios daemon does the work. It holds one connection to the
Rex server, and needs no tuios client and no Rex action.

The bridge is off by default. Turn it on in tuios's config.toml:

```toml
[rex]
bridge = true
# The Rex server. Empty or "local" is the server of this machine.
server = ""
```

The daemon reads the change at once. A daemon restart keeps the setting.

| In Rex | In tuios |
| --- | --- |
| You focus a block that shows a tuios pane. | That pane gets the focus in its session. |
| You zoom such a block, or end its zoom. | The pane zooms, or its zoom ends. |
| | You focus a pane. The block that shows it gets the focus. |
| | You zoom a pane, or end its zoom. The block does the same. |
| The block label shows the pane name. | You rename the pane. |
| The label adds "needs you", "error" or "done". | The agent in the pane waits for you, stops on an error, or finishes a turn that you did not see. |
| The tab label shows the workspace name. | You rename the workspace. |
| You rename the tab. | The workspace gets the new name. |
| | You switch the workspace. Rex shows the tab of the pane that gets the focus. |
| You swap two blocks. | The two panes swap. |
| | You swap two panes. The two blocks swap. |
| You float a block. | The pane floats at the same place. |
| You minimize the floating layer of a block, or show it again. | The pane is minimized, or comes back. |
| You move a floating block back into the tab. | The pane goes back into the tiling. |
| | You float a pane. Its block moves to a floating layer at the same place. |
| | You minimize a pane. Its block moves to a minimized floating layer. |
| | You restore the pane, or put a floating pane back into the tiling. The block goes back beside the block it was beside. |

The bridge changes only the blocks that run `tuios pane-view`. It never
opens or closes a pane, and it opens and closes a block only for a popup. It
moves a block only to copy a swap, a float or a minimize from the other side.

A tab follows a workspace only when each of its tuios blocks shows a pane
of the same tuios session and workspace.

Rex minimizes only floating layers. So a minimized pane is a block in a
minimized floating layer. The bridge does not minimize the last block that a
tab shows, because Rex refuses that. A tab with a plain Rex shell and
no tuios block keeps its label. The swap follows only when two blocks of
one session change places, and each block shows a different pane of one
tuios session.

The bridge does not copy the tuios session name to the Rex session. One Rex
session can show panes of more than one tuios session. When you turn the bridge off,
each block gets back the label it had before.

When the Rex server stops, the bridge tries again, first after 1 second and
then after up to 30 seconds. When the server starts again, the bridge
connects and reads the blocks again. A live upgrade of the daemon
(`tuios daemon upgrade`) keeps the bridge too.

The bridge reads the Rex API revision when it connects, and the daemon log
shows it. Some parts of the bridge need revision 26 or newer. With an older
Rex server, they stay off and the rest of the bridge works as before.

Checked in a real Rex server (`e2e/tui/rex_bridge_test.go`): with the
bridge off, a focus move on one side and an agent question change nothing
on the other side. With it on, the labels, the focus and the zoom follow in
both directions, also after `rex server stop` and start and after a live
daemon upgrade. A plain Rex shell keeps its label.
`e2e/tui/rex_bridge_tabs_test.go` checks the tab names, the workspace
switch and the swap in both directions. It also checks that a swap does not
swap back. `e2e/tui/rex_bridge_layers_test.go` checks the float, the
minimize and the return to the tiling in both directions, and that a block
goes back to its old place. `e2e/tui/rex_bridge_popups_test.go` checks
that a popup is refused with the bridge off, and with it on opens in a
floating layer that takes typing, returns `--wait` and closes with the
popup, for `tuios popup` and `tuios tml show`. What the Mac app draws
for the labels was not checked there, since that server has no app.

### Popups

With no tuios client attached to a session, `tuios popup` and
`tuios tml show --popup` refuse, because nothing draws the popup. With the bridge on,
a Rex block that shows a pane of the session is enough. The bridge then
opens the popup in a floating Rex layer, centred in the Rex tab of the block
that shows the pane focused before the popup, or else of any block that
shows the session. The layer has the size the popup asks for, as a part of
the session's size, and one block that runs `tuios pane-view` on the popup,
labelled with the popup's name. It takes the focus.

What you type in the block reaches the popup's command, and a TML popup
draws its document there. When the popup closes, because its command ended
or the surface closed, the bridge closes the block. When you close the
block in Rex, the bridge closes the popup. `--wait` and `--capture-stdout`
work as with a client. A scratch popup, and any popup in a session that a
client shows, stay as they were. This needs a Rex server with
`session.new_layer` and API revision 26 or newer.

## Hosts, fans, layouts and a corner view

These actions open tuios work in Rex tabs, splits and floating views. They
need no tuios client.

`tuios_host_open` opens a session of a host in `tuios hosts`. Rex asks for
the host and the session. Each workspace of the session gets its own Rex
tab, with the label `HOST:SESSION`. Each pane of the workspace gets a block
where the workspace has it. The block runs `tuios pane-view -s HOST:SESSION`
through the link of this machine's daemon. When the link to the host is not
up, the action says so and opens nothing.

`tuios_fan` runs `tuios fan` in the folder of the focused block. Rex asks
for the prompt and the number of agents. Rex then opens one tab, with the
fan's branch stem as its label, and one block for each agent. Each block has
the agent's branch as its label. The agent comes from `agent=`, else from
the `harness` option of `setup`. A Rex action stops after 30 seconds, so a
fan with a slow worktree setup hook can fail here. Run `tuios fan` in a
shell for that repository.

`tuios_layout_load` opens a saved tuios layout (`tuios layout save`) in a
new tab. Each pane of the layout that is not minimized gets a new tuios pane,
in its folder and with its name, in the place the layout gives it. The new
panes are in the session `rex`, or the backend session, or `session=`.
Close a block to end its pane, as with `tuios_split`.

`tuios_pip` shows a tuios pane in a small floating view in a corner of the
tab. Rex asks for the pane. The view does not take the focus. A second pane
replaces the view. `off=true` closes the view, and the pane keeps running.
`corner=` takes `bottom-right` (the default), `bottom-left`, `top-right`
or `top-left`.

```sh
rex do tuios_host_open session=build:api
rex do tuios_fan count=3 prompt="Add a retry with backoff." agent=claude
rex do tuios_layout_load layout=three-up
rex do tuios_pip session=work window=agent corner=top-right
rex do tuios_pip off=true
```

### Copy files

`tuios_cp` copies a file or a folder with `tuios cp`, to or from a host in
`tuios hosts`. Rex asks for the source and the destination. The copy runs in
a new split under the focused block, and the split stays open when the copy
ends. `rate=` limits the copy to that many bytes a second, such as `5M`.

`tuios cp` and `tuios transfers` in a Rex block report the copy as one
status record with the id `tuios-cp`. The record is working with the share
of bytes done, then done or error. Rex shows it as a progress pie on the tab,
in its Activity view and in Go to Anything.

```sh
rex do tuios_cp src=./dist dst=build: rate=5M
```

An agent in a Rex block reads `tuios --skill rex` for the actions it can run.

### Test it on a Mac

1. Run `tuios integration install rex`, then reload the Rex config.
2. Add a host with `tuios hosts add`, and start a session on it.
3. In the Rex palette, run tuios: Open a Session on a Host. Pick the host
   and the session. Check that one tab opens for each workspace, with the
   label HOST:SESSION, and that each block shows its pane.
4. Stop the link (for example, turn off the network of the host). Run the
   action again. Check that it says the link is not up, and opens no tab.
5. Focus a block in a git repository. Run tuios: Fan Out a Prompt with 3
   agents. Check that one tab opens with 3 blocks, each with a branch label.
6. Save a layout in tuios with `tuios layout save two`. Run tuios: Open a
   Layout in a New Tab. Check the block labels and the folder of each pane.
7. Run tuios: Watch a Pane in a Corner and pick a pane. Check that a small
   view opens in the bottom-right corner and the focus stays where it was.
   Run it again with another pane, and check that one view stays.
8. Run tuios: Copy Files. Copy a large file to a host with rate 1M. Check
   that the tab shows a progress pie while the copy runs, and a done mark at
   the end.

## Agents that wait

When an agent needs you (a question, an approval, a login), the tuios client
in the Rex pane tells Rex in two ways, with nothing to set up:

- **A notification.** tuios writes OSC 9 with the pane's name and what the
  agent asked, such as "review needs you · approve Bash: make". Rex raises it
  as a desktop notification when Settings > Notifications > System
  Notifications > Terminal notifications is on. `[notifications.agent]` in
  tuios's config.toml says which states alert.
- **A status record.** tuios reports its agents' state with OSC 7501, the
  Program Status Protocol. Rex shows it on the tab and in the session picker,
  and, with Settings > Notifications > Program Activity > Show system
  notifications, raises a macOS notification while Rex is in the background.
  Rex's docs say a click on that one opens the program's tab. See
  "Per-pane status" below for one record per agent.

**None for what you are looking at.** tuios asks its terminal for focus
events, and Rex sends them when its focus moves between panes. While Rex
shows the tuios pane, tuios writes no notification for the tuios pane that
has the focus (`suppress_focused`, on by default). Another tuios pane still
notifies, and so does the focused one while Rex shows another pane or tab.

**Jump to it.** Rex has no notification with a button, and a Lua action
cannot raise one. Once Rex shows the tuios pane, the action
`tuios_prefix_next_attention` ("tuios: Agents: Go to the Oldest Waiting")
moves the focus to the agent that has waited longest, and
`tuios_prefix_inbox` opens the agents view on what needs you.
`tuios_answer` answers the agent from Rex, with no need to show the tuios
pane (see "Answer an agent"). In the
suggested keys (see Keys) they are `ctrl+cmd+t` then `j`, and `ctrl+cmd+t`
then `a`.

**Two notifications for one question.** With Rex in the background and both
Rex settings above on, one question can give two macOS notifications, one
from each. Keep one: turn off Rex's Terminal notifications, or set
`notify = false` under `[notifications.agent]` in tuios. The status record
still reaches Rex.

Checked in a real Rex server (`e2e/tui/testdata/rex-real.sh`, "agents that
wait"): another pane's question and the focused pane's question while Rex
showed another pane each gave one `terminal.desktop_notification`; the
focused pane's question while Rex showed tuios gave none, before and after
Rex's focus events. The tuios pane in Rex has focus events on (mode 1004). What the Mac app draws for them was not checked there,
since that server has no app attached.

## Per-pane status

A tuios client in a Rex block gives Rex one status record (OSC 7501) for each
tuios pane with an agent. Each record has the pane's name as the title and
what the agent asked or is doing as the message, under the id
`SESSION/PANE`. Rex then lists each agent in its Activity view and in Go to
Anything, and each one can raise its own notification.

The client sees that it runs in Rex from `REX_BLOCK`, which Rex sets in each
block. Outside Rex the default is one record for each tuios session: the most
urgent state of its agents, and a message that counts them, such as "1 needs
input, 2 working".

Set the value in tuios's config.toml to choose it yourself, in Rex too:

```toml
[agents]
host_program_status = "session"   # one record for each tuios session
# host_program_status = "panes"   # one record for each agent
# host_program_status = "off"     # no record
```

A client reads the value when it starts and when config.toml changes. `tuios
integration status rex` says which one Rex gets.

Checked in a real Rex server (`rex-real.sh`, "per-pane status"): by default
the Rex pane's `program_status` holds the one record `demo`; with `"panes"`
it holds `demo/PANE` for each pane with an agent, such as `demo/3816ea3d`,
state blocked, kind permission, with the pane's title and the agent's
question as the message. How the Mac app's sidebar and
Activity view draw several records from one Rex pane, and what the iOS app
shows, was not checked: that Rex server has no app attached, and the
person's own Rex is not used for tests.

## Finding tuios and the agents

The Rex server is started by the app, so its `PATH` has none of the folders a
login shell adds, such as `~/.local/bin`.

- `tuios.lua` looks for tuios on `PATH`, then in `~/.local/bin`,
  `/opt/homebrew/bin`, `/usr/local/bin`, `$GOBIN`, `$GOPATH/bin`, `~/go/bin`
  and the Nix profiles. When none has it, the action says where it looked.
  Give the full path then: `setup{ bin = "/full/path/tuios" }`.
- `tuios start-agent` looks for the agent on the `PATH` its caller sent, then
  on the daemon's `PATH`, the one a new pane gets, and runs the agent with
  that `PATH`. So an agent you can start in a tuios pane starts from Rex too.

## How an action finds the session

An action asks Rex for the focused pane's foreground process. When that is a
tuios client, `tuios list-clients --json` has its pid with the session it
shows. A pane that runs a shell, or `ssh` to another machine, shows no tuios
client on this machine, and the action says so.

The tuios actions run `tuios run-command -s SESSION Action NAME`, which the
client showing the session runs as its key would. A backend block shows a
pane, and no tuios client. When no tuios client shows the session, the action
stops with this message: "This action runs in a tuios client, and no tuios
client shows the session S. Run tuios attach -s S in a Rex block, then run
this action again." Start an Agent runs
`tuios start-agent --no-wait`, which answers once the agent has started, well
inside the 30 seconds Rex gives an action, so a failure shows as tuios's own
message. The prompt is typed once the agent is ready.

## Limits

- Only a tuios client on the same machine as the Rex server is found.
- The tuios actions need the tuios client in the focused pane, since that
  client runs them.
- Rex's palette lists the agent actions before any agent has run, while
  tuios's own palette waits for one.
- `install` talks to the local Rex server, or the one `REX_SERVER` names.
- In backend mode, Rex saves the record that brings a block back about once
  a minute, and when it stops. When Rex crashes before it saves a new block,
  that block comes back as a plain shell. The pane keeps running.
  `tuios_reopen` shows it again.
- When no block shows a backend pane, the pane takes the size of the tuios
  session. When a block shows it again, it takes the size of the block.


## Rex sessions in tuios

tuios lists the sessions and blocks of your Rex servers. Open a block from
tuios, and it shows in a tuios pane. The shell stays on the Rex server.

```sh
tuios rex ls
```

```text
local          up
  tidal-cedar  1 blocks
    81439b92   build   pane work:505c1e31
  tuios        1 blocks
    ab6646e8   ~/src/app - fish
studio         down  The Rex server does not answer.
```

tuios lists these servers:

- This machine's Rex server. When no Rex server runs here, it is not listed.
- The hosts in that server's own host list (`rex hosts`). A host shows by
  its label.
- The servers in `[rex] servers` in tuios's `config.toml`.

```toml
[rex]
servers = ["box:7297", "http://build.example:7297"]
list = true  # false lists no Rex server
```

The tuios daemon holds one connection to each server, and follows Rex's
events. A new session, a new block, a closed block or a new label shows
at once. When a server stops, its rows stay for 10 seconds, marked
`connecting`. Then it shows `down` with the reason. tuios tries again,
first after 1 second, then up to every 30 seconds.

### Open, start and close a block

| Command | What it does |
| --- | --- |
| `tuios rex open BLOCK` | Shows the block in a new tuios pane, with its screen and scrollback. When a pane already shows the block, tuios focuses that pane. A minimized block is shown in Rex again first. Closing the pane leaves the block running in Rex. |
| `tuios rex new [SERVER]` | Starts a new shell on the server, in a new tuios pane. |
| `tuios rex close BLOCK` | Closes the block and ends its shell. The pane that shows it closes too. |

`BLOCK` is the block id, its short id or its label. The pane closes when
its block ends, also when no tuios client is attached.

### Labels

A pane that shows a Rex block takes the block's label as its name. When the
label changes in Rex, the pane name changes too. A name that you give the
pane yourself is kept. Rex's default label, `shell`, gives no name.

### The sidebar and the palette

The sidebar shows each Rex server as a group, such as `Rex local`, below
your tuios machines. The group lists the server's blocks by label. Fold and
move the group as you do a machine group.

- Click a block to open it in a pane. When a pane already shows the block,
  tuios focuses that pane.
- Click `+` on the group header to start a new shell on that server.
- A server that stops shows `connecting`, then `offline`. Its rows stay.

The command palette lists the same blocks as `Rex: LABEL @ SERVER`. It
also has `Rex: new shell @ SERVER` and `Rex: close LABEL @ SERVER`.

tuios shows Rex groups only while the client is attached to this machine's
daemon.

### Agents in Rex blocks

A program in a Rex block can report its state with the Program Status
sequence (OSC 7501), as Claude Code and other agents do. tuios reads these
reports from Rex:

- The block's row in the sidebar shows the agent state, and the group header
  counts the blocks that wait for you.
- A pane that shows the block takes the state, the kind and the message. The
  pane shows in the Inbox and in the agents view like any other agent.
- Answer the agent in that pane. The text goes to the program in the block.

The Inbox inside tuios lists a block only when a pane shows it. Click the
block's row to open it. The [Inbox block in Rex](#open-inbox-in-a-rex-block)
also lists questions from blocks that have no tuios pane.

### Minimized blocks

Rex can run a command in a block of a minimized layer, so that the work of
an agent stays out of the way and a person can still see it. tuios shows
these blocks:

- The sidebar row of a minimized block has a dash mark, `–`, in a muted
  colour. The right side of the row names the program that runs in it, such
  as `make`.
- The Inbox lists each minimized block under `Minimized in Rex`. The
  agents view puts it under Working.
- Press enter on the item, or click the row, to show the block. Rex
  returns its layer to normal and focuses the block. tuios opens the block
  in a pane.

The item closes when the layer is shown again or the block ends. When you
dismiss the item, it stays closed while the block stays minimized.

`tuios rex ls` says `minimized, runs PROGRAM` for these blocks. Rex gives
only the name of the program, not its arguments.

Checked in a real Rex server (`e2e/tui/rex_directory_test.go`):

- `TestRexDirectory`: the list, open, a second open that focuses the same
  pane, typed text in the Rex block, a new label, a new block, a close, and
  a server that stops and starts again.
- `TestRexSidebar`: the Rex group in the sidebar, a click that opens the
  block, a second click that focuses the same pane, and a server that stops.
- `TestRexAgentState`: a blocked program in a Rex block puts its pane on
  `needs_input` and in the Inbox, and an answer in the pane reaches the
  program.
- `TestRexMinimized` (`e2e/tui/rex_minimized_test.go`): a minimized
  block has the mark and its program in the sidebar and is in the Inbox,
  enter shows it in Rex with the focus and opens it in a pane, and a block
  that is not minimized gets neither.

## Rex shells in tuios panes

A tuios pane can run a shell of a Rex server. The shell lives on the Rex
server, so it keeps running when you detach the pane, and you can open it
again later, in tuios or in another Rex app.

```sh
tuios new-window --rex local          # a new shell of this machine's Rex server
tuios new-window --rex studio         # a host on the tailnet, at port 7297
tuios new-window --rex box:7297       # a Rex tailnet listener
```

`--rex` takes `local`, a host name, `host[:port]`,
`http://host:port` or `unix:///path`. tuios does not reach a Rex server
over `https://` yet.

The shell opens in the Rex session named `tuios`, in the folder of the new
pane, at the size of the pane.

### Start every pane on Rex

Set `new_pane` under `[rex]` and every new pane starts a shell of that Rex
server, as if `new-window --rex` had been given, without typing it:

```toml
[rex]
new_pane = "local"
```

The value is any target `--rex` takes: `local`, a host name, `host[:port]`,
`http://host:port` or `unix:///path`. A pane that names its own program keeps
it, and so do a popup, a scratch terminal, a rail pane and a pane on another
machine. A pane opened in a new session and a split both count. Empty, the
default, starts the pane's shell. The daemon reads the setting when it starts
and when the config file changes. See the `[rex]` table in
[Configuration](CONFIGURATION.md#the-rex-table).

### Detach and open again

Run the `rex_detach` action ("Rex: detach the pane and keep its shell
running on the Rex server") from the command palette, or bind a key to it. The
pane closes, and the shell keeps running on the Rex server.

To open it again, give its block id:

```sh
tuios new-window --rex local --rex-block BLOCK
```

The pane comes back with the screen and the scrollback of the shell.
`--rex-block` also opens a shell of the `monstar` Rex session, such as one a
monstar window left running with Super+D. `rex api call session.list_blocks`
lists the block ids.

Close the pane any other way, and the shell ends, as in monstar.

### What to know

- The pane runs `tuios rex-attach`, which connects to the Rex server. Its
  output reaches tuios as the output of any program, so the pane keeps its
  scrollback, and a tuios client that attaches later sees it.
- When you open a running shell again, tuios reads its screen and scrollback
  first, and then follows its new output. Rex gives no position for the two,
  so output that the shell writes in the moment between them is not shown. A
  shell that waits at its prompt loses nothing. A program that draws its
  screen again on the next resize or key shows the whole screen.
- Keys reach the shell as tuios encodes them for the program's modes.
- Rex takes typed input as text. A click in a program that asks for the
  legacy mouse form goes to Rex as a mouse event, and Rex encodes it for the
  program. Other input bytes that are not UTF-8 reach the shell as U+FFFD.
- tuios waits 10 seconds for a Rex server to answer, and then shows an
  error in the pane.
- tuios does not offer Rex panes on Windows.
