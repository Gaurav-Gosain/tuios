# Keybindings

The keybinding reference lives on the docs site: https://tuios.dev/docs/keybindings

Every binding lives in one of the sections under `[keybindings]` in `config.toml` and is rebindable; the site page lists each section's defaults, the prefix chords, copy mode, and the key syntax.

To send the leader to the program in the pane, press it two times in terminal
mode. The pane gets the leader that `leader_key` names, such as `ctrl+a`,
encoded as the pane expects: CSI u for a pane using the Kitty keyboard
protocol, legacy bytes otherwise. A leader with no legacy encoding is dropped.

The `[keybindings]` sections can also be in a file that config.toml includes,
or in a file in `config.d`. The tables merge key by key. A
`[[keybindings.command]]` entry in a later file changes the earlier entry with
the same `name`, or with the same `key` when one of them has no name. Add
`disabled = true` to an entry to remove the earlier entry it matches. The
keybind manager and `tuios keybinds unbind` write a change to the file that
sets the action. See
[Split the config into several files](CONFIGURATION.md#split-the-config-into-several-files).

To inspect your own effective bindings, use the binary rather than any document: `tuios keybinds list`, `tuios keybinds doctor` for conflicts, `tuios keybinds explain <key>` for everything one key does, or the in-app keybind manager on `Ctrl+B k`.

## Keys of another multiplexer

`keybindings.preset` gives the keys of tmux, GNU screen or zellij after the
leader:

```toml
[keybindings]
preset = "tmux"
```

Or press `U` in window mode, or pick "Keybind preset" in the command palette.
The picker shows each preset with three of its keys, and the keys the program
in your pane would lose to it. Press Enter to use the preset. Or run
`tuios keybinds preset tmux`. `tuios keybinds preset` shows the preset in use,
and `tuios keybinds preset list` shows them all.

On first start, press the number beside **tmux keys** to use the tmux preset.
This choice turns off window mode. Press `Esc` to keep keyboard controls.
If tuios finds `~/.tmux.conf` or `~/.config/tmux/tmux.conf`, it offers tmux first.
With `set -g prefix F12`, the offer shows `Ctrl+B`.
tuios reads only the prefix from that file, such as `Ctrl+A` for `set -g prefix C-a`.
The preset supplies the other keys, including `|` and `-` for splits.
tuios does not import custom bindings, other settings or plugins.

In window mode, press `U` to open the preset picker.
tuios also looks for `~/.screenrc` and `~/.config/zellij` when it suggests a preset.
Press `Enter` to apply the selected preset.

| Preset | Leader | What it does |
|---|---|---|
| `tuios` | `ctrl+b` | The tuios keys. This is the default |
| `tmux` | `ctrl+b` | tmux 3.8's keys after the leader |
| `screen` | `ctrl+a` | GNU screen's keys after the leader, also on the control variant (`ctrl+a ctrl+n`). `ctrl+a ctrl+a` goes to the last workspace. `ctrl+a a` sends `ctrl+a` to the pane |
| `i3` | `ctrl+b` | Use Super in terminal mode for i3 and sway shortcuts. |
| `zellij` | `ctrl+g` | zellij's unlock-first keys. After `ctrl+g`, `p` opens pane mode (the window menu), `t` tab mode (the workspace menu), `s` copy mode and `o` go-to on the sessions. The next key runs one action. In pane mode `r` splits right, `d` splits down, `f` zooms, `h` `j` `k` `l` move focus and `c` renames. In tab mode `n` opens a workspace, `x` closes it, and `h` and `l` go to the previous and next. It turns on [lock mode](#lock-mode) |

Run `tuios keybinds preset i3` to use the shared i3 and sway keys.
Your terminal must send Super keys. Check your desktop shortcuts if a key has no effect.
Press Super with an arrow to focus a pane. Add Shift to swap panes.
Super+1 through Super+9 select a workspace. Add Shift to send the pane there.
Super+Enter opens a pane. Super+F zooms it. Shift+Super+Space changes its floating state.
In BSP, Super+B splits right and Super+V splits down.
This preset moves paste from Super+V to Shift+Super+V.
Run `tuios keybinds preset tuios` to restore the default preset.

- A tmux window is a workspace here. A tmux pane is a window here. So `c`,
  `n`, `p`, `l`, `0` to `9`, `,` and `&` act on workspaces.
- A preset changes the leader, the keys after the leader and the
  terminal-mode keys. Window mode, the sidebar, copy mode and the agents view keep
  the tuios keys.
- A tuios feature whose key the preset uses moves to the tuios menu. Press the
  leader, then `ctrl+t`, then the key it had. For example, `ctrl+b ctrl+t m`
  opens the minimize menu.
- Your own bindings win. An action you bind keeps your keys. A key you bind
  keeps your action, and the preset's action for that key loses it.
  `tuios keybinds doctor` lists each preset key that your bindings take.
- A binding that has the tuios default key of an action the preset changes
  gives way to the preset. A config.toml from an older tuios holds every
  default, so the preset still applies. In such a file,
  `leader_key = "ctrl+b"` gives way too: under screen and zellij, the leader
  is the preset's. In a file without those default keys, `ctrl+b` stays.
- Only the arrow keys and the resize keys repeat after the leader, as tmux
  `bind -r` does. A letter you type right after `ctrl+b p` goes to the shell.
- `tuios keybinds preset tmux` removes `keybindings.leader_key`, so the
  leader is the preset's.
- `keybindings.leader_twice` is what the leader pressed two times does:
  `send` sends it to the pane (the default) and `last_workspace` goes back to
  the last workspace. The screen preset sets `last_workspace`. `ctrl+c` still
  cancels the leader under every preset.
- A `prefix_mode` binding on the leader key wins over `leader_twice`. With
  `leader_key = "ctrl+j"` and `focus_down = ["ctrl+j"]`, the leader
  pressed two times focuses the pane below.

`tuios keybinds cheatsheet tmux` shows the keys in three groups: the keys that
work as in tmux, the tuios keys that moved, and what tmux has that tuios does
not. `tuios keybinds preset show tmux` prints the preset file.

## Lock mode

Lock mode gives every key to the program in the pane. It is the locked mode of
zellij. Turn it on in `config.toml`:

```toml
[keybindings]
lock = true
```

The zellij preset turns it on. Set `lock = false` to turn it off under that
preset.

- In terminal mode, tuios takes only the leader. Every other key goes to the
  pane, also the keys that tuios binds. `alt+1` to `alt+9`, `alt+n`,
  `alt+esc`, `ctrl+p`, the arrow keys with `alt`, `shift+up` and the hold key
  all go to the pane.
- The leader unlocks. Press the leader, then the keys of one action. The
  action runs and tuios locks again.
- A repeatable action keeps its menu open. These are the actions in
  `keybindings.repeat`, such as focus moves and resize steps. Press the key
  again to move again. You do not press the leader again.
- The open menu then takes only repeatable keys. Any other key closes the
  menu and goes to the pane, and tuios locks again. For example, `x` after
  `ctrl+b left right` goes to the pane. It does not close a pane. The
  which-key panel of the open menu shows only the repeatable keys and `esc`.
- Press `esc` to close the menu and lock again. `ctrl+c` also closes it.
- Press the leader to close the menu and open a new leader menu.
- A key that the open menu does not bind closes the menu. The key goes to the
  pane.
- To go to window mode, press the leader, then `esc`.
- To send the leader to the pane, press the leader two times.
- Window mode, overlays, copy mode and the mouse do not change.

The mode pill in the dock shows a lock when tuios is locked. It shows an open
lock while the leader or a menu waits for a key. Without Nerd Fonts, the pill
shows `LOCK` and `UNLOCK`. When the dock is hidden, or
`appearance.dock_prefix_indicator` is `"badge"`, the floating badge shows
`PREFIX` and the open lock while a menu waits for a key.

## Window mode off

Turn window mode off to type into a pane at all times, as in tmux. You do
every action with the leader, the palette, the mouse or the dock.

```toml
[keybindings]
window_mode = false
```

You can also turn it off on the settings page, in the Behavior section.

- While a pane has the focus, tuios stays in terminal mode. After a leader
  action, you type into the pane again.
- The keys that go to window mode do nothing: the leader then `esc`, and
  `alt+esc`. The first of these keys shows a notice that window mode is off.
- A click on a pane focuses it. You can type into it at once.
- A drag on a title bar or a border moves or resizes the pane, as before.
- To swap or resize a pane with keys, open the window menu: press the leader,
  then `t`. `H`, `J`, `K` and `L` swap the pane. `<` and `>` change its
  width. `{` and `}` change its height.
- The hold key (`hold_window_mode`) goes to the pane.
- The help, the palette and the which-key panel do not show the window mode
  keys.
- When no pane is open, the welcome screen shows. Its keys work. When a pane
  opens, you type into it.

## Nest mode

Nest mode gives every key to the program in the pane, the leader too, until
you press one key to end it. It is tmux-matryoshka's prefix `Enter`, for a
tmux in the pane, or a tuios on another machine, that uses the same leader.
The `nest` action turns it on. Its default key is the leader, then `enter`,
in every preset. The command palette has it as "Nest mode". To put it on a key
of its own:

```toml
[keybindings.terminal_mode]
nest = ["alt+shift+enter"]
```

- In terminal mode, every key goes to the focused pane: the leader, the keys
  tuios binds and the hold key. A nested tmux gets its own `ctrl+b`.
- `F12` ends nest mode. It does not go to the pane. Set
  `keybindings.nest_exit_key` to use another key. A key that tuios cannot
  read goes back to `F12`, so nest mode always has a way out, and a key that
  programs type, such as a letter or `enter`, is reported in the log viewer.
- Overlays opened with the mouse, copy mode and the mouse itself do not
  change. A drag or a resize with the mouse keeps nest mode on.
- While the sidebar has the keyboard, it takes the keys. Press `esc` to give
  them back to the pane in nest mode.
- Nest mode belongs to the client, not to the session. Another client on the
  same session keeps its keys. It ends when the client leaves terminal mode,
  and on detach.

The mode pill in the dock shows `NEST F12`, and the focused pane's border
takes the same colour. When the dock has no mode pill, the floating badge
shows `NEST F12`.

## The full list

[keybindings-defaults.md](keybindings-defaults.md) lists every action and its
default keys. A test writes that page from the code.

`tuios keybinds list` shows every action and the keys that run it, as your
`config.toml` sets them. It has one table for each scope: global, window mode,
terminal mode, the sidebar and its files and agent rows, the agents view, its prompt,
the mailbox, the Copies panel, copy mode, the prefix and each prefix menu, and tape playback. A key in a
prefix menu shows with its chord, such as `ctrl+b L 5`. The command keys have a
table of their own.

After the scopes, the list shows the fixed keys. tuios reads these keys itself,
and you cannot rebind them: copy mode, hints mode, the message view, the ways
out of the spotlight, the list filter keys and the fixed mouse gestures. The middle
button is an exception: terminal mode binds it like a key. The help overlay
(`Ctrl+B ?`) shows the same rows. The last table shows the actions that have no
default key. Bind one in `config.toml`, or run it from the command palette.

`tuios keybinds list --json` prints the same rows as a JSON array. Each row has
`scope`, `scope_name`, `chord`, `section`, `action`, `keys` and `description`.
A fixed key has `fixed: true`. An action with no key has `unbound: true`. A key
that a different action takes first is in `shadowed`.
An action that also has older names lists them in `also`.

### Older action names

Some actions had two or more names, one per menu, such as `prefix_new_window`
and `window_prefix_new` for `new_window`. Each action has one name now. The
older names still work in `config.toml`, in a preset, in a tape and over the
protocol: tuios reads them as the action's own name. `tuios keybinds list`
shows the older names after the action's description, as "(also: ...)".

| Action | Older names |
|---|---|
| `new_window` | `prefix_new_window`, `window_prefix_new` |
| `close_window` | `prefix_close_window`, `window_prefix_close` |
| `toggle_tiling` | `window_prefix_tiling` |
| `split_vertical`, `split_horizontal` | `prefix_split_vertical`, `prefix_split_horizontal` |
| `rotate_split`, `equalize_splits` | `prefix_rotate_split`, `prefix_equalize_splits` |
| `focus_up`, `focus_down` | `terminal_focus_up`, `terminal_focus_down` |
| `restore_all` | `minimize_prefix_restore_all` |
| `prefix_next_window`, `prefix_prev_window` | `window_prefix_next`, `window_prefix_prev` |
| `open_settings` | `prefix_settings` |
| `command_palette` | `prefix_command_palette` |
| `toggle_help` | `prefix_help` |
| `toggle_spotlight` | `prefix_toggle_spotlight` |
| `toggle_tape_manager` | `tape_prefix_manager` |
| `prefix_cancel` | `debug_prefix_cancel`, `layout_prefix_cancel`, `minimize_prefix_cancel`, `tape_prefix_cancel`, `window_prefix_cancel`, `workspace_prefix_cancel` |

A name that is not an action, such as a typo, is reported as a config warning and its keys do nothing. The names of actions that were deleted after an older tuios wrote them into the generated `config.toml` (`nav_up`, `nav_down`, `nav_left`, `nav_right`, `extend_up`, `extend_down`, `extend_left`, `extend_right`, `debug_prefix_keyevents` and `prefix_focus_sidebar`) are skipped without a warning.

A table that names one action by two names keeps the keys of both.

```sh
tuios keybinds list --json | jq -r '.[] | select(.action == "toggle_tiling") | .keys[]'
```

`tuios keybinds browse` opens the same rows in an explorer. Press `/` to
search, and `tab` or a click on a tab to show one scope. The detail pane shows
the keys, the action, the scope and the description. `q` or `esc` leaves it.
It opens only when you run `browse`. `tuios keybinds list` stays plain text,
on a terminal too.

## Editing sidebar files

Focus the sidebar with `s` in window mode or `Ctrl+B e`, or walk into it with
the terminal-mode focus keys from the outermost window (see Moving focus), then
select a file.
With both sidebar edges visible, `e` while the sidebar has keyboard focus
switches focus to the other edge; press it again to return. `Ctrl+B H` toggles
the independently configured opposite rail without changing the original
rail (`Ctrl+B b` still toggles that original rail). `Ctrl+B b` shows or
hides the rail in every session. Set `appearance.sidebar.per_session = true`
to keep a shown or hidden rail per session, as before. See
[CONFIGURATION.md](CONFIGURATION.md#show-or-hide-the-rail-in-every-session).

`Enter` opens a folder or copies the path of a file. `Shift+Enter` opens a text
file in a new pane. The pane runs the editor set under Settings, Sidebar, File
editor. A folder keeps its navigation action. tuios does not edit a file that is
not text. The binding is `file_edit` in `[keybindings.sidebar_files]`.

`Y` copies the absolute path of the selected file or folder. The context menu
of a folder has a Copy path row that does the same. The binding is
`file_copy_path` in `[keybindings.sidebar_files]`.

`o` opens the selected file or folder with the system opener. On Linux this is
`xdg-open`. On macOS it is `open`. Under WSL it is `wslview`, and on Windows
it is the program for the file type. A `[[files.open]]` rule can name another
program for a pattern. See
[CONFIGURATION.md](CONFIGURATION.md#open-files-from-the-sidebar). The context
menu of a row has an Open with system row that does the same. The binding is
`file_open_system` in `[keybindings.sidebar_files]`. On a row that is not a
file, `o` keeps its sidebar action, which sorts the agents.

For a listing of another machine, `o` offers to open a copy here. Click the
message, or press the prefix and then `j`, to copy the file or folder to this
machine and open the copy. Press `esc` to say not now. The copy shows in the
Copies panel. See
[CONFIGURATION.md](CONFIGURATION.md#open-a-file-of-another-machine). A remote
client (`tuios ssh`, `tuios-web`) does not open the file. Press `Space` to
preview it, or `S` to send it here.

`I` pastes the path of the selected file or folder into the focused pane. The
context menu of a row has a Paste path in pane row that does the same. The
binding is `file_insert_path` in `[keybindings.sidebar_files]`.

### Drag a file into a pane

You can also drag a row with the mouse. Press a row, move the pointer, and
release the button over a pane. The pane gets the path. A press becomes a
drag when the pointer moves more than the drag threshold
(`mouse.drag_threshold`, 5 cells by default).

- While you drag, the row in the sidebar looks picked up.
- A heavy frame in the accent colour shows the pane under the pointer. A pane
  that does not take the path gets the frame in the warning colour.
- A label at the pointer shows the name, the pane and the program in the pane.
- `Esc` cancels the drag.
- A release over the sidebar, the dock or an empty area does nothing.
- A drag never opens quick look and never copies, also when you release it
  over the sidebar.
- A click on a file opens it in quick look. A click on a folder opens the
  folder.
- `Ctrl`+click or `Shift`+click on a row copies its path.

After the drop, the pane has the focus and the mode does not change.

tuios quotes the path for the program in the pane:

- sh, bash, zsh, dash, ksh and the other POSIX shells, fish, nu, csh, tcsh,
  PowerShell, elvish and cmd each get their own quotes.
- An agent, such as claude or codex, gets the path as text for its prompt. No
  shell reads it, so a name such as `what's up!.png` is fine. A character that
  changes the direction of text shows as its code.
- Any other program, such as tmux or an editor, can have any shell behind it.
  It gets quotes that every one of these shells reads the same way.

A name that starts with `-` gets `./` in front. A folder path ends in `/`. A
space follows the path, so you can type the next word. Hold `Alt` when you release a folder to type a cd to it.
The path goes in as a paste. A program that turned on bracketed paste gets it
as one paste.

tuios does not paste the path in these cases. The label and a dock note say
why.

- The pane is on another machine.
- The pane runs ssh or mosh, or its shell reports a folder on another machine.
- The file is in a listing from another machine.
- The name holds a line break or a control character.
- The name holds characters that the shell in the pane, or one of the shells
  that can be behind the program, cannot take safely. An example is a name with
  both `'` and `"` in a pane that runs tmux. Rename the file, or type the path.
- The pane is in copy mode.

A drag onto a pane never copies or moves the file. To turn the drag off, set
`appearance.sidebar.file_drag = false`.

With `[panes] drag_and_drop_desktop = true`, in a terminal that speaks the
drag and drop protocol (kitty), a dragged row becomes the desktop's drag. Drop it on a pane to paste the path as above. Drop it on
another window, a file manager say, to give that window the file. The other
window decides whether it copies the file. The desktop drag is for a client on
this machine only. Over SSH, through tuios-web or attached to another
machine's daemon, the row stays inside tuios.

When the session runs on another machine, tuios does not check the file on your
machine. If the editor is not on that machine, no pane opens. tuios shows a
dock note that names the editor and the machine, so you know what to check.

With the File editor setting empty, a remote session uses `$EDITOR` from this
machine. Set the File editor if the far machine has a different editor.

tuios can not edit a file that lists from a different machine than the one the
session runs on.

`Shift+Enter` needs a terminal that reports modified Enter, such as one that
uses the Kitty keyboard protocol. On other terminals, use the Edit row in the
context menu of a file, or bind `file_edit` to a different key.

`S` sends the selected file or folder to a host. tuios asks which host, then
which folder. The folder field starts as `~/Downloads/tuios/`.
tuios makes the folder when it is not there. A file that is there stays, and
the copy gets the name `name (from HOST).ext`. The context menu of a row has a
Send to host row that does the same. The binding is `file_send` in
`[keybindings.sidebar_files]`.

`Space` shows a quick look preview of the selected row. The preview opens over
the panes and shows:

- code with syntax colours and line numbers,
- Markdown as formatted text,
- a picture, a page of a PDF or a film frame,
- the names in a folder.

A file that is not text shows its type and size. A long text opens at once, and
tuios reads more of it as you move. Line numbers after a jump to the end are
estimates, and the preview says so. A search or a count stops after 5 seconds
and says how far it went. Press `n` to go on.

A PDF shows one page and a bar with the page number. Click the bar to go to a
page. At 16 colours the preview shows the words of the page.

On a terminal with kitty graphics, you can zoom a picture, a PDF page or a film
frame. Turn the wheel over the picture to zoom in or out. The point under the
pointer stays where it is. Press `+` or `-` to zoom, and `0` to fit the picture.
When the picture is zoomed, press `1` to show it at 100%. The footer shows the zoom, for example "zoom 250%".
The zoom goes up to 800%. When the picture is larger than the preview, drag it
to move it. The arrow keys or `h`, `j`, `k` and `l` move it too. A PDF page
gets sharper when you zoom past the pixels of the first read. A new file or a
new page starts at the fit. On other terminals the picture does not zoom.

A film shows one frame and a bar with the time. Click or drag the bar to move to a
time. There is no playback. Press `t` to show 7 small frames from across the film.
At 16 colours the preview shows the facts of the film.

Markdown shows HTML as formatted text, with alerts, footnotes and reference links.
An image alone on its line shows as a picture when the terminal can draw one. A
table keeps every cell: a long cell wraps in its column. A table with too many
columns shows each row as a list of names and values. A `<picture>` shows the
source for a dark or a light theme, as the theme is. Quick look reads no address
on the web: an image there, a WebP, an SVG and an AVIF show as one line of their words.
A `<details>` block starts closed, and `Enter` inside the file opens it. A Mermaid
block shows as a diagram in text.

JSON is laid out for reading. CSV and TSV show as a table. An archive shows the
files in it. A binary file shows its first 16 KiB in hex. `J` and `K` step through
the frames of a GIF or an animated WebP, and `Space` inside the file plays them.

`Up` and `Down` (or `j` and `k`) move the cursor to the next row, and the preview
shows that row. `Space` or `Esc` closes the preview. A click outside it closes
it too. When the sidebar loses keyboard focus, the preview closes.

The mouse over the preview stays in the preview. A pane under it does not get
the focus or the mouse. Drag over the text or the Markdown to select it. A
double click selects a word, and a triple click selects a line. The selection
goes to the clipboard when you release the button. The next click or key
removes the selection.

A text or a Markdown file that is longer than the preview has a scroll bar on
its right edge. Click the bar to move the view to that place. Drag the thumb to
scroll. In Markdown, a mark on the bar shows each heading. When the headings are
too many for the bar, it marks fewer levels.

These keys move inside the file. The preview shows the keys that work now. All
other keys go to the sidebar.

| Key | Action |
| --- | --- |
| `J` `K` | Move half a page, one page of a PDF, or 5 percent of a film |
| `Ctrl+D` `Ctrl+U` | Move half a page |
| Mouse wheel over the preview | Move 3 lines, one page of a PDF, or 1 percent of a film |
| Mouse wheel over a picture | Zoom in or out, on a terminal with kitty graphics |
| Drag over a zoomed picture | Move the picture |
| `t` | Show the small frames of a film, or hide them |
| `v` | Show the next view: the diff of a changed file, then the details |
| `Tab` | Move the keyboard inside the file |
| `f` | Fill the area of the panes, or go back |

Inside the file, every key acts on the preview:

| Key | Action |
| --- | --- |
| `j` `k` | Move the cursor one line, or move one page of a PDF, or 1 second of a film |
| `h` `l` | Move the cursor one character, or move 1 second of a film, or one column of a table |
| `o` | Show the next view: the diff of a changed file, then the details |
| `t` | Show the small frames of a film, or hide them |
| `d` `u` | Move the view and the cursor half a page |
| `g` `G` | Go to the start or the end, or the first or last page |
| `/` | Search in a text. Lower case ignores case |
| `n` `N` | Go to the next match, or the one before |
| `:` | Go to a line number, or a page of a PDF |
| `w` | Wrap long lines, or cut them |
| `v` | Start copy mode at the cursor and select text. Without a cursor, show the next view |
| `V` | Start copy mode at the cursor and select whole lines |
| `[` | Start copy mode at the cursor |
| `e` | Open the file in your editor in a new pane, at the line at the top of the preview |
| `f` | Fill the area of the panes, or go back |
| `Backspace` | Show the folder of the file, with the file selected |
| `Esc` or `Tab` | Move the keyboard back to the list |
| `Space` | Close the preview |

A folder in the preview is a list that you can walk. The rows look like the
rows of the files section. A row shows the size and the age of the file when
the preview is 60 columns wide or more. Inside a folder, these keys act on the
list:

| Key | Action |
| --- | --- |
| `j` `k` | Select the next row or the row before |
| `d` `u` | Move the selection half a page |
| `g` `G` | Select the first or the last row |
| `Enter` or `l` | Open the selected row. A folder shows its rows, and a file shows its preview |
| `Backspace` or `h` | Show the folder above, with the folder that you left selected |
| `r` | Show this folder in the files section, with the cursor on the selected row |
| `Esc` or `Tab` | Move the keyboard back to the list |

Click a row to select it. Click the selected row to open it. The mouse wheel
moves the selection. While you walk the folders, the preview does not follow
the cursor of the files section. Press `Esc` to go back to the files section.
Then the preview follows the cursor again.

Change these keys in `[keybindings.quick_look]` and
`[keybindings.quick_look_inside]`.

Inside a text file, a cursor shows where you are. The line of the cursor has
a quiet highlight. The keys above move the cursor. The view scrolls only to
keep the cursor in view. A search and `:` put the cursor on the line that they
find. Click the text to put the cursor there. The mouse wheel scrolls the
view, and the cursor stays in view. Markdown files, pictures, folders, tables
and archives have no cursor.

Outside the file, `v` shows the next view. Inside a text file, `v` and `V`
select text, so `o` shows the next view. In a picture, a table or another
view without a cursor, `v` still shows the next view.

`[` in a text file starts [copy mode](#copy-mode) on the text, at the cursor.
`v` and `V` start copy mode with a selection. All copy mode keys work: move, select with `v`,
`V` or `Ctrl+V`, search with `/`, and copy with `y`. The mouse works as in a
pane's copy mode: a click moves the cursor, a drag selects and copies on
release, and the wheel scrolls. Long lines wrap while
copy mode is on. A selection across a wrapped line copies the line whole. `q`
or `Esc` goes back to the preview keys. The cursor stays where copy mode left
it.

### Paths in a pane or the agents view

A file path in a pane's output or in the agents view works like a link: an
absolute path, one under `~/`, `./` or `../`, or a relative one with a slash
in it, with an optional `:line` or `:line:col`. A relative path is taken from
the pane's folder, or in the agents view from the agent's worktree or pane
folder. Only a path that names a file or folder that is there counts: the first
time the pointer stops on a path, tuios checks the disk, and the path is
underlined when the check finds it.

`Ctrl+click` on a path in a pane, a click on one in the agents view, and a
hint's `Ctrl` label open it in quick look, at its line. A folder shows its
listing. A `file://` link opens the same way. The keyboard is inside the file
at once: the keys above work, `e` opens your editor, and `Esc` closes the
preview.

A path names a file on the machine where the pane's program runs. tuios reads
the file on that machine. This is true for a pane on a host, and for a session
that you attach on a host with `tuios attach --host`. Thus a client on a
laptop that shows a session on a server previews the server's file. The host
policy of that machine must allow `files`. Under `tuios ssh` and
`tuios-web` the files are on the machine the panes run on, and quick look
reads them there. A pane that runs `ssh` shows a machine that tuios does not
know, so tuios finds no paths there.

A path on another machine shows as `host:path` when the pointer is on it.
tuios reads only the part of the file that the preview shows. Above 10 MiB, the
preview tells you the size and opens when you click the message. A path that
is not on that machine does not underline. `Ctrl+click` on it tells you that
the file is not there.

Right click on a path to open the path menu:

| Row | What it does |
|-----|--------------|
| Preview | Opens the file in quick look. |
| Open in editor | Opens your editor in a new pane on the machine of the file. |
| Open with system app | Opens the file with a program on this machine. For a file of another machine, the row is Open a read-only copy here: tuios copies the file to the cache first, and the copy is read-only. |
| Copy to this machine... | Asks for a folder here, then copies the file. The question shows the size. |
| Show in Files | Opens the Files view at the file, on its machine. |
| Copy path | Copies the path. |
| Copy host:path | Copies the host and the path. |

The rows for another machine show only for a path on another machine.
`Open with system app` does not open a program or a script. It asks once in
each run for each type of file. In terminal mode, the right click goes to the
program in the pane when the program uses the mouse. Use `Shift`+right click
there. See [`[files.remote]`](CONFIGURATION.md#files-of-other-machines-the-filesremote-table)
to turn each part off.

For a listing on another machine, that machine reads the file and sends the
preview. Its host policy must allow `files`. The binding is `file_quick_look`
in `[keybindings.sidebar_files]`.

A picture uses Kitty graphics when the terminal supports them. Other terminals
get block characters. At 16 colours the preview names the picture and does not
draw it.

`Ctrl+B f` opens the Files view at the directory of the focused pane. It also
works while you type in a pane. In the Files view, `Ctrl+F` searches file names
below its folder. `Ctrl+F` also searches below the folder that the sidebar
shows, while the sidebar has focus.
Type a name or a relative path and press `Enter`. tuios shows the sidebar, opens
the folder of that file and selects the file. The search skips `.git`,
`node_modules`, `.venv` and `target`. It stops after about 2.5 seconds, and its
title says `partial` when tuios did not search the whole tree. You can rebind
the actions in the keybind manager (`Ctrl+B k`) or in `config.toml`, for
example:

```toml
[keybindings.prefix_mode]
prefix_file_search = ["f"]

[keybindings.sidebar]
file_search = ["ctrl+f"]
```

In the Files view, `\` shows two sides. The header of each side shows its machine. Click the machine name or press `M` to show the side on another machine. The picker lists the linked machines and the hosts of your ssh config.

In the Files view, drag rows with the mouse. Drag a marked row to carry every marked row.

- Drop the rows on a folder row, on a crumb, or on the empty part of a side.
- On one machine a drop moves the rows. Between machines a drop copies them. Hold `Alt` to do the other.
- Hold the rows on a folder or a tab for a moment to open it.
- While you drag, the footer shows the panes and the agents. Drop on a pane to type the paths there. Drop on an agent to open a reply with the files in it.
- The label at the pointer tells you what the drop does. `Esc` cancels the drag.

## Modifier spellings

A key in `config.toml` can spell a modifier in more than one way. tuios reads each spelling as the same key. `tuios send-keys`, herdr keys and a tape take the same spellings.

| Write | tuios reads it as | Where |
|---|---|---|
| `opt+`, `option+`, `meta+` | `alt+` | all platforms |
| `cmd+`, `command+`, `win+` | `super+` | all platforms |
| `control+`, `ctl+` | `ctrl+` | all platforms |
| `mod+` | `super+` (Cmd) on macOS, `ctrl+` on other platforms | all platforms |

`meta` is Alt, as it is to tmux, emacs and readline. A kitty keyboard Meta key is a different key, and no spelling names it.

The order of the modifiers does not matter, so `shift+ctrl+x` is `ctrl+shift+x`. This applies to `leader_key`, to every binding table, and to `tuios keybinds explain`, `free` and `unbind`. `tuios keybinds explain opt+f12` shows `opt+f12 (tuios reads it as alt+f12)`. `tuios keybinds doctor` lists each key that tuios cannot read.

In `[keybindings.terminal_mode]`, `middle` names a press of the middle mouse
button. It accepts `ctrl`, `alt` and `shift`, such as `ctrl+middle`. Other
tables do not accept it. A program that uses the mouse, such as vim with
`mouse=a`, lazygit or tmux, gets a plain middle press. A binding with a
modifier runs over such a program too. Other mouse gestures are fixed.

You can use one `config.toml` on macOS and on Linux. On Linux, `opt+1` is `alt+1`. `tuios keybinds doctor` lists these keys for information.

tuios ignores a key that it cannot read, such as `ctrl+nope`, and loads the rest of the file. The action gets its default key when it has no other key. If another action already has that default key, the action has no key. A leader that tuios cannot read changes to `ctrl+b`. tuios shows a config problem when it starts. The log viewer (leader `D` `l`) names each key and its file. `tuios keybinds doctor` shows the same information.

A key that two entries claim in one place is a config problem too. So is a key in global, window or terminal mode that is also the leader: the key runs an action and starts the prefix chord, and only one of the two works. The warning names each binding and the file and line it is set in, such as `config.toml:12` or `config.d/keys.toml:3`. A binding that no file sets is from the defaults. `tuios keybinds doctor` lists the same keys under CONFLICTS WITHIN TUIOS and KEYS THAT ARE ALSO THE LEADER, and `--json` adds `winner_source`, `source` and `leader_clashes`.

A table name that tuios does not have, such as `[keybindings.terminal]`, is reported the same way, with the table you most likely meant.

Use `mod+` for a key that follows the platform. `mod+shift+p` is Cmd+Shift+P on macOS and Ctrl+Shift+P on Linux and Windows. `tuios keybinds list` shows the key for this platform. The `[keybindings.gui]` defaults use `mod+` where the two platforms agree. Where they do not, the default on Linux and Windows adds Shift or uses Alt, so that the program in the pane keeps its Ctrl keys.

### Keys the system keeps

The operating system takes some keys before an app gets them. A binding on such a key loads, but it never runs. `tuios keybinds doctor` lists these bindings under KEYS THE SYSTEM KEEPS, with the reason. `--json` puts them in `os_reserved`.

| Platform | Keys |
|---|---|
| macOS | Cmd+Q (except for `gui_quit`), Cmd+H, Cmd+Tab, Cmd+Shift+Tab, Cmd+Space, Cmd+\`, Cmd+Option+Esc, Cmd+Shift+3, 4 and 5, Ctrl+Arrow |
| Windows | every Windows key chord, Alt+Tab, Alt+F4, Ctrl+Alt+Delete |
| Linux with GNOME | every Super chord, Alt+Tab, Alt+F4 |

tuios reads the desktop from `XDG_CURRENT_DESKTOP`. On another Linux desktop, the doctor lists no keys here.

On Linux and Windows, a `[keybindings.gui]` key on Ctrl and a letter runs in the GUI app, and the program in the pane does not get it. `tuios keybinds doctor` lists such a key under GUI KEYS THE PANE LOSES. `--json` puts them in `gui_steals`. Use Ctrl+Shift, Alt or `mod+` with Shift to keep the key for the program.

### Keys in the GUI app

guios reads its keys from the `[keybindings.gui]` table in `config.toml`. The menus, the command palette and Settings show the keys from that table. When you change a key in Settings, guios writes it to `config.toml`. A key that you save in the file works at once, with no restart.

An action in `[keybindings.gui]` can also have the name of its guios menu command. Each of these lines puts Ctrl+Alt+V on split_vertical:

```toml
[keybindings.gui]
split_vertical = ["ctrl+alt+v"]
"pane.split.right" = ["ctrl+alt+v"]
```

An older guios kept its shortcuts in its own settings. guios moves them into `config.toml` when it starts.

Copy mode, quick look and the files tree in guios read the TUI tables `[keybindings.copy_mode]`, `[keybindings.quick_look]` and `[keybindings.sidebar_files]`. A key that you move in one of these tables moves in both apps. For example, this moves the cursor up in copy mode with x, and k no longer moves it:

```toml
[keybindings.copy_mode]
copy_mode_up = ["x"]
```

The agents view in guios keeps its own keys. It has a text box, so it uses keys with Cmd or Ctrl.

A `super+` chord needs a terminal that sends the Super key. Most macOS terminals keep Command chords for their own menus. Ghostty and kitty send an unbound Command chord under the Kitty keyboard protocol.

## Moving focus

Four keys move focus to the window in a direction. Each key has a binding in window mode, in terminal mode, and after the prefix.

| Direction | Window mode | Terminal mode | After the prefix key |
|---|---|---|---|
| Left | `h` | `alt+left` | `left` |
| Down | `j` | `alt+down` | `down` |
| Up | `k` | `alt+up` | `up` |
| Right | `l` | `alt+right` | `right` |

Focus goes to the nearest window that lies in that direction and faces the focused window. At the edge of a tiled layout, focus stays where it is. With tiling off, a window that does not face the focused window can also get focus.

Set `appearance.focus_wrap = true` to wrap focus at the edge of a tiled layout. Focus then goes to the window on the far side that faces the focused window. For example, left from the leftmost window goes to the rightmost window in the same rows. A window that fills the layout in that direction keeps focus. The option is off by default. See [CONFIGURATION.md](CONFIGURATION.md#wrap-focus-at-the-edge).

The terminal-mode and prefix keys go on into the sidebar. When no window lies in that direction and the sidebar is shown on that edge, the sidebar gets the keyboard, as `s` in window mode does. With `focus_wrap` on, focus wraps first. The sidebar gets the keyboard only when no window is on the far side. The key in the opposite direction gives the keyboard back to the window you came from. A hidden sidebar stays hidden.

With tiling off, `h` and `l` snap the focused window to the left or right half of the screen. `j` and `k` always move focus. The actions are `snap_left`, `snap_right`, `focus_down` and `focus_up` in `[keybindings.layout]`.

In the scrolling layout, left and right move between columns. Up and down move between the windows in one column. With `focus_wrap` on, up and down wrap inside the column. Left and right do not wrap.

## Keys in place of the mouse

- `Shift+F10` or the Menu key opens the menu of the focused pane. It is the menu that a right-click on the pane opens. The action is `open_pane_menu` in `[keybindings.global]`.
- In window mode, `Ctrl+Shift` and an arrow key move a floating window by two columns or one row.
- In window mode, `<` and `>` make a floating window narrower and wider. `{` and `}` make it shorter and taller. These are the keys that resize a tiled pane.
- The move actions are `nudge_window_left`, `nudge_window_right`, `nudge_window_up` and `nudge_window_down` in `[keybindings.layout]`.
- When the rail has the keyboard, the tooltip of the row under the cursor shows, as it does for the mouse.

## Finding a pane

### Pane labels

`Ctrl+B Q` puts a large label on each pane of the workspace. Type a label to
focus that pane. `esc` closes the labels. `backspace` takes back the last key.
`q` also closes, when `q` is not a label key. The action is `display_panes`,
as in tmux.

The labels are digits by default, in the order that `select_window_1` to
`select_window_9` count the panes. Thus label `3` is the pane that `3` selects
in window mode. A minimised pane gets no label. With more panes than keys, a
label has two keys. A key with `Shift` is the same key.

Set the keys in `[panes]`. Letters `a` to `z` and digits are allowed. The keys
that come first go to the first panes.

```toml
[panes]
label_keys = "asdfghjkl"
```

When a pane is zoomed, the zoomed pane shows its label. A list under it
shows the labels of the panes that the zoom hides. A label of a hidden pane
moves the zoom to that pane. A pane that is mostly off the screen, or too
small for its label, is in the same list.

The labels close when the layout changes: a pane opens, closes, moves or
zooms, or the workspace or the session changes. A click or the mouse wheel
also closes them. In multifocus, a label key goes to the labels and
not to the panes.

### The pane navigator

`Ctrl+B /` opens the pane navigator. It shows a tree of sessions, workspaces
and panes on the left, and a preview of the highlighted row on the right. The
sessions on the machines in `[hosts]` are in the tree too. The action is
`choose_tree`, as in tmux.

| Key | What it does |
|---|---|
| `j`, `k`, arrows | Move |
| `l`, `→` | Open a session or a workspace |
| `h`, `←` | Close it, or go to its parent row |
| `space` | Open or close |
| `enter` | Go to the row: the session, the workspace and the pane |
| `/` | Search |
| `v` | Switch between tree, flat, cards and grid |
| `m` | Mark the pane or workspace under the cursor to move, or take the mark off |
| `p` | Move the marked pane or workspace to the row under the cursor |
| `u` | Undo the last move, for the last 20 moves while the navigator is open |
| `r` | Rename the session, workspace or pane under the cursor |
| `x` | Close the session, workspace or pane under the cursor. tuios asks first |
| `.`, right-click | Open a menu with the actions of the row |
| `esc` | Take the mark off, then close the navigator |
| `q` | Close the navigator |

After you rename, move or close a row, the navigator is still open with its
list read again. It is also open after you cancel. Only `enter`, `esc` and
`q` leave it. The actions work on the rows of other sessions and of the
machines in `[hosts]` too. In the menu, press the key at the right of a row to
run it.

The navigator has three boxes. Search is at the top and shows how many panes
match, as `3/7`. Panes is the list. Preview shows the screen of the pane under
the cursor, in the colors of that pane.

A marked pane or workspace can be moved to a pane, a workspace or a session in
the tree, in another session on the same machine too. The navigator uses the daemon verbs `move-window`,
`set-workspace-name` and `set-workspace-order`. Before you press `p`, Preview says where it lands. A pane lands
beside the pane it is moved to, or on the workspace it is moved to, or on the
workspace a session shows. A workspace moved to a session always lands as a new
workspace in the first free slot of that session, with its name and all its
panes together, and the preview says `new workspace` and the room left, as
`3/9 ws`. A session with all its workspaces in use (nine by default) refuses it. A workspace
moved to a workspace of another session merges into it, and the preview says
`merges`. In the same session it is a reorder. A pane that runs on another
machine, or that shows a TML surface, cannot leave its session, and a
workspace that holds one does not move at all. A workspace that a move empties closes up in the daemon and its name goes with it, and `u` gives the workspace its place and name back. Flat, cards, grid and search list
panes only, so they move panes only.

The terminal navigator has four layouts. Tree shows the sessions, their workspaces and their
panes. Flat shows one row for each pane, with its session and workspace. Cards
shows two rows for each pane: the name and the command, then the session, the
workspace and the folder.

Grid shows pane previews side by side. From the default tree, press `v` three times.
Use the arrow keys to select a pane. Press Enter or click the pane to go there.
Each tile shows the workspace number. The grid shows more rows as you move.
Visible previews in this session update when the panes produce output.
Other sessions show the latest capture. Privacy mode hides previews.
Type a search to return to the results list.

`v` changes the layout. Your client keeps the last
layout until it closes. `[panes] navigator_layout` sets the first layout. See
[CONFIGURATION.md](CONFIGURATION.md).

A session name has the color of the session in the sidebar. A dot in front of
a pane shows the state of its agent. After the pane name is the command that
runs in the pane, or the shell when the pane is at its prompt. A pane that has
no name and no title shows its folder as its name. A search shows the matched characters in
the accent color.

Press `/` and type to search all panes. The search reads each pane's name,
title, folder, running command, session and workspace. It also reads the last
40 lines of each screen. A pane that matches only by its screen text shows the
matching line on its row. `esc` stops the search and keeps the results. A
second `esc` clears the search.

To open the navigator ready to type, so `Ctrl+B /` then a name finds a pane,
set this in `config.toml`. `esc` with nothing typed then closes it.

```toml
[panes]
navigator_search = true
```

The current session's panes are read from your client, and the preview of
those panes is live. The other sessions are read when the navigator opens.
Their preview shows the screen as it was then, with its colors. The preview
shows colors and text only. Links, clipboard writes and other control sequences
from a pane do not reach your terminal. A click on a pane goes to it. A
click on a session or a workspace opens or closes it.

`tuios list-windows --all --text 40 --json` prints the same rows for a script.
See [CLI_REFERENCE.md](CLI_REFERENCE.md#tuios-list-windows).

### New task

`Ctrl+B +` opens the task capture sheet from any mode. Write the task: the
first line is the card's title, and the rest, with any image you paste (its
path, or `ctrl+v`), is its prompt. The card goes to the current session.
Under it, `Project` is the repository of the focused pane's folder, by its
origin URL, so the card shows on that repository's board in every session and
on linked machines; the arrows turn it to `None, this session` for a card of
the session only. `Stage` is Todo or Plan first, and `Agent to start` is the
agent `ctrl+enter` starts. With a linked machine, `Machine` says where that
agent starts: `This machine` (the default), `Any machine` (the machine with
the most room, as [Any machine](CLI_REFERENCE.md#any-machine) picks it), or
one linked machine. On another machine the agent's pane holds the card here
over that machine's link back. `tab` steps through them and the
arrows change one. On a client attached to a session on a linked machine
(`tuios attach --host`), the card goes to that session on that machine:
`Project` is read from the focused pane's folder there, `Agent to start`
lists the agents installed there, the agent starts there, and the sheet has
no `Machine`. If the agents there cannot be read, `Agent to start` says
`not known`. If the client moves to another session or machine while the
sheet is open, the next `enter` adds nothing: the sheet reads its choices
again where the client is now, keeps the draft, and says so; check them and
press `enter` again.
`enter` adds the card and closes. `ctrl+enter` adds it and starts the agent on
it, which holds the card from the start; with Plan first it starts in the
agent's own plan mode where it has one. `esc` closes and keeps the draft for
the next open. The action is `prefix_new_task`, and the command palette has it
as "New task".

### Go to anything

`Ctrl+B G` opens the go-to picker. It lists every place you can go in one list: agents, sessions, the workspaces of each session, and panes. The action is `goto_picker`. The command palette has it as "Go to: an agent, session, workspace or pane".

Each row starts with its kind, then says where the place is:

```
agent      claude · payments › 1 › api    needs you: approve Bash ●
session    payments [space: surge]                          3 panes
workspace  payments › 2 · api-tests                          1 pane
pane       payments › 1 › nvim                ~/src/payments
```

A pane of the session you are attached to ends with its working directory, with your home folder as `~`. On a narrow screen the folder is cut in the middle, and it is left out before the name gives way. `current` stays last.

With nothing typed, the first row is the place you were on last, so `Ctrl+B G` and `enter` take you back to where you were. The agents that need you come right after it, the one waiting longest first, then the other places you were on recently, the most recent first, then every agent, session and workspace. Panes are listed once you type something. A session has many panes, and the ones you were just on are already in the recent places.

To go back to the last window only, press `Ctrl+B l`, as in tmux. The action is `last_pane`, and `;` does the same in window mode. The command palette has it as "Go to the last window".

Typed words are a fuzzy search over the names a row shows: the session, the workspace, the pane and its folder, and for an agent its harness and its last message. A `key:value` term narrows the rows instead, and every term has to match. The terms are the selector the agents view takes (`harness:`, `state:`, `needs:you`, `session:`, `group:`, `host:`, `name:`), and three more:

| Term | Keeps |
|---|---|
| `kind:agent`, `kind:session`, `kind:workspace` (or `kind:ws`), `kind:pane` | Rows of that kind |
| `space:NAME` | Rows of the sessions filed under that space |
| `ws:N` | Agents, workspaces and panes on that workspace, by number or name |

A value is a glob, and commas between values mean any of them, as in `kind:session,workspace`. A term that does not fit a row leaves it out: `harness:` keeps only agents, and `ws:` leaves out the sessions. `@`, `#` or `!` at the start of the query is `kind:agent`, `kind:session` or `kind:workspace`. For example, `#space:surge` lists the sessions in the surge space, and `@needs:you` lists the agents that need you.

| Key | What it does |
|---|---|
| The list keys | Move. See [Lists and panels](#lists-and-panels) |
| `enter` | Go there: the session, then the workspace, then the pane |
| `@`, `#`, `!` first | Filter to agents, sessions or workspaces. The picker's hint shows them as `@ # ! filter` |
| `ctrl+u` | Clear the query |
| `esc` | Close the picker |
| `ctrl+r` | Rename the session or workspace on the row. The picker stays open under the rename |
| `ctrl+d` | Delete the session on the row, after a `y`. Never the session you are on |

The keys that opened the old lists open this picker with the filter typed: `Ctrl+B S` on `# ` (the sessions), `Ctrl+B W` on `! session:NAME` (this session's workspaces), and the palette's "All windows" on `kind:pane session:NAME` (this session's panes). With `# NAME` typed and no session called NAME, `enter` makes that session.

Workspaces and panes are listed for the sessions on the machine you are attached to. A session on another machine is listed, and its agents are, and `enter` on it attaches that machine as the rail does. A workspace of a session you are not attached to shows its number, because its name is not sent to your client.

## Neovim pane navigation

The optional [tuios-nvim-navigator](https://github.com/Tim4c/tuios-nvim-navigator)
plugin lets the terminal-mode focus keys move through Neovim splits first. The
feature is off by default. Set `appearance.nvim_navigation = true` to enable
it. At a split edge, TUIOS moves to the adjacent pane instead, or into the
sidebar when the pane is the outermost one on that side. With
`appearance.focus_wrap = true`, TUIOS wraps to the pane on the far side first. The plugin
announces when it is active, so the same keys keep their normal TUIOS behaviour
in shells and other programs.

By default, both projects use `alt+left`, `alt+down`, `alt+up` and
`alt+right`. If either side is customized, its four mappings must match the
`terminal_focus_left`, `focus_down`, `focus_up` and
`terminal_focus_right` bindings in TUIOS.

The plugin uses the private OSC 7777 messages below. They are consumed by
TUIOS and never shown in pane output:

```text
OSC 7777 ; tuios-nvim-navigator ; state ; active BEL
OSC 7777 ; tuios-nvim-navigator ; state ; inactive BEL
OSC 7777 ; tuios-nvim-navigator ; focus ; <direction> BEL
```

`<direction>` is `left`, `down`, `up` or `right`. A custom Neovim integration
may emit the same messages. TUIOS accepts focus requests only from the focused
pane in terminal mode, and only immediately after it forwarded the matching
focus key to that pane. Window-management mode always keeps the focus keys for
TUIOS itself.

## Lists and panels

Every list in the TUI moves the same way: the command palette, the launcher,
the settings page, the agents view, the mailbox, the keybind manager, the theme
editor, the theme, glyph and effect pickers, the layout and machine pickers,
go-to (which also lists the sessions, workspaces and panes), the navigator, the
window picker, the quit and context menus, the dock and rail editors and the
tape manager.

| Keys | What it does |
|---|---|
| `up`, `down`, `ctrl+p`, `ctrl+n` | Move one row. Up on the first row goes to the last, and down on the last to the first |
| `home`, `end` | The first or last row |
| `pgup`, `pgdown` | A page up or down, stopping at the ends |
| `k`, `j`, `g`, `G` | Up, down, first and last, in a list with no filter to type into |
| `ctrl+u` | Clear a typed filter (fixed) |
| `alt+backspace`, `ctrl+w`, `ctrl+backspace` | Delete the word before the caret in a typed filter (fixed). `alt+backspace` is `Option+Backspace` on a Mac whose terminal sends Option as Alt |
| wheel | Scroll the list under the pointer, stopping at the ends (fixed) |

The theme editor and the keybind manager keep a cursor for each of their
tabs. Go to another tab and back, and the cursor is on the row you left. A
filter that changes puts its list back on the first row.

A footer names the move keys as `[keybindings.lists]` binds them: `↑↓` while
the arrows come first (`up/down` with ASCII glyphs), and otherwise the first up
and the first down key, such as `ctrl+k/ctrl+j`. A motion with no key leaves
its hint out.

The word keys take a word the way the shell's `Option+Backspace` does: they skip
the characters at the end that are not part of a word, then take the word. A word
is letters, digits and `_`, and a blank, `/`, `.` or `-` ends one. So
`src/dir1/dir2` becomes `src/dir1/`, then `src/`, then nothing. Every short text
field in tuios takes them, the rename, file and new worktree dialogs among them.

Every short text field also has a caret. `left` and `right` move it a
character; `alt+left`, `ctrl+left` and `alt+b`, and `alt+right`, `ctrl+right`
and `alt+f`, a word; `home` and `ctrl+a`, and `end` and `ctrl+e`, to the start
and the end. `alt+d`, `alt+delete` and `ctrl+delete` delete the word after the
caret, `ctrl+k` cuts from the caret to the end, `ctrl+u` clears the field, and
typed or pasted text goes in at the caret. In a list's filter, and in the help
and settings searches, `left` and `right` keep their own meaning (the section,
the tab or the row's value), and `home` and `end` move the list, so there the
caret moves with the other keys.

The agents view's one-line fields (the selector line, the reason for a reject
and the answer to a prompt) take these keys too, and have more: `ctrl+z`
undoes, `shift` with a move key selects, and a long line wraps in place of
scrolling sideways.

The movement keys are the `[keybindings.lists]` section. Every list in tuios
moves on them: the pickers and dialogs, the review panel, the scrollback
browser's command list, the composer's paste pager, the spawn sheet, and the
explorers behind `tuios keybinds browse`, `tuios config browse` and
`tuios help -i`. The agents view's compare answers with `J` (judge) and `K`
(keep), moves between attempts with left and right, and scrolls with `j` and
`k`; only its page keys come from this section. Each action takes the keys that do it:

| Action | Default keys |
|---|---|
| `list_up` | `up`, `ctrl+p`, `k` |
| `list_down` | `down`, `ctrl+n`, `j` |
| `list_page_up` | `pgup` |
| `list_page_down` | `pgdown` |
| `list_first` | `home`, `g` |
| `list_last` | `end`, `G` |

A key that is a single printable character is a letter key. Only a list with no
filter to type into reads it, because a list with a filter keeps its letters
for the filter. To move on `ctrl+j` and `ctrl+k` as well as the arrows:

```toml
[keybindings.lists]
list_down = ["down", "ctrl+j"]
list_up   = ["up", "ctrl+k"]
```

An action you name replaces its default keys, so the example above gives
`ctrl+n`, `ctrl+p`, `j` and `k` back to the pane or the filter. An action you
leave out keeps its defaults, and `list_page_down = []` unbinds it.

Set `appearance.wrap_lists = false` to stop at the ends instead of wrapping.
The close-session and file confirmations never wrap, so up from Cancel cannot
land on the answer that deletes.

With nothing typed, the command palette lists its commands under category
headers. The headers are not rows: the cursor steps over them. Once you type,
the commands are ranked by how well they match, and each row names its
category in a quiet column on the right.

Type `#` to search actions instead of commands. `#close` lists every action
with "close" in its name, key or description, with the keys it is on today.
Press `Enter` to run the action. The palette closes first, so the action works
on the pane and the mode underneath, as its key would. Press `ctrl+e` to open
the keybind manager on the action, to rebind or unbind it. The footer shows
that key while a `#` search is open.

Some actions work only in their own view, such as a rail, Inbox, mail or copy
mode key. The palette has nothing for them to act on, so `Enter` on one opens
the keybind manager, as `ctrl+e` does.

The prefix menu (which-key) shows the keys after the leader in sections
(Windows, Panes, Sessions, Modes, Menus, Tools, and Agents once an agent has
run), laid out in as many columns as the screen holds. A key marked with `+`
opens a further menu. On a screen too narrow for every column, the
descriptions are cut before any key is left out.

The key hints at the foot of a panel stay on one row. When they do not fit,
they shorten in steps. First, `ctrl+` becomes `^`, `alt+` becomes `M-` and
`shift+` becomes `S-`. Then the least important hints go, one whole hint at a
time. The way out, such as `esc`, stays. Only when the most important hints
still do not fit do their labels go, from the last hint back. A hint is never
cut in the middle of a word.

### The rename dialog

One dialog renames a window, a session and a workspace. It opens holding the current name. Its keys are fixed.

| Keys | What it does |
|---|---|
| `enter` | Save the name |
| `esc` | Cancel |
| `ctrl+u` | Clear the field |
| `alt+backspace`, `ctrl+w`, `ctrl+backspace` | Delete the word before the caret |
| `ctrl+c` | Clear the field, or cancel when it is already empty |

The field has a caret, and takes the caret and word keys every short field
takes (see [Lists and panels](#lists-and-panels)): `home` and `end`, `alt+d`
and the others. A click on the `clear` hint in the dialog's border clears the
field too. In the help's search, `ctrl+u` clears the query.

### Mode keys in the dock

Copy mode, multi copy mode and hints mode show their keys at the right end of
the dock while the mode is open. The keys follow the rule for panel footers
above, so a narrow screen shows fewer keys and never part of one. The main
action and the way out of the mode always show. In hints mode, `?` shows all of
its keys in the help. A message that arrives while a mode is open shows in the
place of the keys until the message goes. The dock component for the keys is
`copy-help`.

An empty list says why it is empty in the middle of the panel, with the one key
worth pressing next under it. A list that is still loading draws nothing for
its first half second, so a fast load never flashes a "reading" line.

## Messages

A message shows at the right end of the dock. A message that is too long
for the dock stops after its last whole word, with `…` and `more`. A word with
no space in it, such as a long path, is cut where the room ends.

- Put the pointer on a message to hold it. It does not go away while the
  pointer is on it. A key press, or the terminal losing focus, ends the hold.
  The hold ends after 60 seconds.
- Put the pointer on a long message to see its first lines above the dock.
- Click a long message to read all of it in the message view. A click on a
  pane's request to set the clipboard allows it.
- Click a short message from a pane to go to that pane.

| Keys | Where | What it does |
|---|---|---|
| `ctrl+b N` | anywhere | Show the last message from a pane, or the last message that was too long for the dock, also after it went from the dock |
| `ctrl+b j` | anywhere | Go to the pane of the newest message. On an agent integration notice, ask to install the integration. On a request for access, open the request |
| `j`, `k`, `up`, `down`, wheel | message view | Scroll one line |
| `ctrl+d`, `ctrl+u`, `space`, `pgdown`, `pgup` | message view | Scroll half a page |
| `g`, `G`, `home`, `end` | message view | Go to the first or last line |
| `y` | message view | Copy the message |
| `enter` | message view | Go to the pane the message came from |
| `esc`, `q` | message view | Close the message view |

The log viewer (`ctrl+b D l`) lists every message the dock showed, and every
warning and error. The entry under the cursor shows wrapped under the list.
Press `enter`, or click an entry, to read it in the message view. `E` copies
the errors and `A` copies the whole log.

## Hints

`Ctrl+B F` puts a short label on each URL, path, hash, address and number in
the focused pane. Type a label to copy the text. Type it with `Shift` to copy
the text and type it into the pane. Type it with `Ctrl` to open a URL or a
path. `?` shows all of the keys of hints mode. `esc` closes. The dock shows
the keys while the labels show. See [HINTS.md](HINTS.md) for the patterns and the
`[hints]` settings. The action is `hints`, so you can bind it to a different
key.

The `hints_all_panes` action puts labels on all panes that the workspace
shows. The focused pane gets the shortest labels. `Shift` and a label types
the text into the focused pane. This action has no default key. Bind it, or
run it from the command palette. Set `hints.all_panes = true` to make
`Ctrl+B F` do the same.

The `open_path_here` action puts labels on the paths and file links of the
focused pane only. A label opens its path with the system app of this
machine. When the pane runs on another machine, tuios copies the file to the
cache here first and opens a read-only copy. A change to the copy does not
go back to the other machine. This action has no default key. Bind it, or
run it from the command palette.

## Hover help

Hover help has no default key. To turn it on or off, run `toggle_hover_help`
from the command palette, or click the `?` control on the dock. To bind a key,
add `toggle_hover_help = ["h"]` to `[keybindings.prefix_mode]`. Hover help
explains one part of the screen at a time. The explanation shows next to that
part, above or below it, with no border. It says what the part is for, what it
can show, the keys that act on it and the `tuios` commands that change it. A
key that cannot act now is greyed out. The action is `toggle_hover_help`.

Move the pointer over a part to explain it. The explanation follows the
pointer, and starts on the part under the pointer. The help keys walk without
the mouse:

| Key | Action | What it does |
|-----|--------|--------------|
| `Ctrl+Alt+Right` | `help_next` | Explain the next component |
| `Ctrl+Alt+Left` | `help_prev` | Explain the previous component |
| `Ctrl+Alt+Down` | `help_deeper` | Go into the component's parts, then to the next part |
| `Ctrl+Alt+Up` | `help_shallower` | Go to the previous part, then out to the component |
| `Ctrl+Alt+PgUp` | `help_scroll_up` | Scroll a long explanation up |
| `Ctrl+Alt+PgDown` | `help_scroll_down` | Scroll a long explanation down |
| `Alt+Shift+H` | `help_keys` | Show every key of the part, and back |

Hover help does not take the keyboard. Every other key, `esc` included, goes
to the pane or to the open panel as usual, and so does a help key while a panel,
hints mode or the leader has the keyboard. While hover help is up, its keys
come before every other binding, so no default help key is one that another
table binds: the shifted arrows still scroll the pane, move by word in copy
mode and reorder the rail. Some host terminals and desktops keep `Ctrl+Alt`
with the arrows for themselves, Ghostty on Linux among them. Bind other keys
there. A click goes to what it lands on. A click on the explanation does
nothing. The wheel scrolls the explanation when
the pointer is over it. The explanation hides while the leader or one of its
menus waits for a key, and comes back on the same part when the menu closes:
moving the pointer under the menu does not change it.

Bind the help keys in `[keybindings.help]`. The explanation's last line shows
the keys you bound.

```toml
[keybindings.help]
help_next = ["ctrl+alt+right", "ctrl+n"]
help_keys = ["alt+shift+k"]
```

`?` still shows the list of all keys.

The dock can carry a `?` control. It is in no default list: add `help` to a
`[dock]` list to draw it. A click on it turns hover help on or off, and it is
lit while hover help is on.

```toml
[dock]
left = ["mode", "workspaces", "trail", "tape", "help"]
```

## Links

`Ctrl+click` on a link opens it. `Shift+click` also opens it, but most
terminals keep `Shift+click` for their own selection. Hover a link to see
where it goes. The label under the pointer shows the real target, also when
the text on the screen is different.

`Ctrl+click` and drag still moves the pane. A link opens only when the
pointer does not move. `appearance.link_click` sets which click opens a
link. See [CONFIGURATION.md](CONFIGURATION.md#opening-links) for the
settings, the opener and a table of terminals.

A pane can address another pane with a `tuios://window/<id>` link, where
`<id>` is the pane's short id from the sidebar or `list-windows`. A plain
`Ctrl+click` there jumps to that pane, and switches to its session first
when the pane is in another session of the same daemon. A
`tuios://window/<id>/close` link asks first: the confirmation names the
pane and only a second click closes it.

## Moving a pane with the mouse

Drag a tiled pane by its title bar, or `Ctrl+click` anywhere in it and drag. In BSP tiling, dropping it on the middle of another pane swaps the two, and dropping it near an edge of another pane splits that pane and puts the dragged pane in the half toward that edge. While the button is down, the place the pane will land is highlighted. See [LAYOUT_MODES.md](LAYOUT_MODES.md#moving-a-pane-with-the-mouse).

## A drag that leaves the pane

A program in a pane can ask TUIOS to keep the mouse after the pointer leaves the pane. A remote desktop viewer that shows one display in each pane uses this. You can then drag a window from the display in one pane to the display in the next pane.

The program turns pointer capture on and off with these private OSC 7731 messages:

```text
OSC 7731 ; tuios-pointer-capture ; on BEL
OSC 7731 ; tuios-pointer-capture ; off BEL
```

While pointer capture is on:

- A drag that starts in the pane goes to that pane until you release the button. The pane keeps the focus for the whole drag.
- While the pane has the focus, it also gets pointer motion without a button over the rest of the screen.
- Outside the pane, the reports use the SGR form (mode 1006), in pixels when the program uses mode 1016. The positions continue past the pane edge, so they can be below 1 or larger than the pane.

Leaving the alternate screen turns pointer capture off. A program that does not send the message gets the same mouse reports as before.

## Scratch terminal

`Ctrl+B g` shows the scratch terminal, a small layout of panes in a box over
the current layout. Press it again to hide the box. The shells keep running
between shows. Inside the box the window keys act on its panes: split, move
the focus, resize, swap, zoom and close. The key works from inside the box.
The action is `toggle_scratch`, and `[scratch]` sets the size of the box. See
[SESSIONS.md](SESSIONS.md#the-scratch-terminal). To add more scratch terminals
on keys of their own, see [Command keys](#command-keys).

A command in the scratch terminal that focuses another pane, such as
`tuios new-window`, hides the box. The keyboard stays in terminal mode, so you
can type in the new pane at once.

## Command line

`Ctrl+B :` opens the command line, as `prefix :` does in tmux. It is the
command palette with `:` typed. Type a tuios command after the `:`, without
`tuios`, and press `Enter`. The command runs in this session, as if you ran
it in a shell outside every pane:

```text
:new-window mon -- htop
:new-window logs -- tail -f /var/log/syslog
:new-window build --workspace 2
```

- Quotes and backslashes group words as in a shell. Nothing else is expanded:
  `$HOME`, `~` and `*` stay as you typed them.
- A new window takes the focus, and the keyboard stays in the mode it was in.
  Add `--no-focus` to keep the focus where it is.
- The dock shows the first line of the output. When the command fails, the dock
  shows the error.
- With nothing typed after the `:`, the list shows the commands you ran, the
  newest first. Type to filter them.
- A command that does not end in 30 seconds is stopped.
- The command line runs only in a session on this machine.

The action is `command_line`. The command palette has it as "Run a tuios
command".

## New worktree

`Ctrl+B U` makes a worktree of the repository of the focused pane's folder.
A small dialog asks for the branch name. `tab` moves to the session name.
Leave the session name empty to use the name the dialog shows. `enter` makes a
new branch in a new worktree and a session in it. The session is grouped under
its repository in the sidebar, and tuios switches to it. This is what
`tuios worktree new` does. `esc` closes the dialog.

If the focused pane is not in a git repository, a message says so. The action
is `new_worktree`, and the command palette has it too. A right-click on a
session or a repository in the sidebar opens the same dialog.

## Session note

`Ctrl+B I` opens a one-line editor with the note of the session. A note says
what the session is for or what comes next. `enter` saves the note. An empty
note removes it. `esc` closes the editor. The action is `set_note`. The command
palette and the menu of a session row in the sidebar have it too.

The dock shows the note when you attach or switch to the session. See
[SESSIONS.md](SESSIONS.md#return-notes).

## Picture in picture

`p` in window mode pins the focused pane as the picture-in-picture view, a
small live copy of the pane in a corner of the screen. Press `p` again, on any
pane, to unpin it. A click on the view focuses the pane. The action is
`toggle_pip`, and `[pip]` sets the size and the corner. See
[SESSIONS.md](SESSIONS.md#picture-in-picture).

## Rail pane

`P` in window mode gives the keyboard to the pane in the rail's pane section.
`alt+esc` gives it back. The action is `focus_rail_pane`. See
[CONFIGURATION.md](CONFIGURATION.md#the-rails-pane-section).

## Spotlight

`B` in window mode turns the spotlight on and off. The spotlight dims the
screen outside a circle around the pointer. `Ctrl+B B` turns it on and off in
any mode.

While the spotlight is on, the dock shows a Spotlight chip with the key that
turns it off:

| Where | Turn off the spotlight |
| --- | --- |
| Window mode | `Esc` |
| Terminal mode | `Ctrl+B B` |
| Any mode | Click the Spotlight chip in the dock |

In terminal mode `Esc` goes to the program in the pane, so vim and other
programs get it. An open dialog, menu or popup closes before `Esc` turns the
spotlight off. The actions are `toggle_spotlight` and
`toggle_spotlight`, and `[spotlight]` sets the size and the dimming.
The key was `b` in earlier versions.

## Pick a path

`Alt+;` in terminal mode opens the path picker at the cursor of the focused
pane. `Ctrl+B .` opens it too. The picker lists the folder that the shell in
the pane is in. Folders come first, then files. Type to filter the names.
Press `Enter` to type the path of the selected name at the cursor.
tuios quotes the path for the shell in the pane, by the same rules as a drag
from the sidebar. See [Drag a file into a pane](#drag-a-file-into-a-pane).

| Key | What it does |
| --- | --- |
| Text | Filter the names |
| `Up`, `Down`, `Ctrl+P`, `Ctrl+N` | Move the selection |
| `Tab` | Open the selected folder. On a file, complete the name |
| `Shift+Tab`, `Backspace` with no filter text | Go up one folder |
| `/` at the start | Start an absolute path |
| `~/` at the start | Start a path in the home folder |
| `Enter` | Type the path and close the picker |
| `Alt+H` | Show or hide the hidden files |
| `Esc` | Close the picker and type nothing |

The filter line shows the path that you built, for example `src/app/`. A
click on a name types its path. The mouse wheel moves the selection.

The path is relative to the folder of the pane. A path that starts with `/`
or `~/` stays absolute. tuios puts a path with a space or a special character
in quotes. When the program in the pane turned on bracketed paste, tuios
sends the path as a paste. Else it types the path.

The picker works in a pane on another machine. The daemon on that machine
lists the folder, with the same read rules as the sidebar's files section.
When the shell in the pane runs ssh to another machine, the picker does not
open.

The action is `pick_path`. `path_picker.show_hidden = true` shows the hidden
files when the picker opens. The default is `false`.

## Calm mode

`Ctrl+B Z` turns calm mode on and off. Use it to keep your attention on one
task. While calm mode is on:

- Nothing moves. Window slides, panel fades, the working-agent shimmer and the
  copy sweep stop. Your `appearance.motion` level does not change.
- Nothing blinks. The cursor is steady.
- Messages from panes, agents and mail do not show in the dock. The log keeps
  them. An agent that needs you still shows its message, and so do warnings
  and errors.
- The dock tabs do not mark output on other workspaces. The bell mark stays.

The dock shows `calm` while it is on. `calm 3` means that 3 messages are in
the log. When you turn calm mode off, tuios tells you how many messages came
in. The action is `toggle_calm`. To keep calm mode on after a restart, set
`appearance.calm = true`. See [CONFIGURATION.md](CONFIGURATION.md#calm-mode).

## Paste an image

`Ctrl+B V` pastes the image on your clipboard into the focused pane. tuios
saves the image to a file on the machine where the pane runs. Then it pastes
the path of that file into the pane. The pane can run on this machine or on a
host. Claude Code, Codex and other agents read an image from a path in the
prompt. The action is `paste_image`, and the command palette has it too.

The paste binding also pastes an image. `terminal_paste_host` in
`[keybindings.terminal_mode]` is bound to `Ctrl+Shift+V`, `Super+V`,
`Shift+Super+V` and the middle mouse button by default. The middle button
pastes from the clipboard, not from the primary selection. A program that uses
the mouse gets the middle button instead. `paste_clipboard` runs
the same operation outside terminal mode. When the clipboard holds an image
and no text, the paste binding pastes the image. When the clipboard holds text,
it pastes the text. Some terminals send an empty paste when the clipboard holds
only an image. tuios then pastes the image.

A browser can put a link or text beside a copied image. The paste key then
pastes the text. `Ctrl+B V` always pastes the image.

The paste key waits at most 0.3 seconds for the list of clipboard types. When
the clipboard tool is slower, or cannot list the clipboard, the paste key
pastes text. It then does not ask the tool again until tuios restarts.

`Ctrl+V` alone goes to the program in the pane. Claude Code reads the
clipboard on `Ctrl+V` itself, and that only works in a pane on this machine.
For a pane on a host, use `Ctrl+B V`.

tuios reads the image with the clipboard tool of your system:

| System | Tool |
| --- | --- |
| Linux, Wayland | `wl-paste` from wl-clipboard |
| Linux, X11 | `xclip`. `xsel` cannot read an image. |
| macOS | `osascript`, or `pngpaste` when it is installed |
| Windows | PowerShell |
| WSL | `powershell.exe`, which reads the Windows clipboard. WSLg's `wl-paste` and `xclip` see no image copied on Windows. |

The file is a PNG, JPEG, GIF, WebP, BMP, TIFF or HEIC image of 8 MB or less. Only
you can read it. tuios deletes it after one hour, or when the daemon stops.
The file is in the `paste` folder next to the tuios socket. The folder keeps
at most 50 images and 100 MB. When it is full, tuios deletes the oldest image.
If the `paste` folder is a symbolic link, tuios does not paste.

### A pane on another machine

A pane can run on another machine in three ways. In each, tuios writes the
image on that machine:

- A session on a host, attached with `tuios attach --host NAME`. The daemon on
  the host writes the file.
- A window on a host in a session of this machine. The daemon on the host
  writes the file.
- A pane of this machine that runs `ssh` or `mosh` to another machine, such
  as `ssh build` or `ssh -t build tmux`. tuios reads the ssh command line from
  the process. It resolves that line and each `[hosts]` entry with `ssh -G`.
  It compares the host name, the user, the port and the jump hosts. When
  exactly one entry is the same, tuios copies the image to the drop folder of
  that host and pastes the path there.

The other machine must allow `files` from this machine. If it does not, tuios
pastes nothing and shows the line to add to the config on that machine.

tuios pastes nothing in an ssh pane in these cases. A message says why.

- No `[hosts]` entry is the machine of the ssh command. Add the machine with
  `tuios hosts add NAME ADDR`.
- More than one `[hosts]` entry is that machine. Keep one of them.
- tuios cannot read the ssh command line, for example because it has `-F` or
  `-o ProxyCommand`.
- The shell over there reports a folder on another `[hosts]` machine: the pane
  runs ssh inside ssh. Paste the image in a pane on that machine.

An ssh tunnel (`ssh -N`, or `-f`, `-n` or `-W` without `-t`) does not read
what you type. tuios saves the image on this machine for it. So does a pane
that only reports a folder on another machine and runs no ssh.

tuios does not read the clipboard in these cases:

- The client runs in a browser. Save the image to a file and paste the path.
- The client runs on another machine through `tuios ssh`.
- The client runs inside ssh. The clipboard there is the other machine's.
  An X display that `ssh -X` forwards is the exception: tuios reads it.
- The paste comes from `send-keys`.

## Command keys

A `[[keybindings.command]]` entry binds a key to a command that you write.

```toml
[[keybindings.command]]
key = "prefix+alt+g"
type = "scratch"
command = "lazygit"
description = "Lazygit"
width = "80%"
height = "80%"
```

- `key` is the key that runs the command. A key that starts with `prefix+`
  works after the leader (`Ctrl+B`). Any other key works in window mode and
  in terminal mode.
- `type` is one of these:
  - `scratch`: a scratch terminal of its own. The key shows it and hides it,
    as `Ctrl+B g` does for the built-in one. Each entry has its own layout:
    you can split it. One scratch terminal is on the screen at a time. When
    the command exits, its pane closes. When no pane is left, the next press
    starts the command again. With no `command`, the first pane runs your
    shell.
  - `popup`: a popup that closes when the command exits. This is the default.
  - `pane`: a new pane in the layout, next to the focused pane. It closes when
    the command exits.
  - `shell`: the command runs with no window. You do not see its output. When
    the command fails, the dock shows a message.
  - `plugin_action`: the command is the id of a herdr plugin action, for
    example `example.layout.apply`. The daemon runs the action. The plugin
    must be enabled. When no plugin has the action, tuios shows a config
    problem. This works only in a daemon session on this machine. See
    [plugins](PLUGINS.md).
- `command` runs with `sh -c`, so you can write pipes and quotes. It starts in
  the folder of the focused pane.
- `description` is the name in the command palette and in
  `tuios keybinds list`. It is optional.
- `name` keeps a scratch terminal under a fixed name. It is optional. Without it,
  tuios makes the name from the description or the command. tuios uses only
  the first 40 characters, so two entries can get the same name. tuios then
  ignores the second entry, and `tuios keybinds doctor` shows it. Give one of
  the two entries a `name`.
- `width` and `height` set the size of a scratch or popup entry, in cells
  (`100`) or percent (`80%`). The default is `80%`.

The command gets these variables:

| Variable | Value |
|---|---|
| `TUIOS_SESSION` | The session in which you pressed the key |
| `TUIOS_SOCKET` | The socket of the daemon |
| `TUIOS_ACTIVE_PANE_ID` | The pane that had the focus |
| `TUIOS_ACTIVE_PANE_CWD` | The folder in which the command starts |

A command key never takes a key from a tuios action or from the leader key.
When the key is taken, `tuios keybinds doctor` shows the entry as dead. When
two entries have the same key, the first entry in `config.toml` runs, and the
doctor shows the other as dead. To move an entry to a different key, edit its
`key` in `config.toml`. The command palette lists each entry, and
`tuios keybinds list` shows them under Commands.

A key with no modifier and no `prefix+`, for example `g`, works in terminal
mode too. It takes that letter from every pane, so tuios shows a warning. Use
`prefix+g` or a key with a modifier, for example `alt+g`.

When a scratch command stops in its first moments, for example because the
program is not installed, the dock shows its exit code. The next press starts
it again. tuios does not start it again by itself.

The command and the palette row of an entry change when you save
`config.toml`. A changed key works at the next key press, as for the other
keybindings. When you remove or rename an entry, or change the description of
an entry that has no `name`, the panes of its scratch terminal close at the
next reload. The
dock shows a message.

In a session on a different machine, a `scratch`, `popup` or `pane` entry runs
on the machine of the session. The command runs as the user of that machine,
in the folder of the focused pane on that machine. A `~` in the command is the
home folder on that machine. A `popup` or `scratch` entry there needs `"open"`
in the `allow` list of that machine's `[hosts]` table for your machine. Without
it, the dock shows a message that names the table to change. A `shell` entry
runs on the machine that runs the tuios client.

Only a key press or the command palette runs a command key. A change to
`config.toml` does not run a command. A pane that has the respond grant can
press keys as you through `run-command`. It can press a command key, also from
a session on a different machine, and a `shell` entry then runs on this
machine. Give the respond grant only to a pane that you trust.

### Recipes

These are command keys for common tasks. Copy an entry into `config.toml` and
change the key to taste. Run `tuios keybinds doctor` after you add one, to
check the key is free.

**Per-session notes.** This scratch entry opens `$EDITOR` on a notes file
named after the session, and makes the notes folder first. It falls back to
`vi` when `$EDITOR` is not set.

```toml
[[keybindings.command]]
key = "prefix+alt+n"
type = "scratch"
command = "mkdir -p ~/notes && ${EDITOR:-vi} ~/notes/$TUIOS_SESSION.md"
description = "Session notes"
```

**Browser pane.** This scratch entry opens a page in terminal-browser. It
needs terminal-browser installed, and a terminal with kitty graphics.

```toml
[[keybindings.command]]
key = "prefix+alt+b"
type = "scratch"
command = "terminal-browser open https://example.com"
description = "Browser"
```

**lazygit.** This is the example at the top of this section. It opens lazygit
in the focused pane's folder.

```toml
[[keybindings.command]]
key = "prefix+alt+g"
type = "scratch"
command = "lazygit"
description = "Lazygit"
width = "80%"
height = "80%"
```

**Pick a file into the focused pane.** This popup runs `fzf` and types the
pick into the pane you came from, with
[`tuios send-text`](CLI_REFERENCE.md#tuios-send-text) and the pane id from
`TUIOS_ACTIVE_PANE_ID`.

```toml
[[keybindings.command]]
key = "prefix+alt+p"
type = "popup"
command = "tuios send-text -w \"$TUIOS_ACTIVE_PANE_ID\" \"$(fzf)\""
description = "Pick a file"
```

**Open a project.** This popup runs `fzf` over the folders in `~/dev` and
switches to the session of the folder you pick. When the session does not
exist, [`tuios switch-session`](CLI_REFERENCE.md#tuios-switch-session) makes
it in that folder. See [Sessionizer](SESSIONS.md#sessionizer).

```toml
[[keybindings.command]]
key = "prefix+alt+s"
type = "popup"
command = 'dir=$(find ~/dev -mindepth 1 -maxdepth 1 -type d | fzf) && tuios switch-session --create --cwd "$dir" "$(basename "$dir")"'
description = "Open a project"
```

**Copy the pane's folder.** This shell entry copies the focused pane's folder
to the clipboard. It tries `pbcopy`, then `wl-copy`, then `xclip`, and uses the
first one it finds.

```toml
[[keybindings.command]]
key = "prefix+alt+y"
type = "shell"
command = "printf %s \"$TUIOS_ACTIVE_PANE_CWD\" | (pbcopy || wl-copy || xclip -selection clipboard)"
description = "Copy pane folder"
```

## Your actions

An `[[actions]]` entry in config.toml is an action of your own, `user:NAME`.
A key, a menu row or `tuios actions run` runs it on the focused pane. It runs
one of three things:

| Field | Runs |
|---|---|
| `action = "new_window"` | A built-in action, as its key does |
| `run = ["code", "{pane.cwd}"]` with `in` | A program and its arguments, in a `popup` (the default), a `pane`, a `scratch` pane, or `silent`ly |
| `plugin = "id.action"` | A plugin action |

```toml
[[actions]]
name = "open-in-editor"
label = "Open the folder in the editor"
key = "prefix+alt+e"
run = ["code", "{pane.cwd}"]
in = "silent"
```

`key` is written as a [command key](#command-keys): `prefix+` puts it after the
leader, and any other key acts in window and terminal mode. You can also bind
`user:NAME` in any `[keybindings.*]` table.

A placeholder fills one argument from the focused pane: `{pane.id}`,
`{pane.cwd}`, `{pane.title}`, `{pane.program}`, `{session}`, `{workspace}`,
`{selection}` and `{host}`. Its text goes into the argument as it is. No shell
reads it, and a placeholder in it is not filled again, so a title such as
`$(rm -rf ~)` is only text. When you write a shell into `run`, tuios refuses a
placeholder inside the shell's script: put it after the script and read it as
`$1`.

```toml
[[actions]]
name = "save-title"
run = ["/bin/sh", "-c", "printf '%s\\n' \"$1\" >> ~/titles.txt", "save-title", "{pane.title}"]
in = "silent"
```

#### Arguments and questions

A `run` action can take arguments. Each one has a name, which is also a
placeholder, a type and an optional default. An `ask` step asks you for a
value in the palette when nobody gave it.

```toml
[[actions]]
name = "deploy"
key = "prefix+alt+d"
run = ["./deploy.sh", "{env}", "--replicas", "{replicas}"]
in = "silent"
args = [{ name = "replicas", type = "number", default = 2 }]
ask = [{ name = "env", kind = "pick", title = "Deploy to?", items = ["staging", "prod=Production"] }]
```

| Field | Is |
|---|---|
| `args` | The arguments: `name`, `type` (`string`, `number` or `bool`, default `string`) and `default` |
| `ask` | The questions: `name`, `kind` (`input` for a text field, the default, or `pick` for a list), `title`, `placeholder`, `items` and `allow_other` |

A pick item is `"id"` or `"id=title"`. The id is the value. A value comes
from `tuios actions run NAME key=value` first, then from the question, then
from the default. tuios checks each value against its type. When an argument
has no value, the action does not run, and the message names the argument.
When you press Esc at a question, the action does not run.

A command runs where a command key does: a popup, a pane and a scratch pane on
the session's machine, a silent command on this one. It has the command key
variables too (`TUIOS_SESSION`, `TUIOS_ACTIVE_PANE_ID` and the others).

A `[[keybindings.command]]` entry is an action of this kind as well:
`user:NAME` runs the command entry called NAME when no `[[actions]]` entry has
that name.

tuios reads user actions from the configuration files.
`tuios set-config` cannot add or change an action. From inside a pane, `tuios actions run`
of a `run` action or a command key entry needs no respond grant. A built-in
or plugin action needs the respond grant. A `silent` action or a `shell`
entry needs it when the client is on a different machine, because the command
then runs on that machine.

`tuios actions list` lists your actions, `tuios actions list NAME` shows one
(and why tuios ignores it, when it does), and `tuios actions run NAME --dry-run` prints the arguments it would
run, with the placeholders filled ([CLI_REFERENCE.md](CLI_REFERENCE.md#tuios-actions)).
A mistake in an entry is a warning, and tuios ignores that entry.

### Your menus

A menu is a `[menus.NAME]` table: a title and a list of rows. One menu shows
two ways. `open_menu:NAME` on a key opens it as a which-key panel of the rows
that have a `key` ([Menus nested under the leader](#menus-nested-under-the-leader)).
In a right-click menu, an arrow marks a row that opens a submenu.
The submenu opens on the right. If space is limited, it opens on the left.
If neither side has room, it replaces the parent menu until you go back.
You can open up to eight levels of submenus.

- Hover over the row or click it to open the submenu.
- Press Up or Down to select a row.
- Press Right or Enter to open a submenu.
- Press Left or Esc to go back one level.
- Click outside the menus to close them all.

Choose **Split right** or **Split down** directly from the pane menu.
The menu shows the key for each direction.
**Accent color** offers common colors and the full color picker.
**Move to** lists each occupied workspace and its pane count.
Select **New workspace** to move the pane to the first free workspace.

The target names are reserved: `pane`, `selection`, `desktop`, `dock`,
`dock_item`, `workspace`, `session`, `repo`, `machine` and `file` are the
right-click menus tuios ships. Their table changes the shipped rows. You do
not copy them.

```toml
[menus.pane]
add = ["user:open-in-editor", { menu = "tools" }]
after = "toggle_zoom"
remove = ["screenshot_window"]

[menus.tools]
title = "Tools"
items = ["user:deploy", "---", "new_window"]
```

| Key | Does |
|---|---|
| `add` | Puts the rows after the row whose action is `after`, or at the end |
| `remove` | Removes the rows with these actions |
| `items` | Replaces all the rows (the rows of any other menu) |
| `title` | Heads a menu that is not a target's |
| `sticky` | Keeps the which-key panel open after a key runs |

A row is an action name, `"---"` for a separator, or a table:

| Row key | Is |
|---|---|
| `action` or `menu` | What the row runs: an action, or the menu `NAME` (`open_menu:NAME`) |
| `key` | The key in the which-key panel, or a list of keys |
| `label` | The row's text, in the place of the action's |
| `when` | Shows the row only while the focused pane matches (see below) |

A submenu row acts on the target of the first menu. A shipped action keeps
its label and its state (a dimmed row stays dimmed). Another built-in action
shows its description. A key on a target's row is not read: a target's menu
opens on its target.

A `user:NAME` row shows only on the targets in the action's `targets` (a pane
when it has none), and only while its `when` matches the focused pane:

```toml
[[actions]]
name = "explain-error"
targets = ["pane", "selection"]
when = { agent_state = ["idle", "done"], program = "claude" }
action = "copy_selection"
```

`when` reads `agent_state`, `harness`, `program`, `host` and `has_selection`
(`"true"` or `"false"`). Each value is a string or a list of strings, and the
fact must equal one of them. A row's own `when` works the same way, in a
right-click menu. The which-key panel shows every row that has a key.

## Master-stack layout

The layout prefix (`Ctrl+B L`) has keys for the master-stack layout. They act
on the workspace on screen.

| Keys | Action | What it does |
|---|---|---|
| `Ctrl+B L o` | `cycle_master_position` | Move the master panes to the next side: left, right, top, bottom, center |
| `Ctrl+B L Enter` | `swap_with_master` | Swap the focused pane with the master pane |
| `Ctrl+B L m` | `focus_master` | Focus the master pane |
| `Ctrl+B L i` | `add_master` | Make one more pane a master pane |
| `Ctrl+B L d` | `remove_master` | Make one pane fewer a master pane |
| `Ctrl+B =`, or `=` in window mode | `equalize_splits`, `equalize_splits` | Give the master panes and the stack their default sizes again |

The resize keys move the divider between the master panes and the stack. With
the master on the left, the right or in the center, the width keys move it,
such as `<` and `>` in window mode. With the master at the top or the bottom,
the height keys move it. The workspace keeps the new size.

`set_master_position_left`, `set_master_position_right`,
`set_master_position_top`, `set_master_position_bottom` and
`set_master_position_center` have no default key. To bind one, add it to a
section:

```toml
[keybindings.layout_prefix]
set_master_position_center = ["c"]
```

See [LAYOUT_MODES.md](LAYOUT_MODES.md#master-stack-layout).

## Ask before a pane closes

`x` in window mode (`close_window`), `Ctrl+B x` (`close_window`), the
pane menu's `Close pane` and the close control in the title bar close the pane
at once. To get a question first, set `appearance.confirm_close`:

```toml
[appearance]
confirm_close = "busy"   # never (default), busy or always
```

- `never` closes at once. This is the default.
- `busy` asks when the pane runs something besides its shell, such as an
  agent, an editor or a long job. A pane at its shell prompt closes at once.
- `always` asks for every pane.

The dialog names the pane. `Cancel` is the default row. Go down to
`Close pane` and press `Enter` to close it, or press `Esc` to keep it.
`tuios close-window` and the other commands never ask.

## Focus only

`Ctrl+B m f` (`minimize_prefix_focus_only`, in the `minimize_prefix` section)
minimizes every other pane on the workspace and keeps the focused pane. Press
it again to restore the panes it minimized. A pane that you minimized before
the first press stays minimized. A pane that you restored or closed in between
is skipped. The command palette has the entry "Focus only". Scratch panes and
popups are not minimized.

## Close every pane on a workspace

The `close_workspace` action closes every pane on the current workspace. It is
the same as tmux `kill-window`. Use it to close the panes that `tuios xpanes`
opened. The action has no default key. The command palette has the entry
"Close workspace". To bind it, add it to a section. This example uses
`Ctrl+B Alt+X`, because `Ctrl+B X` closes the session:

```toml
[keybindings.prefix_mode]
close_workspace = ["alt+x"]
```

The action asks first. The dialog names the workspace and shows how many panes
close and how many agents are in them. `Cancel` is the default row. Scratch
panes stay open.

Right-click a workspace tab in the dock to close that workspace, whether or not
it is the one on screen. The tab's menu has the rows `Switch to`, `Rename` and
`Close`. `Close` is the same `close_workspace` action as the key and the palette
entry, with the same dialog, but it acts on the tab's workspace instead of the
current one. It is dimmed when the workspace has no pane to close. Closing a
workspace that is not on screen leaves the view where it is.

When the closed workspace is not on screen, or when tuios goes back from it,
the workspaces above it move down one, so the numbers follow the positions.
See [CONFIGURATION.md](CONFIGURATION.md#workspace-numbers).

`tuios close-workspace` does the same from a shell. See
[CLI_REFERENCE.md](CLI_REFERENCE.md#tuios-close-workspace).

## Restart the daemon

The `restart_daemon` action stops the daemon and starts it again with the
newest tuios installed. Use it after an update. The action has no default key.
The command palette has the entry "Restart the daemon". These open it too:

- The notice that says the daemon and this window run different versions,
  for example "The daemon runs 0.10.0. ctrl+b j restarts it." Click it, or
  press the key it names. Press `esc` to put it off until the next start.
- The row "Restart the daemon" at the top of the Daemon tab in the settings.
- The rail's menu for this machine.

A dialog shows the daemon's version now and after the restart, and this
window's version when it moves too. It lists the programs that stop, by pane
and session, and what comes back, with the agents that can resume. The text
is the text `tuios restart-server` prints. Press `r` to restart, or `esc` to cancel. A click on a row
does the same. When the list is taller than the screen, it scrolls and the
answers stay at the bottom. Use `PgUp`, `PgDn`, `Home`, `End` or the wheel. The dialog then shows each step: stop the daemon, start the new
one, attach again. tuios then starts again on the new build, in the same
session, and says "The daemon restarted on 0.10.2. Your session is back."

Other clients attached to the daemon wait up to 15 seconds for the new one.
They then attach to their session again by themselves and say "The daemon
restarted. tuios reattached." While they wait, the dock says "Waiting for the
daemon. Keys are not sent." With the dock hidden, the middle of the screen
says it. Keys typed then are not sent to the panes.

A live upgrade (`tuios daemon upgrade`) drops the clients the same way, and
they wait for the new image and attach again by themselves, saying "The
daemon was upgraded. tuios reattached." When the new image is a newer
build, the client runs that build instead, on the same terminal and session.
The screen stays as it is, and tuios keeps the keys you type for a maximum of
10 seconds. It sends them to the pane you typed in. If that pane is not on the
screen after the upgrade, tuios drops them and says "The text you typed was not
sent." A window that shows a session of another machine does the same when its
own machine is upgraded.
A client whose build speaks another wire protocol than the new image and is
not older than it exits instead and says how to attach again.

When a step fails, the dialog says what happened and what to do next. When
a program started or stopped after you agreed, the restart does not run, and
the dialog asks you to read the new list. When your session did not come
back, tuios does not attach to it: the dialog says so and points to
`tuios resurrect`. When
the daemon did not start, the row is "Quit tuios", and tuios prints the same
words when it quits. To bind the action:

```toml
[keybindings.prefix_mode]
restart_daemon = ["alt+r"]
```

`tuios restart-server` does the same from a shell. See
[CLI_REFERENCE.md](CLI_REFERENCE.md#tuios-restart-server).

## Move a pane to another workspace

Three default key sets go to workspace N or send the focused pane there. They
work in window mode and in terminal mode.

| Action | macOS | Linux and other | What it does |
| --- | --- | --- | --- |
| `switch_workspace_1` to `switch_workspace_9` | `opt+N` | `alt+N` | Shows workspace N. |
| `move_and_follow_1` to `move_and_follow_9` | `opt+shift+N` | `alt+shift+N` | Sends the focused pane to workspace N and shows workspace N. |
| `send_to_workspace_1` to `send_to_workspace_9` | `ctrl+opt+N` | `ctrl+alt+N` | Sends the focused pane to workspace N and stays on this workspace. Focus goes to another pane here. |

`send_to_workspace_N` needs a terminal that reports Ctrl and Alt with a digit.
A legacy terminal sends `ctrl+alt+N` as `alt+N`, or as a control character for
most digits. The Kitty keyboard protocol reports the key, and so does xterm's
modifyOtherKeys. Ghostty, kitty, WezTerm and foot speak the Kitty protocol. In
another terminal, bind the action to a key the terminal can send:

```toml
[keybindings.workspaces]
send_to_workspace_2 = ["alt+w"]
```

Your `config.toml` may already bind `ctrl+alt+N` to another action in window
mode. Then that binding keeps the key, and `send_to_workspace_N` has none.
`tuios keybinds doctor` lists it.

Windows sends AltGr as Ctrl+Alt. A character typed with AltGr, such as `€` on a
UK keyboard, still reaches the pane and does not move it.

## Cycle through workspaces

The `next_workspace` and `prev_workspace` actions go to the next or the
previous workspace that has panes, and wrap at the end. They skip a workspace
with no panes, so with `workspaces.new_window_when_empty` on they do not open
a pane on each empty workspace. When no other workspace has panes, they do
nothing. The actions have no default key. The command palette has the entries
"Next workspace" and "Previous workspace". To bind them:

```toml
[keybindings.workspaces]
next_workspace = ["alt+y"]
prev_workspace = ["alt+u"]
```

## Cycle through machines

The `next_host` and `prev_host` actions go to a session on the next or the
previous machine. The order is the order of the machine groups in the rail.
This machine is first, then the machines of the `[hosts]` table. The actions
wrap at the end. They skip a machine whose link is not up and a machine with
no session.

On each machine, they go to the session you last showed on that machine. If
you have not been on that machine, or that session is gone, they go to the
session that is attached there. If no session is attached, they go to the first
session in the rail. With no other machine, they show "No other machines".

The actions have no default key. The command palette has the entries "Next
machine" and "Previous machine". To bind them:

```toml
[keybindings.window_management]
next_host = ["alt+."]
prev_host = ["alt+,"]
```

Like `next_session`, a chord with Alt or Ctrl also works in terminal mode.

## Actions for a tmux-style keymap

These actions have no default key. Bind them in any
section where you want them.

| Action | What it does |
| --- | --- |
| `mark_pane` | Marks the focused pane, or clears the mark when it is the marked one. The marked pane shows `[marked]` in its title bar. |
| `join_marked_left`, `join_marked_right`, `join_marked_up`, `join_marked_down` | Moves the marked pane next to the focused one, on that side, from this workspace or another. Needs BSP tiling. |
| `resize_pane_left_5`, `resize_pane_right_5`, `resize_pane_up_5`, `resize_pane_down_5` | Moves the focused pane's edge by 5 cells. The `_20` actions move it by 20. Under the leader, the key repeats without a second leader press, as tmux `bind -r` does. |
| `move_divider_left_5`, `move_divider_right_5`, `move_divider_up_5`, `move_divider_down_5` | Moves the divider on that side of the focused pane by 5 cells in the direction of the key, as tmux `resize-pane -L`, `-R`, `-U` and `-D` do. A pane at the screen edge moves its other divider. The `_20` actions move it by 20. The keys repeat under the leader. |
| `new_workspace` | Goes to the first workspace with no pane, the one the dock's `+` button opens, and opens a pane there. On an empty workspace past the last one in use, that workspace is the new one: it stays there and opens the pane there. |
| `last_workspace` | Goes back to the workspace you were on before this one, as tmux `last-window` does. Press it again to go back and forth. |
| `break_pane` | Moves the focused pane to the first workspace with no pane and goes with it, as tmux `break-pane` does. |
| `last_session` | Goes back to the session you were on before this one, as tmux `switch-client -l` does. |
| `send_prefix` | Sends the leader key to the program in the focused pane, as pressing the leader two times in terminal mode does. Use it for screen's `C-a a`, or for a tmux in the pane. |
| `move_workspace_left`, `move_workspace_right` | Swaps this workspace with the one before or after it, and follows it. The two workspaces trade numbers, so the moved one answers to its new number. |
| `cycle_layout` | Cycles BSP, master-stack and scrolling. |
| `reload_config` | Reads `config.toml` again, as the "Reload config" palette row does. |
| `toggle_mouse` | Stops asking the terminal for mouse reports, so the terminal selects text itself. Run it again to turn the mouse back on. The setting lasts until you quit. |

For tmux's synchronize-panes, bind `toggle_multifocus_all`. It puts every pane
on the workspace in the multifocus set, so typing goes to all of them. See
[LAYOUT_MODES.md](LAYOUT_MODES.md#multifocus).

```toml
[keybindings.window_prefix]
mark_pane = ["M"]
join_marked_right = ["j"]
```

## Menus nested under the leader

A key in a prefix menu can open a menu of your own, so a keymap can nest as
deep as a tmux which-key tree. You declare the menu ([Your menus](#your-menus)),
give its rows a `key`, then bind the action `open_menu:NAME` to the key that
opens it. tuios has no menus of this kind until you declare one, and it binds
no new key for them.

```toml
[keybindings.window_prefix]
"open_menu:split" = ["s"]

[menus.split]
title = "Split"
items = [
  { action = "split_vertical", key = "y" },
  { action = "split_horizontal", key = "x" },
  { menu = "resize", key = "R" },
]

[menus.resize]
title = "Resize"
sticky = true
items = [
  { action = "resize_pane_left_5", key = "h" },
  { action = "resize_pane_down_5", key = "j" },
  { action = "resize_pane_up_5", key = "k" },
  { action = "resize_pane_right_5", key = "l" },
]
```

`Ctrl+B t s y` splits the pane. `Ctrl+B t s R h h h` narrows it by three steps.

- `open_menu:NAME` goes in any section: after the leader, in another menu, or
  in window mode or terminal mode for a menu that opens on one key.
- A menu name has lowercase letters, digits, `-` and `_`.
- `title` heads the which-key panel and defaults to the name. `sticky` keeps
  the menu open after a key runs, as tmux `bind -r` does, until `esc` or a key
  the menu does not bind. In terminal mode that key goes to the pane, so the
  first letter you type after resizing is not lost. `esc` and `ctrl+c` close a
  menu and are never sent to the pane.
- A key that the menu does not bind closes it, and a menu that is not sticky
  drops the key, as the other prefix menus do.
- The which-key panel lists the keys the menu has. Menus come first, marked
  with `›` at the right.
- `tuios keybinds list`, `doctor`, `unbind` and `free` read the menus as they
  read any other section, named `menus.NAME`. A config warning names a key
  that opens a menu that is not declared, a menu that nothing opens, and a
  menu key whose action the overlay it opens over does not have (see below).
- `[keybindings.menus.NAME]`, with `title`, `sticky` and a `keys` table of
  `action = ["key"]`, is the older spelling of a menu and is still read: its
  keys are the rows. When both spellings declare one name, tuios uses
  `[menus.NAME]` and warns.

### Menus in the rail, the Inbox and the other overlays

`open_menu:NAME` also works in the sections of an overlay: `sidebar`,
`sidebar_files`, `sidebar_agents`, `quick_look`, `quick_look_inside`, `inbox`,
`inbox_peek`, `mail`, `transfers` and `review`. The menu opens over the
overlay, and its keys run that overlay's own actions, so name actions of the
same section.

```toml
[keybindings.inbox]
"open_menu:triage" = ["x"]

[menus.triage]
title = "Triage"
items = [
  { action = "inbox_dismiss", key = "d" },
  { action = "inbox_snooze", key = "s" },
  { action = "inbox_close", key = "c" },
]
```

In the Inbox, `x d` dismisses the selected item and `x c` closes the Inbox.
`esc` closes the menu and leaves the overlay open, and the next key is the
overlay's own again. A menu that the overlay's menu opens runs over the same
overlay. A sticky menu stays open while the overlay does. Copy mode is not one
of these sections: bind its menus in `terminal_mode` or under the leader.

## Key modes

A key mode is a set of keys that stays on until you turn it off. While a mode
is on, its keys run their actions with no leader. You declare a mode as a
`[keybindings.modes.NAME]` table, then bind the action `enter_mode:NAME` to
the key that turns it on. tuios has no modes until you declare one, and it
binds no new key for them.

```toml
[keybindings.prefix_mode]
"enter_mode:resize" = ["y"]

[keybindings.modes.resize]
title = "Resize"
exclusive = true

[keybindings.modes.resize.keys]
resize_pane_left_5 = ["h"]
resize_pane_down_5 = ["j"]
resize_pane_up_5 = ["k"]
resize_pane_right_5 = ["l"]
"enter_mode:split" = ["s"]

[keybindings.modes.split]
title = "Split"
once = true

[keybindings.modes.split.keys]
split_vertical = ["v"]
split_horizontal = ["x"]
```

`Ctrl+B y` turns on the resize mode. Then `h h h` narrows the pane by three
steps, and `esc` turns the mode off. In the resize mode, `s v` splits the
pane once and goes back to the resize mode.

- The dock shows a chip after the mode pill while a mode is on. The chip
  names the modes that are on and says that `esc` turns off the top one. With
  the dock hidden, the badge shows the modes.
- `exclusive = true` drops every key that the mode does not bind. Without it,
  such a key goes on as if the mode were off: to the pane in terminal mode,
  and to the window keys in window mode.
- `once = true` turns the mode off after one key it runs. An exclusive once
  mode also turns off after a key it drops.
- Modes stack. `enter_mode:NAME` in a mode turns on the new mode on top. The
  top mode reads a key first. A mode that is not exclusive gives a key it does
  not bind to the mode under it. Up to 8 modes can be on.
- `esc` turns off the top mode. A mode cannot bind `esc`. The action
  `leave_mode` also turns off the top mode, so you can put it on another
  key.
- The leader, its menus, the overlays, copy mode and nest mode keep their
  keys while a mode is on. `Ctrl+B` always works.
- A mode key can run any action: a built-in action, `command:NAME`,
  `user:NAME`, `open_menu:NAME` or `enter_mode:NAME`.
- The modes are for one client. Another client on the same session keeps its
  keys, and a client that attaches starts with no mode on.
- `title` names the mode on the chip and defaults to the name. A mode name
  has lowercase letters, digits, `-` and `_`.
- `tuios keybinds list`, `doctor`, `unbind` and `free` read the modes as
  they read any other section, named `modes.NAME`. A config warning names a
  key that turns on a mode that is not declared.

## Split into the same ssh

These actions open a pane on the machine that the focused pane is connected to
with ssh:

| Action | What it does |
| --- | --- |
| `split_ssh_horizontal` | Splits the pane top and bottom. |
| `split_ssh_vertical` | Splits the pane left and right. |
| `new_window_ssh` | Opens a new window. |

The new pane runs ssh again, to the same destination as the same user, with the connection options only.
tuios does not run the remote command again. It also removes `-N`, `-f`, `-T`,
`-W`, port forwards and the other options that stop a shell. `mosh` works the
same way.

When the focused pane does not run ssh, the action opens an ordinary pane. You
can use the keys in every pane. Some ssh lines also get an ordinary pane. See
[CONFIGURATION.md](CONFIGURATION.md#lines-that-are-not-followed).

In a global session, these actions do not ask which machine. The new pane
runs on the same machine as the focused pane. tuios cannot follow the ssh of
a pane on another machine. For that pane, the action asks which machine, as
an ordinary new window does, and the new pane is an ordinary shell.

The actions have no default key. The command palette has an entry for each
one. To bind them, add them to a section. This example uses keys for
window-management mode:

```toml
[keybindings.layout]
split_ssh_vertical = ["alt+v"]
split_ssh_horizontal = ["alt+s"]
new_window_ssh = ["alt+w"]
```

To make the ordinary split and new-window keys do the same, set
`appearance.new_window_follow_ssh`. To start the new pane in the remote
folder, make the remote shell report its folder. See
[CONFIGURATION.md](CONFIGURATION.md#splits-that-follow-ssh).

## Copy mode

`Ctrl+B [` starts copy mode on the focused pane. The copy cursor starts on the
terminal cursor, which is usually the prompt line. tmux does the same. To start
in the middle row, set `appearance.selection.copy_entry` to `center`.

| Key | Action |
| --- | --- |
| `/` | Search forward, down to the newest output |
| `?` | Search backward, up into the scrollback |
| `n` | Go to the next match in the direction of the last search |
| `N` | Go to the next match in the opposite direction |
| `/` `?` `n` `N` in a selection | Search, and move the end of the selection to the match. See [Search in copy mode](#search-in-copy-mode) |
| `Esc` in the search prompt | Cancel the search and move the cursor back |
| `v` | Start a character selection |
| `V` | Start a line selection |
| `Ctrl+V` | Start a block selection. In a block selection, end the selection |
| `o` | Go to the other end of the selection. In a block selection, go to the opposite corner |
| `q` or `Esc` | Leave copy mode. In a selection, `Esc` and `q` only end the selection |
| `Enter` | Leave copy mode. In a selection, copy the selection, then leave. In the search prompt, `Enter` runs the search. The action is `copy_mode_exit` in the `copy_mode` section |
| `Ctrl+C` | Leave copy mode from normal mode, a selection, the search prompt or `f`/`t`. Nothing is copied |
| `O` | In multi copy mode, keep copy mode on the focused pane only. The action is `copy_mode_single_pane` |
| `A` | Go to multi copy mode on the multifocus set of this pane. The action is `copy_mode_all_panes`. See [Multi copy mode](LAYOUT_MODES.md#multi-copy-mode) |

A block selection is a rectangle. The cursor is one corner, and every motion
moves that corner. `y` writes one line for each row, with a newline between
rows. A row stops at its last printed character, so a short row is not padded
to the right edge. Blanks inside a row stay when the row has text after them. A
wide character on an edge of the block is copied whole. A wrapped line copies
as one line for each row on the screen. `copy_command` and the copy pipe keys
get the same text.

The prompt shows `/` or `?` to show the direction. The search starts at the
copy cursor. When no match is found in that direction, the search continues
from the other end of the buffer. `n` and `N` start at the copy cursor, so they
find the nearest match after you move the cursor.

Two actions start copy mode and open the search prompt with one key:

| Action | Key |
| --- | --- |
| `copy_mode_search_forward` | None |
| `copy_mode_search_backward` | None |

They are the same as tmux `bind-key b copy-mode \; send-keys ?`. They have no
default key. Bind one in any section. This example uses `Ctrl+B /`:

```toml
[keybindings.prefix_mode]
copy_mode_search_backward = ["/"]
```

The command palette also has the entries "Copy mode: search forward" and
"Copy mode: search backward". If the pane is already in copy mode, the action
opens the prompt and does not move the cursor. In multi copy mode, the prompt
opens in each pane of the mode.

In copy mode, a key in the `global`, `terminal_mode` or `window_management`
section starts the action. A key under the leader does not start it, because
copy mode uses `Ctrl+B` for page up. In copy mode, `/` and `?` open the same
prompts.

When a search finds more than 1000 matches, the prompt shows `1000+`.

### Focus keys in copy mode

The `terminal_focus_left`, `terminal_focus_right`, `focus_up` and
`focus_down` keys also work in copy mode. In window mode, the
window-mode focus keys work. Focus moves to the next pane. The old pane stays
in copy mode, as in tmux. When you go back to it, the copy cursor is where you
left it.

A focus key that copy mode also uses keeps its copy mode action. For example,
`h` moves the copy cursor, and `alt+left` moves focus. This example binds
`alt+h` and `alt+l` as in tmux:

```toml
[keybindings.terminal_mode]
terminal_focus_left = ["alt+h"]
terminal_focus_right = ["alt+l"]
```

A key under the leader does not work in copy mode, because copy mode uses
`Ctrl+B` for page up. `Ctrl+B` and then an arrow key does not move focus there.

### Motions

The cursor motions are bindings in the `copy_mode` section. In a `v`, `V` or
`Ctrl+V` selection they move the end of the selection. A count typed before
the key repeats a motion that steps, such as `3j`, in a selection too. `10G`
goes to line 10.

| Action | Default key |
| --- | --- |
| `copy_mode_left`, `copy_mode_down`, `copy_mode_up`, `copy_mode_right` | `h` `Left`, `j` `Down`, `k` `Up`, `l` `Right` |
| `copy_mode_word_end` | `e` |
| `copy_mode_big_word_forward`, `copy_mode_big_word_backward`, `copy_mode_big_word_end` | `W`, `B`, `E` |
| `copy_mode_half_page_up`, `copy_mode_half_page_down` | `Ctrl+U`, `Ctrl+D` |
| `copy_mode_page_up`, `copy_mode_page_down` | `PgUp`, `Ctrl+F` `PgDown` |
| `copy_mode_bottom` | `G` |
| `copy_mode_screen_top`, `copy_mode_screen_middle`, `copy_mode_screen_bottom` | `H`, `M`, `L` |
| `copy_mode_paragraph_up`, `copy_mode_paragraph_down` | `{`, `}` |
| `copy_mode_matching_bracket` | `%` |
| `copy_mode_prompt_previous`, `copy_mode_prompt_next` | `[`, `]` |
| `copy_mode_set_mark`, `copy_mode_jump_mark` | `m`, `'` `` ` `` |
| `copy_mode_append` | `a` |
| `copy_mode_repeat_char_search`, `copy_mode_repeat_char_search_back` | `;`, `,` |

`0`, `^`, `$`, `w`, `b`, `Ctrl+B` and `gg` are fixed keys. They do what
`copy_mode_line_start`, `copy_mode_first_nonblank`, `copy_mode_line_end`,
`copy_mode_word_forward`, `copy_mode_word_backward`, `copy_mode_page_up` and
the top of the scrollback do, and you cannot rebind them.

### Selection, copy, search and leave

The keys that select, copy, search and leave copy mode are bindings in the
`copy_mode` section too. They work in each copy mode: in a pane, in quick
look, in the thread of the agents view and in the scrollback browser.

| Action | Default key |
| --- | --- |
| `copy_mode_select`, `copy_mode_select_line`, `copy_mode_select_block` | `v`, `V`, `Ctrl+V` |
| `copy_mode_swap_ends` | `o` |
| `copy_mode_yank` | `y` |
| `copy_mode_cancel` | `q` `Esc` |
| `copy_mode_terminal` | `i` |
| `copy_mode_search_forward`, `copy_mode_search_backward` | `/`, `?` |
| `copy_mode_search_next`, `copy_mode_search_previous` | `n`, `N` |
| `copy_mode_clear_search` | `Ctrl+L` |
| `copy_mode_find_char`, `copy_mode_find_char_back` | `f`, `F` |
| `copy_mode_till_char`, `copy_mode_till_char_back` | `t`, `T` |
| `copy_mode_top` | none |

When you give an action other keys, its default key does nothing in copy
mode. This example selects a line with `x` and copies with `Ctrl+Y`. Then
`V` and `y` do nothing:

```toml
[keybindings.copy_mode]
copy_mode_select_line = ["x"]
copy_mode_yank = ["ctrl+y"]
```

When you bind another action to a default key of this table, the default
action loses that key. `tuios keybinds doctor` lists each such key.

`c` also copies a selection, and `Ctrl+C` leaves copy mode from each
state. They are fixed keys. `copy_mode_top` goes to the first line, as `gg`
does.

### Line start and line end

`Home` moves the copy cursor to column zero of the line, as `0` does. `End`
moves it to the last nonblank character of the line, as `$` does, and not to
the blank cells up to the pane edge. `copy_mode_first_nonblank` moves it to the
first nonblank character, as `^` does, and has no default key. On a blank line
all three go to column zero. The keys also move the end of a `v` or `V`
selection.

| Action | Default key |
| --- | --- |
| `copy_mode_line_start` | `Home` |
| `copy_mode_first_nonblank` | none |
| `copy_mode_line_end` | `End` |
| `copy_mode_exit` | `Enter` |

The keys are in the `copy_mode` section. They work only in copy mode. In the
search prompt, they do not move the cursor. `0`, `^` and `$` are fixed keys,
and you cannot rebind them.

Do not bind a key here that is a fixed key of copy mode, such as `0` or `w`,
or a key of a `[[keybindings.copy_pipe]]` entry. `tuios keybinds doctor` and
the config check warn about such a key. A copy pipe key runs the pipe, and the
binding does not run. A fixed key loses its copy mode action.

`copy_mode_exit` leaves copy mode, as `q` does, and gives the pane the
keyboard back. From a `v`, `V` or `Ctrl+V` selection it copies the selection
first, as `y` does, then leaves, as tmux does with `Enter`. In multi-pane copy
mode it copies every selection, as `y` does there.
In the search prompt `Enter` still runs the search. For the old behaviour,
where `Enter` does nothing in copy mode, set it to no key:

```toml
[keybindings.copy_mode]
copy_mode_exit = []
```

`Ctrl+A` and `Ctrl+E` are not defaults. `Ctrl+A` is a common leader key, and
`Ctrl+E` scrolls one line in tmux copy mode. To use them, add them to the
section:

```toml
[keybindings.copy_mode]
copy_mode_line_start = ["home", "ctrl+a"]
copy_mode_line_end = ["end", "ctrl+e"]
```

tuios cannot put two actions on one key. `tuios send-keys` cannot do it either,
because a key from `send-keys` does not go to copy mode.

### Word movement

`Shift+Left` and `Shift+Right` move by word as `b` and `w` do, including
counts and visual selections.

| Action | Default key |
| --- | --- |
| `copy_mode_word_backward` | `Shift+Left` |
| `copy_mode_word_forward` | `Shift+Right` |

Rebind or disable them in copy mode:

```toml
[keybindings.copy_mode]
copy_mode_word_backward = []
copy_mode_word_forward = ["alt+right"]
```

The fixed `b` and `w` keys remain available. Terminal emulators must send
shifted arrow keys to tuios for the defaults to work.

### Hints in copy mode

`s` in copy mode puts hint labels on the text in view, so you can copy text
that you scrolled back to. See [docs/HINTS.md](HINTS.md#from-copy-mode).

| Key | Where | Action |
| --- | --- | --- |
| `s` | Copy mode | `hints` |
| `Ctrl+B F` | Window and terminal mode | `hints` |

### Open the scrollback in the editor

`Ctrl+G` in copy mode opens the scrollback of the pane in your editor. The
file has all the scrollback and the screen, as plain text. zellij does the
same with `e`.

| Key | Where | Action |
| --- | --- | --- |
| `Ctrl+G` | Copy mode | `edit_scrollback` |
| `Ctrl+B E` | Any mode | `edit_scrollback` |

The command palette entry is "Edit the scrollback in the editor".

- tuios uses the File editor setting first. Then it uses `$EDITOR`, then
  `$VISUAL`, then `vi`.
- vi, vim, nvim, nano, emacs, kakoune and helix open at the line of the copy
  cursor. Outside copy mode, they open at the top of the screen. Other
  editors open at the start of the file.
- In a session with a daemon, the text comes from the daemon. It has the
  full scrollback, also when your client has only part of it.
- The editor uses the terminal that tuios runs in. tuios comes back when the
  editor exits.
- The file is in a private folder. tuios removes the file when the editor
  exits, and when the client stops.
- A browser client or an SSH client from another machine cannot open the
  editor. tuios shows a message.

In copy mode, `e` and `E` move to the end of a word, as in vim. For this
reason, the editor key is `Ctrl+G`. `Ctrl+G` also opens a reply in the editor.
To use another key, set it in the `copy_mode` section:

```toml
[keybindings.copy_mode]
edit_scrollback = ["ctrl+o"]
```

The tmux preset uses `Ctrl+B E` to make the splits equal. With that preset,
the editor key is `Ctrl+B Ctrl+T E`.

### Copy the last command output

`Ctrl+B y` copies the output of the last command in the focused pane. The
copy has only the lines that the command printed. It does not have the prompt
or the command line. A message shows how many lines tuios copied.

| Key | Where | Action |
| --- | --- | --- |
| `Ctrl+B y` | Any mode | `copy_last_output` |

The command palette entry is "Copy the last command output".

- The action needs shell integration (OSC 133 marks). These marks show where
  a command starts and stops. Run `tuios doctor shell` to examine the shell.
- If the pane has no marks, tuios copies nothing and shows a message.
- The text goes to the clipboard and to the paste buffers, as a copy from a
  selection does.
- In a session with a daemon, the text comes from the daemon. It has the full
  scrollback.
- `tuios capture-pane --last-command` reads the same text from a script.
- If your config already uses `Ctrl+B y` for a different action, your key
  stays. Bind `copy_last_output` to a different key in the settings or in
  `[keybindings.prefix_mode]`.

### Other end of a selection

In a `v` or `V` selection, `o` moves the copy cursor to the other end of the
selection. The selected text does not change. The next motion moves the end
that the cursor is on now. Press `o` again to go back. If the other end is
outside the pane, the pane scrolls to show it. tmux and vim use `o` the same
way.

### Clear the scrollback

The `clear_scrollback` action clears the scrollback of the focused pane. It
also removes the rows above the prompt, and the prompt row moves to the top of
the pane. Ghostty, iTerm2 and Terminal.app do the same on `Cmd+K`.

| Action | Default key |
| --- | --- |
| `clear_scrollback` | None |

The command palette entry is "Clear the scrollback".

- tuios sends no key to the program, so the shell does not redraw.
- When the shell marks its prompt with OSC 133, tuios keeps all the lines of
  the prompt.
- In a session with a daemon, the daemon clears the pane. Each client of the
  session shows the clear. An attach later does not bring the old rows back.
- The key also works in copy mode. tuios leaves copy mode.
- tuios clears nothing while a full-screen program, such as vim or less, uses
  the pane. tuios shows a message.

`tuios clear-history` clears the scrollback from the command line, as tmux
`clear-history` does. It keeps the screen. With `--screen`, it does the same
as the key. See [CLI_REFERENCE.md](CLI_REFERENCE.md#tuios-clear-history).

The action has no default key, because the host terminal usually keeps `Cmd+K`
for itself. To use `Cmd+K`, bind `super+k` in the `global` section. A key in
the `global` section works in terminal mode and in window mode.

```toml
[keybindings.global]
clear_scrollback = ["super+k"]
```

Then tell the host terminal to send `Cmd+K` to tuios. In Ghostty, add this line
to the Ghostty config:

```
keybind = cmd+k=unbind
```

In iTerm2 and Terminal.app, `Cmd+K` is a menu item. Remove or change its
shortcut in the settings of the terminal. A terminal that does not send the
Super key cannot send `super+k`. Bind another key, such as `Ctrl+B K`:

```toml
[keybindings.prefix_mode]
clear_scrollback = ["K"]
```

### Pipe a yank through a command

A yank can go through a command before it goes to the clipboard. tmux calls
this `copy-command` and `copy-pipe`. tuios has two parts:

- `appearance.selection.copy_command` runs one command on every yank in copy
  mode.
- A `[[keybindings.copy_pipe]]` entry binds a key in copy mode to its own
  command.

```toml
[appearance.selection]
copy_command = "tmux-copy-it"

[[keybindings.copy_pipe]]
key = "p"
command = "tr '\n' ' '"
cancel = true
description = "flatten"
```

The command runs with `sh -c`. It gets the selection on stdin. The clipboard
gets what the command writes to stdout. When the selection does not end with
a new line, tuios removes one new line from the end of the output.

When the command stops with exit code 0 and writes nothing, tuios does not
change the clipboard or the paste buffers. The dock shows a message. Use this
for a command that sets the clipboard itself, such as `tmux-copy-it`, or that
sends the text to a socket or a file. tmux does the same: the write of the
command stays.

The clipboard gets the selection itself in these cases:

- The command stops with an exit code that is not 0. The dock shows the exit
  code and the first line of stderr.
- The command runs for more than 10 seconds. tuios stops the command and the
  processes that it started.

tuios waits until the command closes its stdout. `xclip` starts a process that
stays open after `xclip` stops, and keeps stdout open. tuios then waits 1
second more. To prevent the wait, send the stdout of `xclip` to `/dev/null`.
This example puts each yank in the X primary selection. The command writes
nothing, so the clipboard does not change:

```toml
[appearance.selection]
copy_command = "xclip -selection primary >/dev/null"
```

The fields of a `[[keybindings.copy_pipe]]` entry:

- `key` is the key in copy mode. Write it as in the other sections.
- `command` gets the selection on stdin.
- `cancel` says what happens after the yank. With `false`, the default, copy
  mode stays on and the cursor stays where it is. tuios clears the selection.
  This is tmux `copy-pipe`. With `true`, copy mode stops, as with `q`. This is tmux
  `copy-pipe-and-cancel`.
- `description` names the entry in the dock messages. It is optional.

The entry takes its key from copy mode. An entry on `y` replaces the plain
yank. Copy mode does not use `p` or `P`. When an entry takes `q`, `Esc`, `Ctrl+C`, `v`, `V`, `/`,
`?` or a digit, tuios shows a warning when it loads the config. When no text is selected, the key
shows a message and runs nothing. While you type a search, the key goes into
the search.

Without `copy_command`, `y` copies the selection as it is. With
`copy_command`, `y` and `c` pipe the selection through that command. A
`[[keybindings.copy_pipe]]` key always uses its own command. A mouse
selection that copies on release does not use `copy_command`. A drag does not
run a command.

In multi copy mode, the command gets the text that `y` copies: the selection
of each pane, joined in the current format. It runs one time for all panes.
Use the `json` format to process each pane separately, for example with `jq`.
With `cancel = true`, multi copy mode stops in every pane.

A copy pipe key works in each copy mode: in a pane, in quick look, in the
thread of the agents view and in the scrollback browser. In the thread, the
command gets the text that `y` copies, with a wrapped paragraph as one line.

The command runs on the machine that runs the tuios client. That is the same
machine as for a `shell` command key. For the SSH and web clients, it is the
server. The command starts in the folder of the focused pane and gets the
variables of a command key: `TUIOS_SESSION`, `TUIOS_SOCKET`,
`TUIOS_ACTIVE_PANE_ID` and `TUIOS_ACTIVE_PANE_CWD`. You can use tuios while
the command runs.

### Paste buffers

tuios keeps your recent yanks as paste buffers, as tmux does. A yank in copy
mode adds a buffer, and so does a mouse selection that you copy. The yank also
goes to the clipboard, as before.

| Key | Action | What it does |
| --- | --- | --- |
| `Ctrl+B ]` | `paste_buffer` | Paste the newest buffer into the focused pane |
| `Ctrl+B #` | `choose_buffer` | Show the buffers, newest first, to choose one |

`Ctrl+B ]` takes the newest of your own buffers: what you copied, or set
yourself. A buffer that a program in a pane without `admin` set is never your
newest, so no such program can set what the key pastes. The paste goes to the pane that was focused when you pressed
the key, also when the focus moves before the text arrives. Each line feed
becomes a carriage return, as in tmux.

In the list, `Enter` or a click pastes the buffer, `d` deletes it, and `Esc`
or `q` closes the list. The list shows "from pane" and the pane's name on a
buffer that a program in a pane set, because you did not copy that text. A paste goes
in the bracketed paste marks when the program in the pane asks for them, as a
clipboard paste does.

tmux shows the list on `=`. In tuios, `Ctrl+B =` makes the splits equal, so
the list is on `#`, the tmux key for `list-buffers`. To use the tmux keys, move
the splits key and give `=` to the list:

```toml
[keybindings.prefix_mode]
equalize_splits = ["E"]
choose_buffer = ["="]
```

The daemon keeps the buffers, so every client and every session shares them.
A client with no daemon keeps its own. The buffers are in memory only, and
they go when the daemon stops. `[paste_buffers]` in `config.toml` sets how
many to keep. The commands `tuios list-buffers`, `show-buffer`, `set-buffer`,
`delete-buffer` and `paste-buffer` read and change the same buffers, and so
does `tmux` under the tmux shim.

### Copy mode in the scrollback browser

`Ctrl+B s` opens the scrollback browser. `l` or `Right` starts copy mode on
the output of the selected command. A click on the output starts it too.

All copy mode keys work on the output: the motions, the counts, `/` `?` `n`
`N`, `v` `V` `Ctrl+V`, `o`, `y`, `Enter` and the copy pipe keys. The keys
that you rebind in the `copy_mode` section move here too. A drag selects, a
double click selects a word and a triple click selects a line.

| Key | Action |
| --- | --- |
| `y` with no selection | Copy the line under the cursor |
| `q`, `Esc`, `Enter` | Go back to the list of commands |
| `?` | Search backward. In the list of commands, `?` shows the keys of the list |

A line wider than the output view wraps. A selection across the rows of a
wrapped line copies the line whole. A copy goes to the clipboard and to the
paste buffers, or through `appearance.selection.copy_command`.

## Copies between machines

`Ctrl+B u` opens the Copies panel. It shows one row for each copy between
machines, the newest first. The dock item `transfers` opens it too, with a
click. The command palette row is "Copies between machines".

| Key | Action | What it does |
| --- | --- | --- |
| `j` `k` `Down` `Up` | `transfers_down` `transfers_up` | Move the cursor |
| `p` | `transfers_pause` | Pause the copy, or go on with it |
| `x` | `transfers_cancel` | Cancel the copy. tuios asks first |
| `r` | `transfers_retry` | Try a failed copy again from where it stopped |
| `c` | `transfers_clear` | Remove the copies that ended |
| `Enter` | `transfers_answer` | Answer a copy that waits for an answer |
| `Esc` `q` | `transfers_close` | Close the panel |

The keys are in `[keybindings.transfers]`. The panel key is
`prefix_transfers` in `[keybindings.prefix_mode]`.

A copy waits for an answer when a file is there on the other machine and the
copy was started with `conflict = "ask"`. The dock says `1 copy asks`. Press
`Enter` on the row to choose Replace, Keep both or Skip. Press `Space` to use
the answer for the other files of the copy. tuios does not open this question
by itself, because `tuios cp` in a pane asks the same question there.

When you paste file paths into a remote pane, tuios asks whether to send the files.
Press `Enter` to send them to a private folder on the other machine.
After tuios checks the copies, it pastes the new paths.
Choose **Paste the path** to paste the original paths without sending the files.
Press `Esc` to cancel.

Some terminals save a picture in your temporary folder and paste its path.
For one such path, tuios sends the picture automatically and pastes its new path.
In a reply to a remote agent, tuios attaches the picture to your draft.

You must own the file. A symbolic link or a file with multiple hard links requires confirmation.
It must be at most 8 MB, with a modification time in the last minute.
tuios checks the file header for PNG, JPEG, GIF, WebP, TIFF or HEIC data.
If the copy fails, choose **Send** to try again or **Paste the path** to paste the original path.

## Screenshots over a panel

`Ctrl+B C` opens capture mode over any panel or overlay too: the agents view, the
review, the palette, settings, a menu or a dialog. The panel stays open and is
part of the capture. The panes are under it, so capture mode does not offer
one: `enter`, `f` or a click takes the whole screen, and a drag takes a region
of it.

While a panel is open, the leader is held for one key. If that key is not the
screenshot key, the panel gets the leader and then the key, in that order, as
it did before. Copy mode and the scrollback browser keep the leader at once,
because both page up on `ctrl+b`.

## Settings

`,` in window-management mode, or `ctrl+b ,`, opens the settings page. It
reopens on the tab, row and search it was left on.

| Keys | What it does |
|---|---|
| `left`, `right`, `h`, `l` | Change the row's value |
| `enter`, `space` | Toggle, cycle, or open the row's picker or editor |
| `tab`, `shift+tab`, `[`, `]` | Next or previous tab, wrapping |
| `1` to `9` | Go to that tab |
| `/`, or a letter the page does not use | Search every tab |
| `backspace`, `delete` | Reset the row to its default |
| `ctrl+z` | Undo the last change made on the page |
| `esc`, `q` | Close |

A row changed from its default carries a dot after its name, and its
description says what the default is.

The search ranks every row of every tab by its name, its config key, its value
and its description, with the letters that matched lit, and each result names
its tab. In the search, `up` and `down` move through the results, `left`,
`right` and `enter` act on the row where it is, `tab` goes to the row on its
own tab, `delete` resets it, and `esc` clears the search and puts the page back
where it was; a second `esc` closes it. The command palette reaches the same
rows by name (`settings: pane background`), and `tuios list-options --search`
runs the same search from a shell.

## The agents view

Everything waiting for you, and every agent tuios knows of, is one full-screen
view on `ctrl+b i`. It was the Inbox panel. The agents are grouped by what
each needs from you: Needs you, Ready for review, Working, Idle, Settled. What
the Inbox held is the Needs you group. Settled holds the agents you put away
with `D` and the agents at rest for more than an hour. See
[AGENT_STATE.md](AGENT_STATE.md#the-agents-view) for what goes in it.

| Keys | What it does |
|---|---|
| `ctrl+b i` | Open the agents view |
| `ctrl+b o` | Go to the oldest item that needs you; `o` again, inside the repeat window, goes to the next |
| `opt+shift+j` / `opt+shift+k` (`alt+shift+j` / `alt+shift+k` off macOS), or `ctrl+b J` / `ctrl+b K` | Next and previous agent pane (`next_agent`, `prev_agent`), in the order the rail's agents section lists them, wrapping at the ends. From a pane with no agent they go to the first and the last. An agent in another session or workspace is switched to, as choosing its row does. The chords also work in terminal mode and while the rail has the keyboard |
| `ctrl+b M` | Open the agents view on the mail for you (`m` there opens the whole mailbox) |

Inside it:

| Keys | What it does |
|---|---|
| `j` `k`, arrows | Move between agents. The focus area shows the selected one |
| `g` `G` | Go to the first or last agent. When the thread is scrolled up, `G` first shows its newest lines and follows it again |
| `enter` | Go to the agent's pane and close the view. On mail, open the thread |
| `a` `A` `X` `R` | On a held approval: allow once, always allow, reject, reject and say why. `1` `2` `3` still work |
| `Q` | Select the next waiting message in the thread. Press `s` to send now, `e` to edit or `x` to remove. Press `esc` to leave the selection. |
| `r`, `i` | Write a reply to the agent, or to the mail. On a held approval, `r` names the keys that answer it |
| `tab` `shift+tab` | Give the keys to the next or the previous region: the list, the focus, the reply, the side column. A region the screen does not show is skipped. See below |
| `N` | Go to the next agent that needs you, and from the top again after the last |
| `space` | Read an approval's or a question's prompt and answer it here. On a card of the board's columns: show the card whole, its prompt, attachments and history, beside the columns or over them. It follows the cursor; `J` `K` scroll it, `[` `]` step its attachments and show the selected one, `o` shows a picture whole, `Z` zooms it, and `space` or `esc` closes it |
| `n` | Open the New agent sheet. See below |
| `c` | On an attempt of a fan: compare the attempts. See below |
| `b` | Show the task board, the cards grouped by stage, or the agents again |
| `O` | Show the map: who leads whom, what each agent does and uses, and the messages between them. `O` again shows the agents. See below |
| `B` | On the map: go to the next layout, Line, Machines or Time. On the board: show columns or a list |
| `[` `]` | On the map: `[` goes back in time. In the Time layout, `[` shows more time and `]` shows less |
| `t` | On a card: take it for the pane behind the agents view. `n` on a card in the board's list opens the New agent sheet on it |
| `H` `L`, `shift+left` `shift+right` | On a card: move it to the stage before or after |
| `v` | On a card its agent is done with: open the Changes view of that agent's worktree, while its pane is open |
| `M` | On a card in review: Ready to merge. Then `c` commits the work with the card's title, `p` pushes the branch, `o` pushes it and opens the pull request. A push and a pull request show what they send first, and `enter` sends it |
| `B` | Show the task board as columns or as a list |
| `Ctrl+T` | On the board: turn task dispatch from manual to pull to auto. In pull, an agent that finishes its card is given the board's next open card. In auto, tuios starts an agent for each open card in a new worktree, with the board's preset (the New agent sheet's saved preset the first time, else Claude Code on this machine), at most 3 at once. The header says which, and in auto how many run and wait |
| `Ctrl+X` | On the board: pause all task dispatch, or start it again after a pause or a stop. The palette has "Agents: pause all task dispatch" too |
| `\` | Show the agents as a column beside the focus, or as a strip of chips above it. tuios keeps the choice. See `view_list` in [CONFIGURATION.md](CONFIGURATION.md#the-agent-list) |
| `o` | Open what the agent has shown, such as a TML form, on its Artifacts tab, and use it. `esc` goes back to the list |
| `f` | Show only what needs you, then each kind of item, then every agent |
| `s` | Opens the Group menu under the header's Group control: `1` groups by state (Needs you, Ready for review, Working, Idle, Settled), `2` by session, `3` by machine, `4` by project, and `s` steps the order inside each group. Up and down and enter pick too, and esc closes it. Needs you stays on top in every grouping, and the header counts the agents by state in every one. tuios keeps the grouping. A click on Group opens the same menu, and the header's Board and machine controls open menus of their own: Agents, Board or Map, and All machines or one machine. tuios keeps the machine you pick, and esc does not clear it |
| `/` | Search. A `key:value` term is a selector, such as `harness:codex` |
| `d` `z` `u` `S` | Dismiss, snooze, undo, show the snoozed items |
| `D` | Settle the agent: put it away until it needs you. It goes to Settled, and its finished turn closes. `D` on a settled agent takes it off the shelf, and `u` undoes a settle within 10 seconds. With marks, settle every marked agent. The Settle button in the focus header does the same |
| `y` `p` `m` | Resume in place (the view stays open), pass held mail on, open the mailbox |
| `x` `*` | Mark an agent or a Resume row, or every row shown, for a bulk answer. A marked row shows a mark, and the header counts the marks |
| `1` `3` with marks | Allow every marked approval once, after a sheet that lists them, or reject them |
| `y` with marks | Resume every marked Resume row. `*` then `y` resumes them all |
| `[` `]` | Switch the focus tabs: Card on the board, Thread, Changes, Artifacts, Checkpoints and Pane |
| `J` `K` | Scroll the thread, or a long plan waiting for a yes a page at a time. On the Artifacts tab, move between the artifacts |
| `{` `}` | Show the thread's previous or next prompt at the top. The ruler at the right of the thread marks each prompt |
| `.` | Select the next agent a card in the thread names: one it started, or one it sent mail to, asked or read mail from. `enter` or a click on the name opens that agent's thread |
| `ctrl+o` | Go back to the thread you opened another agent from, at the same place. Each `ctrl+o` goes back one more |
| `e` | Show every line of every card in the thread |
| `W` | Wrap the long lines of the thread's code blocks, or cut them again. A wrapped row starts with `↳`, and a cut line ends with `…`. It holds until the client ends |
| `ctrl+b` `[` | Copy mode over the thread (`y` in the focus region too): the pane's copy mode keys, `Y` copies the selected entries as Markdown, and `gx` opens the link under the cursor. A click moves the cursor, a drag selects, and the wheel scrolls |
| click on a link | Open it, as a link in a pane opens. The pointer on a link underlines it |
| Drag over the thread | Select text and copy it on release. A double click selects a word, a path or a URL; a triple click a line; `shift+click` moves the end. A right click on the selection offers Copy, Copy as Markdown and Search for it |
| `F` | Fold or open the group of the row under the cursor. On a folded heading, `enter` also opens it |
| `P` | Pin the agent under the cursor to the top of its group. `P` again unpins it. A pinned row shows a pin mark after its name. tuios keeps the pins |
| `V` `T` | Show the lowest diagram on screen as its source, or as the diagram again. `T` draws a Mermaid diagram as a picture or as text. A click on "show the source" does the same as `V` |
| `v` | Review the agent's changes |
| `ctrl+]` | Go to the agent's pane and zoom it. `ctrl+b i` comes back to the same agent |
| `l` `h`, `right` `left` | On a narrow screen, open the focus and go back to the list |
| `?` | All keys. Help opens over the view, and `esc` gives the view back as it was |
| `esc` | Go back one step: on a narrow screen from the focus to the list, then from a region to the list, then clear the search and the filter, then close the view. The key bar says what the next `esc` does |
| `q` | Close the view at once |
| `<` `>` | Make the list narrower or wider by 4 cells. A drag on the edge of the list sets it, and a double click there resets it. tuios keeps the width. See `list_width` in [CONFIGURATION.md](CONFIGURATION.md) |
| `w` | Hide the side column, or show it again. The column needs 170 columns and room for the focus beside it; without that room w says why in the key bar and changes nothing |
| `Z` | Show the focused region alone. `Z` or `esc` gives the whole view back. Under 80 columns Z says so in the key bar and changes nothing, except on a plan whose card is open, which it still zooms |

The focus header has a Talked with line when the agent has sent or got mail or asks: a chip for each agent, the newest exchange first, with how many messages went between them. A click on a chip opens that agent's thread, and `ctrl+o` comes back. The agents the line has no room for are in a `+N` chip, which opens them as a menu. An agent with no mail has no line.

The region that has the keys wears an accent rule along its top edge, and
the key bar names it at the left and shows its keys. In the focus, `j` `k`
scroll the thread a line, the page keys a screen, and `g` `G` go to its ends;
every other key does what it does in the list. In the side column `enter`
opens the agent's pane. A click in a region gives it the keys; the wheel
does not. Stepping onto the reply opens it, and stepping off keeps the
draft, as `esc` does. In the `@` list `tab` still puts the entry in.

On the board's columns, `h` `l` go between the columns, `j` `k` between the
cards, `n` adds a card, and `enter` on a free card opens the New agent sheet
on it. See [AGENT_STATE.md](AGENT_STATE.md#the-agents-view).

When the board opens, it also reads the project cards of each linked machine
(`tuios task ls --hosts`). Such a card says `on HOST`, and its holder, if it
has one, is a pane on another machine. The view does not change it: `t` and
`n` on it show the command to run in the agent's pane,
`tuios task claim ID -s HOST:SESSION`, and its Card tab names
`tuios task get`, which reads it from its machine.

On a client attached to a session on another machine (`tuios attach --host
HOST`), the board is that machine's, as `tuios` run there shows it, and the
linked machines' project cards are not read. Every key acts there: `H` `L`
move the card, `t` takes it, `n` adds one, `enter` starts the agent on that
machine, and `Ctrl+T` and `Ctrl+X` set its dispatch, for the project of the
focused pane's folder there. The machine's link policy for yours decides what
goes through, and a refusal names the grant to add there. A push and a pull
request from Ready to merge are refused over the link: run them on that
machine.

The map has three layouts. `B` goes to the next one, and a click on Line,
Machines or Time in the header picks one. On a narrow screen, the menu in the
header has them. tuios keeps the choice. The selected agent stays the same.
[`agents.map_layout`](config-options.md#agents.map_layout) sets the layout
that the map starts with.

- **Line** shows who leads whom.
- **Machines** shows each machine with its crews side by side. `h` and `l` go
  to the next crew. When the crews do not fit, the lowest line counts those
  outside, and the crews with an agent that waits for you come first.
- **Time** shows what each agent did, from left to right. A thick line is
  work, and a thin line is an idle time. The line has the attention color while
  the agent waits for you, and the error color after it stops on an error. A
  small dot is a message, and a check mark is the end of a turn. Large dots are
  the messages of the selected agent. The daemon keeps the last 48 changes of
  each agent. The line is empty where the daemon has no record.

Line draws the crew as lines. You stand at the start, then the lead, the
leads under it and their agents. A card shows the task, the last message, the
use of the processor and the memory. The number is a share of one core. An
agent that waits for you comes first in its crew. A crew that does not fit is
one line, or the map counts it under the others.

In Kitty and Ghostty the graphs are smooth curves. Other terminals show them
as bars. [`appearance.kitty_placeholders`](config-options.md#appearance.kitty_placeholders)
set to `off` shows bars in each terminal.

`j` and `k` go to the card below or above, `h` goes back along the line and
`l` goes on. Every agent has a place on this way. The other keys do what they
do in the list. `r`, `w` and the keys that answer an approval go to the list
at the same agent. A message that an agent sends moves along the line, unless
you turn off animations. The map measures nothing while you do not look at it.

An agent on a machine with an older tuios shows in the map. The map does not
show its use and its messages.

A bulk key acts only on the marked agents the list shows. An agent in a
folded group, or one a search hides, is left out, and closing the view clears
the marks. An approval whose command does not fit on the card is not answered
here: the card says so, and `enter` answers it in the pane.

`c` on an attempt of a fan compares every attempt side by side: its agent,
how long it took, its diff, its check from `tuios fan verify`, its first
changed lines and its files. `J` asks a judge: an agent that reads the
attempts and reports which one to keep. Through tuios it can only read the
attempts: their diffs, screens and scrollback. Its verdict shows on top, with its reasons, and its
pick is marked recommended. `1` to `9` and the arrows pick an attempt, and
`K` twice keeps it: the other worktrees are removed, their changes go to git
stash and their branches stay. The first `K` names every file git ignores in
the other worktrees, such as `.env`: they are deleted, not stashed. `j` and
`k`, or `up` and `down`, scroll that list, as they move everywhere else in
the view. The second `K` reads the attempts again and keeps
only when nothing changed. When the list grew, or could not be read, it says
so and keeps nothing. `enter` goes
to the attempt's pane, `r` reads the attempts again and `esc` goes back.

The New agent sheet starts an agent with a task. Write the task, then pick
the agent, the model, where it works and the machine. `tab` and `shift+tab`
move between the fields. `left` and `right` change the agent, where it works,
the attempts and the button. `space` or `down` on the agent opens the list of
every agent. `up` and `down` on the machines pick one. `v` on the attempts
gives each attempt a different agent. `ctrl+j` adds a new line to the task.
`enter` starts. `esc` closes the sheet and keeps what you wrote for the next
`n`.

| Field | What it does |
|---|---|
| Task | The first prompt. It is typed when the agent is ready |
| Agent | The agents that run now come first, then the installed ones |
| Model | Passed to the agent as `--model`. Empty uses the agent's default |
| Where it works | A new worktree on its own branch, or this folder |
| Branch, Base | The new branch, named after the task until you change it, and where it starts |
| Machine | This machine and the linked hosts, the most free cores first |
| Attempts | 1 to 8. Each attempt gets its own worktree and branch |

A new worktree goes through the same path as `tuios fan`, and this folder
through `tuios start-agent`. Uncommitted files stay in this folder. On a
linked host the agent works in a new worktree of the host's checkout, which
the host finds by the repository's origin.

The Artifacts tab lists what the agent has shown you: each TML document its
pane opened, open or closed, and each screenshot it took. The newest is
first. The selected one is drawn under the list. An open document is the
same document as its popup or pane, with the same state: what you choose in
one place shows in the other. `o` or a click gives it the keys, and `esc`
gives them back. A closed document shows what it showed last, and your
answer. A document from another session is read-only here.

A TML popup and the agents view do not show at the same time:

- Open the view while an agent's popup floats, and the view selects that
  agent and shows the popup's document, with the keys.
- A document that opens while the view is open shows in the focus when it is
  from the selected agent. From another agent, its row gets a
  `● new artifact` chip, and a popup moves the row to Needs you. A click on
  the chip opens it.
- Close the view while the Artifacts tab shows an open document, and its
  window gets the focus and floats again.

In the image view, which a click on an image chip in the reply opens: `o`
opens the image in the desktop's viewer, `c` saves a copy and copies its
path, `s` saves a copy, `left` and `right` step through the images, and
`esc` or a click outside the picture closes it.

On a terminal with kitty graphics, the picture zooms as it does in quick look:

- `+` or `=` zooms in, and `-` zooms out. The wheel over the picture zooms
  around the pointer.
- `0` fits the picture in the view. `1` shows it at 100%.
- Drag a zoomed picture to move it. The arrow keys and `h`, `j`, `k`, `l`
  move it too.
- The footer shows the zoom, for example "zoom 250%".

The mouse works too. A click on a row selects it, and a double-click goes to
its pane. A click on a group heading folds the group, as `F` does. The buttons on an
approval card answer it. `+ New agent` opens the New agent sheet, and the search box opens
the search. The wheel scrolls the list, and over the focus it scrolls the
card. A search narrows the items with the agents. A selector the search line
cannot read shows its error in the search box.

The layout follows the width of the screen. At 120 columns and wider the list
has two lines per agent beside the focus. From 80 columns the rows are one
line. Under 80 columns the list fills the screen, and `enter`, `right` or a
click opens the focus in its place. With one or two agents the list folds into
a strip of names over the focus. When the list is taller than the screen, its
rows are one line and a long group shows its first 8 rows; `right` or a click
on `+N more` shows the rest.

In the mailbox: `j` and `k` move, `enter` opens a thread, `n` writes a new
message, `esc` closes. `n` opens a list of the agents in this session. Choose
one with `enter`, type the message, and press `enter` to send it. In an open
thread, `r` replies, `y` copies the message in view as it was sent, `o` goes to
the pane that last wrote, and `esc` goes back to the list. When two messages
are in view, `y` copies the newer one. A click on a message makes `y` copy
that message. Drag over the text to select it. The selection leaves out the
gutter and the line breaks of the wrap. With `appearance.copy_on_select` on, the
release copies the selection. Otherwise `y` copies it. `esc` clears the
selection. The thread view grows with the screen, up to 100 columns wide and
the full height. `pgup` and `pgdown` move one page and keep one line of the
last page on screen. A long thread shows "Lines X to Y of Z" under the text.

The message editor works as the reply does: `ctrl+j` adds a line, a
long paste shows as one block, and `ctrl+v` attaches the clipboard's image. A
message that does not fit in 8 KB, or that holds an image, goes with each
block and image as a file the message attaches.

In the prompt `space` opens: a digit chooses that option, `a` approves, `A`
approves and does not ask again, `d` rejects, `tab` types an answer, `r` reads
the prompt again, `enter` goes to the pane, `esc` goes back to the list. A
prompt with numbered options offers its digits in the footer and not `a`, `A`
and `d`, which still work. See
[Answering a prompt without attaching](AGENT_STATE.md#answering-a-prompt-without-attaching).

These keys are in three sections of their own, rebindable like any other:
`[keybindings.inbox]` (the list: `inbox_down`, `inbox_up`, `inbox_page_down`,
`inbox_page_up`, `inbox_first`, `inbox_last`, `inbox_go`, `inbox_peek`,
`inbox_dismiss`, `inbox_reply`, `inbox_resume`, `inbox_pass_on`, `inbox_let_lead`, `inbox_trust_repo`,
`inbox_filter`, `inbox_select`, `inbox_mailbox`, `inbox_close`,
`inbox_write`, `inbox_sort`, `inbox_view_pane`, `inbox_new_agent`,
`inbox_allow`, `inbox_allow_always`, `inbox_reject`, `inbox_open`, `inbox_back`,
`inbox_help`, `inbox_mark`, `inbox_mark_all`, `inbox_tab_prev`,
`inbox_tab_next`, `inbox_expand`, `inbox_code_wrap`, `inbox_code_left`, `inbox_code_right`, `inbox_code_copy`, `inbox_block_source`, `inbox_block_picture`, `inbox_fold`, `inbox_pin`, `inbox_prompt_prev`,
`inbox_prompt_next`, `inbox_queue`, `inbox_child`, `inbox_jump_back`, `inbox_compare`, `inbox_artifact`, `inbox_board`, `inbox_map`,
`inbox_board_layout`, `inbox_dispatch_mode`, `inbox_dispatch_pause`, `inbox_view_list`, `inbox_take`, `inbox_ship`, `inbox_stage_prev`, `inbox_stage_next`,
`inbox_region_next`, `inbox_region_prev`, `inbox_escape`, `inbox_next_needs`),
`[keybindings.inbox_peek]` (the prompt: `peek_approve`, `peek_approve_always`,
`peek_deny`, `peek_type`, `peek_read_again`, `peek_go`, `peek_back`) and
`[keybindings.mail]` (the mailbox: `mail_down`, `mail_up`, `mail_page_down`,
`mail_page_up`, `mail_open`, `mail_reply`, `mail_copy`, `mail_focus_pane`,
`mail_new`, `mail_back`).
The footers name whatever key the config binds. The digits `1` to `9` are not
bindings: they pick an answer by the number the prompt shows. The selector
line and the reply, message and answer lines take text, so every key there is
typed. The selector line, the reason for a reject and the answer to a prompt are
edited as the reply is: the arrows and the word keys move the cursor, `ctrl+z`
undoes, and a paste keeps to one line.

The global keys work over the view, and over every line and sheet in it: `ctrl+p`
opens the command palette and `opt+space` (`alt+space` off macOS) the launcher on
top of the view, the reply included. While the reply's `@` list is open,
`ctrl+p` and `ctrl+n` move in the list. The leader works too, in window mode and in
terminal mode, so `ctrl+b ,` opens settings over the view. Each one closes back
to the view as you left it: the same agent, the same scroll, the same draft. A
key that types a character stays the view's even when `[keybindings.global]`
binds it, and `tuios keybinds doctor` lists a view key that a global key takes.
A palette command that goes to another pane or workspace closes the view;
`ctrl+b i` opens it again on the same agent. A click on the view outside the
palette closes the palette and selects nothing. `ctrl+p` and `ctrl+n` no longer
move the list: `j` `k` and the arrows do.

```toml
[keybindings.inbox]
inbox_dismiss = ["x"]
```

The keys new with the agents view yield to your own: when your
`[keybindings.inbox]` already gives `n`, `R`, `a`, `x` or another new key to an
action, that action keeps it, and the new action has no key. `tuios keybinds
doctor` lists each one. `inbox_agents`, the old `tab` that switched the Inbox
to the agents view, is gone: `tab` is `inbox_region_next` now, and doctor lists a
config that still binds `inbox_agents`. A config that kept the old default
`inbox_deny_reason = ["n"]` moves it to `R`, so `n` starts a new agent, and
doctor says so. When your binding takes one of an action's new keys, only
that key yields: `inbox_open` keeps `right` when `l` is yours.

The help overlay (`ctrl+b ?`) has an Agents section with all of these, the
prefix chords, the rail's agent keys and the palette's `@` filter, read from
your config. In the command palette the agent actions are named "Agents: ...",
so typing `agent` lists them: what needs you, the mail for you, the oldest
waiting item, and the mailbox.

On an approval tuios holds (`[agents.approvals]`, see
[AGENT_STATE.md](AGENT_STATE.md#approvals-from-the-inbox)), `1` allows it
once, `2` always allows it and `3` rejects it; `enter` gives the prompt back to
the pane. The keys act on the row under the cursor, whose whole prompt, and
the rules `2` adds, are shown on its card, and only once it has been on
screen as it is for 0.4 seconds. `space` does not open a held approval: the
hook keeps its prompt off the pane until you answer, so there is nothing on
the screen to read.

### Review, triage and replies

These keys are bound for the agent review, triage, reply and approval work.
The triage keys work: `ctrl+b O`, `z`, `u` and `S` in the agents view, and `u` and
`z` on a rail agent row (see
[Snoozing, undo and unread](AGENT_STATE.md#snoozing-undo-and-unread)), and so
do the approval keys: `R`, `J`, `K`, `ctrl+d` and `ctrl+u` in the agents view (see
[Reject with a reason](AGENT_STATE.md#reject-with-a-reason)), and the reply keys:
`r` in the agents view on a finished or errored item, and `r` and `x` on a rail
agent row (see [Replying to an agent](AGENT_STATE.md#replying-to-an-agent)),
and the review keys: `ctrl+b v`, and `v` in the agents view and on a rail agent row
(see [The review overlay](#the-review-overlay) below). `ctrl+b v` works
whether or not an agent has been seen, since calling it is an explicit act;
on a pane with no git repository under it, the dock says so and nothing
opens. `ctrl+b O` does what an unbound key does until an agent has been seen:
after `ctrl+b` in terminal mode, the key is typed into the focused pane, so a
person who runs no agents keeps typing `O` into the pane. The prefix menu and
the help overlay list them only once an agent has been seen, like the rest of
the Agents section. Attached to a daemon without `mark-attention` (an older
one, found by asking its `list-verbs` once per attach), the agents view's `z`, `u`
and `S` and the rail's `z` are not offered and do what an unbound key does,
and the rail's `u` clears only this client's seen marks. Attached to a daemon
without `review-diff`, found the same way, `ctrl+b v` and the two `v` keys are
not offered and do what an unbound key does: after `ctrl+b` in terminal mode,
`v` is typed into the focused pane.

| Keys | Where | What it does |
| --- | --- | --- |
| `ctrl+b v` | anywhere | Review the focused pane's changes |
| `ctrl+b O` | anywhere | Go to the newest finished turn nobody has seen; `O` again, inside the repeat window, goes to the next older one, and a turn that finishes meanwhile starts over |
| `ctrl+b A` | anywhere | Open the Agents tab of the settings page, where you install, update and uninstall each harness's integration |
| `v` | agents view | Review the changes in the item's pane |
| `z`, then `1` to `4` | agents view | Snooze the item: 15 minutes, 1 hour, until 9:00 tomorrow, or until it changes; any other key cancels. On a snoozed item, wake it |
| `u` | agents view | Undo the last dismiss, snooze or settle, within 10 seconds |
| `D` | agents view | Settle the agent, or every marked one. Put away until it needs you |
| `S` | agents view | Show or hide snoozed items |
| `R` | agents view | Reject a held approval, or keep a plan planning, with a reason you type (`X` and `3` stay the plain reject) |
| `n` | agents view | Start a new agent |
| `c` | agents view | Compare the attempts of the fan under the cursor |
| `J`, `K`, `ctrl+d`, `ctrl+u` | agents view | Scroll the card a page, such as a long plan. On a plan, `pgdown`, `pgup`, `g` and `G` read the plan before they move the list |
| `u` | rail agent row | Mark the pane's finished turn unread, for every client (not the pane in front of you) |
| `z` | rail agent row | Snooze what needs you in the pane: the agents view opens on it with the four lengths |
| `enter` | rail `+N at rest` line | Show the agent rows folded as at rest, settled agents included, until the rail lets go of the keyboard (after a click with the rail not focused, until a click outside the rail or a pane is focused) |
| `r` | agents view, on a finished or errored item | Reply to the agent: the editor under the thread, queued with `enter` and typed when the agent is at rest |
| `r` | rail agent row | Reply to the agent, the same line in the agents view; refused while the pane waits on a prompt |
| `v` | rail agent row | Review the pane's changes |
| `x` | rail agent row with messages queued | Drop the newest queued message still waiting; `u` on the row within 10 seconds queues it again. On a row with nothing queued, `x` opens the rail's menu as before. From `send-keys` or a tape, neither `x` nor the undo touches the queue, since both act as the person |

A key never answers a held approval alone. `1`, `2`, `3`, `a`, `A` and `r`
ask first, and so do `a`, `A`, `d` and a digit in the peek: the card says what
will happen, `enter` answers, and any other key cancels and does nothing
else. A sentence typed into the list by mistake answers nothing.
On a plan, `1` approves, `2` approves and accepts edits for the session, and
`3` keeps it planning; `1` and `2` work once the plan's last line has been
shown. The digits are not bindings.

The agents view's keys are `inbox_review`, `inbox_snooze`, `inbox_undo`,
`inbox_show_snoozed`, `inbox_deny_reason`, `inbox_detail_down` and
`inbox_detail_up` in `[keybindings.inbox]`, and the prefix chords are
`prefix_review`, `prefix_next_finished` and `prefix_agents_settings` in
`[keybindings.prefix_mode]`.
The agent rows' keys are a section of their own,
`[keybindings.sidebar_agents]` (`agent_unread`, `agent_snooze`,
`agent_reply`, `agent_review`, `agent_cancel_queued`, `agent_subagents`). It is consulted before
the rail's own keys and only while the cursor is on an agent row, the way
`[keybindings.sidebar_files]` is on a file row, so `r` and `x` mean the agent
on an agent row and keep renaming and opening the menu on every other row.
`agent_subagents` (`space`) opens or closes the subagent rows under the agent
row. It works on the agent row and on the subagent heading, and only when
`appearance.sidebar.subagent_collapse` is `expanded` or `collapsed`.

While the agent works, press `enter` to queue a reply or `ctrl+s` to send it now.
The shortcut works in plain terminals and with the Kitty keyboard protocol.
You can also use `alt+enter` or `ctrl+enter` if the terminal sends those keys.
Click **Send now**, **Edit** or **Remove** below a waiting message.
When you edit a message, press `enter` to save it in place.
Press `esc` to keep the original message.

In the reply editor, `ctrl+j`,
`shift+enter` or `\` then `enter` adds a new line, and `esc` closes it and
keeps the draft. A paste keeps its line breaks, and a long one shows as one
block. `ctrl+v` attaches the clipboard's image when it holds one and no text. `@`
opens a list of agents, panes and files to name: `tab` puts one in. `up` on
the first row brings back an earlier message to the same agent, `ctrl+r`
searches them, and `ctrl+g` opens the draft in `$EDITOR`. `alt+m` makes the
editor as tall as its area and back; `[agents] reply_rows` sets its own height.
`ctrl+o` on a selected image shows it larger, and `o` there opens it in the
desktop's image viewer. The editing keys are in docs/AGENT_STATE.md, "Replying to an agent".
They are not bindings yet. Attached to a daemon without `queue-prompt` (an older one), the
first reply says to restart it, and after that `r` does what it did before:
it says `r` replies to mail in the agents view, and renames on the rail.

### The review overlay

`ctrl+b v` (or `v` in the agents view or on a rail agent row) opens the diff of
the pane's changes over the whole screen, once the daemon has read it: the
file list on the left, the file under it on the right, and your notes under
the lines they are on. The code is coloured by its file type in the
active theme's colours, added and removed lines sit on green and red grounds,
and the words that changed in a changed line are marked. It owns every key
while it is open, in either mode.
The keys are the overlay's own, not bindings, like the scrollback browser's,
except the hunk and file motions and the stage keys, which are in
`[keybindings.review]`:

| Keys | What it does |
| --- | --- |
| `j` / `k`, arrows | Move by line; with the file list focused, move through the files |
| `space`, `pgdown`, `ctrl+d` / `pgup`, `ctrl+u` | Move by a page |
| `g` / `G` | First or last line |
| `]` / `[` | Next or previous hunk, going on into the next or previous file (`review_next_hunk`, `review_prev_hunk`) |
| `}` / `{` | Next or previous file (`review_next_file`, `review_prev_file`) |
| `a` | Stage the hunk under the cursor (`review_stage_hunk`) |
| `d` | Unstage the hunk under the cursor (`review_unstage_hunk`) |
| `A` / `D` | Stage or unstage the whole file (`review_stage_file`, `review_unstage_file`) |
| `z` | Undo the last stage, unstage or revert (`review_undo_stage`) |
| `X` | Revert the hunk in the working file. Press `y` if tuios asks you to confirm. |
| `f` | Turn follow on or off. Moving the cursor stops follow. |
| `@` | Filter by author. In an empty note, change the recipient. |
| `o` | Open the file in your editor |
| `O` | Show the file in Files |
| `s` | One column, or the old and new sides next to each other where the diff column is wide enough (about 120 columns of screen) |
| `h` / `l`, `left` / `right` | Scroll the focused panel sideways. In the diff, scroll the code. In the file list, scroll the paths to show the start of a long path |
| `tab` | Focus the file list or the diff. A review opens on the diff, or on the list with `[review] focus = "files"` (see [CONFIGURATION.md](CONFIGURATION.md#where-a-review-opens)) |
| `enter` | In the file list: open that file. On a hunk's header: fold the hunk to its header, or unfold it |
| `c` | A note on the line under the cursor |
| `C` | A note on the whole hunk |
| `e` | Edit the note under the cursor |
| `x` | Resolve (remove) the note under the cursor |
| `S` | Send each agent its unsent notes in one message. Notes you keep for yourself stay in the review. |
| `u` | Switch between the changes since the base and the uncommitted ones only |
| `b` | Diff from another base (a line, filled with the current one; empty for the default) |
| `w` | The compare view, for a pane in a fan |
| `r` | Read the diff again |
| `esc`, `q` | Close (from a review opened in the compare view, go back to it) |

A stage key changes only the index of the pane's worktree. The working files
do not change. A hunk header shows `staged` when the index holds all of the
hunk, and `partly staged` when it holds some of it. `a` stages only the lines of
the hunk you see. When git splits those lines into two hunks of the index, the
first `a` stages one part and the hunk shows `partly staged`. Press `a` again
to stage the rest. The keys do nothing in a comparison of two attempts.

The review also works with the mouse only. See
[Reviewing in the client](AGENT_STATE.md#reviewing-in-the-client).

Check the recipient before you type a note. Press `@` in an empty note to change the recipient.
In a prompt, tuios pastes text on one line. Press `Enter` to save or `Esc` to cancel.

`]`, `[`, `}` and `{` need Option on some layouts, AZERTY among them, where
Option is often the Alt key that tuios reads. To move them, bind other keys in
the `review` section. A key bound there wins over the overlay's own key, so
pick one the table above does not use:

```toml
[keybindings.review]
review_next_hunk = ["n"]
review_prev_hunk = ["p"]
review_next_file = ["N"]
review_prev_file = ["P"]
```

The footer and the help overlay show the keys as they are bound. tuios warns
when a `review` key is one of the overlay's own keys, and
`tuios keybinds doctor` lists it under REVIEW KEYS.

The compare view lists the attempts of the fan, with what each changed
against the fan's base and its last check:

| Keys | What it does |
| --- | --- |
| `j` / `k` | Move |
| `enter` | Review that attempt; `esc` comes back |
| `m` | Mark an attempt; two marks enable `d` |
| `d` | Diff the two marked attempts with each other |
| `V` | Run a command in every attempt (a line filled with the last one) |
| `K` | Keep the attempt under the cursor: a question names what is removed, `y` keeps it and removes the others, any other key keeps everything |
| `esc`, `q`, `w` | Back to the review |

A key from `send-keys` or a tape may move around the review but never acts as
you: a note it typed is not saved, and `S`, `x`, `V`, the stage keys and the
keep confirmation refuse it. See
[Reviewing an agent's changes](AGENT_STATE.md#reviewing-an-agents-changes).

## Other keyboard layouts

Bindings work with layouts for non-Latin scripts, such as Cyrillic, Greek,
Hebrew or Arabic. When no binding matches the character a key types, tuios uses
the key at the same position on a US layout. With a Ukrainian layout, the key
that types `ш` is the US `i` key, so `ctrl+b` then that key opens the agents view. A
binding on the typed character wins, so you can still bind `ш` yourself. Text
that you type into a pane, a rename or a search stays the character that you
typed.

Latin layouts, such as AZERTY, QWERTZ or Dvorak, use the letters on their keys.
A letter or a `ctrl` chord means the key that it types, not the US key at its
position. On Dvorak, the key that types `b` is the US `n` key, and `ctrl` with
it is `ctrl+b`, the leader. The showkeys strip, the binding recorder and a
tape spell the chord the same way. A Latin letter with no binding does nothing.

This needs a terminal that sends the US-layout key through the Kitty keyboard
protocol: Ghostty, kitty, WezTerm or foot. Other terminals send only the typed
character. With those, switch to a Latin layout for tuios commands.

In window mode tuios tells the terminal to send every key as a code. tuios
resets this when it stops. If tuios cannot stop correctly, the terminal can
stay in this mode. This occurs when you use `kill -9` on tuios, or when an ssh
connection drops. The shell then shows codes such as `[97u` when you type. To
reset the terminal, run this command or close the tab:

```sh
printf '\033[=0;1u'
```

### Shifted digits and AZERTY

On a US keyboard `&` is `shift+7`. Some terminals send the chord and others send
the character. By default, a binding on `opt+shift+7` therefore also matches
`opt+&`, and a binding on `!` also matches `shift+1`. These US aliases apply
only when no binding names the key itself. A binding that you write for a key
always wins over an alias.

On other layouts these keys are in other places. On a French Mac, `&` is the
unshifted 1 key and the digits need Shift. tuios turns off the US aliases for a
key when the terminal reports that the key is not where a US layout has it.
Terminals that send this through the Kitty keyboard protocol include Ghostty,
kitty, WezTerm and foot. Other terminals do not report the layout. To turn off
the US aliases for every key, set this:

```toml
[keybindings]
keyboard_layout = "other"   # the default is "us"
```

Run `tuios keybinds explain 'opt+&'` to check for a US alias.
The quotes keep the shell from interpreting `&`.

#### A recipe for French AZERTY on macOS

Set the left Option key to send Alt. In iTerm2 this is "Esc+". In WezTerm it
is `send_composed_key_when_left_alt_is_pressed = false`. Then:

- Option and Shift with a number key types the digit. The default `opt+1` to
  `opt+9` switch workspaces with it.
- The default `opt+shift+1` to `opt+shift+9` need Shift and a digit together,
  which AZERTY cannot type. Bind the move to the unshifted keys:

```toml
[keybindings]
keyboard_layout = "other"

[keybindings.workspaces]
move_and_follow_1 = ["opt+&"]
move_and_follow_2 = ["opt+é"]
move_and_follow_3 = ['opt+"']
move_and_follow_4 = ["opt+'"]
move_and_follow_5 = ["opt+("]
move_and_follow_6 = ["opt+§"]
move_and_follow_7 = ["opt+è"]
move_and_follow_8 = ["opt+!"]
move_and_follow_9 = ["opt+ç"]
```

To type `[ ] { } |` with Option, set the right Option key to compose. See
[One Option key for typing](#one-option-key-for-typing). With
`keyboard_layout = "other"`, tuios sends those characters to the pane.

#### French AZERTY on macOS

Set the left Option key to send Alt. In iTerm2 this is "Esc+". In WezTerm it is `send_composed_key_when_left_alt_is_pressed = false`. Then:

- <kbd>Option</kbd> and <kbd>Shift</kbd> with a number key types the digit. The default `opt+1` to `opt+9` switch workspaces with it.
- The default `opt+shift+1` to `opt+shift+9` need <kbd>Shift</kbd> and a digit together, which AZERTY cannot type. Bind the move to the unshifted keys:

```toml
[keybindings]
keyboard_layout = "other"

[keybindings.workspaces]
move_and_follow_1 = ["opt+&"]
move_and_follow_2 = ["opt+é"]
move_and_follow_3 = ['opt+"']
move_and_follow_4 = ["opt+'"]
move_and_follow_5 = ["opt+("]
move_and_follow_6 = ["opt+§"]
move_and_follow_7 = ["opt+è"]
move_and_follow_8 = ["opt+!"]
move_and_follow_9 = ["opt+ç"]
```

To type `[ ] { } |` with Option, set the right Option key to compose. See [One Option key for typing](#one-option-key-for-typing). With `keyboard_layout = "other"`, TUIOS sends those characters to the pane.

#### A character that Option types, after the leader

On a German Mac layout, `|` is <kbd>Option</kbd>+<kbd>7</kbd> and `\` is <kbd>Option</kbd>+<kbd>Shift</kbd>+<kbd>7</kbd>. After the leader, Ghostty and other terminals with the Kitty keyboard protocol report that key as <kbd>Alt</kbd>+<kbd>7</kbd> with the text `|`. TUIOS now tries that character too, so <kbd>Ctrl</kbd>+<kbd>B</kbd> then <kbd>Option</kbd>+<kbd>7</kbd> runs the binding on `|`, the split.

- TUIOS tries the character last, when the chord is <kbd>Alt</kbd> or <kbd>Alt</kbd>+<kbd>Shift</kbd> and the character is printable ASCII that the key does not give by itself or with <kbd>Shift</kbd> on a US layout.
- A binding on the chord still wins. <kbd>Option</kbd>+<kbd>7</kbd> still goes to workspace 7 in window mode.

### Characters typed with Option

Some layouts type ASCII characters with Option. On a German Mac, `|` is
Option and 7, `\` is Option, Shift and 7, and `@` is Option and L. While tuios
reads keys itself (window mode, after the leader, an overlay), Ghostty sends
such a key as the chord and the character: Option and 7 is `opt+7` with the
text `|`. A binding on the chord runs first, so `opt+7` still goes to
workspace 7 in window mode. When no binding has the chord, the binding on the
character runs, so `ctrl+b` then Option and 7 splits the pane as `ctrl+b |`
does. In a pane the character is text, as before.

## Keys sent to a pane

In terminal mode, tuios sends these keys to the program in the pane:

- The keypad keys, with Num Lock on or off. Keypad `Enter` sends Enter.
- `Begin`, the centre key of the keypad with Num Lock off.
- F13 and higher. A program on the legacy encoding gets them in the form
  xterm sends.
- `Insert`, `Delete`, `PageUp` and `PageDown` with their modifiers.
  `ctrl+Delete` stays `ctrl+Delete`.

A program on the Kitty keyboard protocol gets each key with the number the
protocol gives it. A key the protocol has no number for goes in its legacy
form. Caps Lock, Num Lock and a modifier key pressed alone reach that program
only when it asks for every key.

### Shift+Up, Shift+Down, Shift+PageUp and Shift+PageDown

`shift+up` and `shift+down` scroll the pane into its history. They do this
only when all of these are true:

- The program is on the main screen.
- The program did not turn on a mouse mode.

`shift+pgup` and `shift+pgdown` follow the same rules, but scroll one visible
pane page at a time. In other panes, tuios sends the keys to the program.
Programs that use the full screen, such as nvim, less and htop, get them. When
the pane is in copy mode, the keys scroll. This is the same rule as the mouse
wheel, and the same rule as kitty.

To change the keys, set `terminal_scroll_up`, `terminal_scroll_down`,
`terminal_scroll_page_up` and `terminal_scroll_page_down` in
`[keybindings.terminal_mode]`.

## macOS

Option is a compose key on macOS unless the terminal is told otherwise. An
Option chord then arrives as a character, not as Alt. Terminal.app and iTerm2
work like this until you change their settings.

The same character can come from two keys. On a US keyboard, Option+3 types
`£`. On a UK keyboard, Shift+3 types `£`. tuios reads the keyboard layout of
the Mac when it starts:

- On a US or ABC layout, tuios runs the `opt+` binding for the character.
  Option+3 types `£` and switches to workspace 3.
- On any other layout, the character goes to the pane. tuios also does this
  when it cannot read the layout.

If you change the layout while tuios runs, tuios reads it again when such a
character arrives and the last read is more than 30 seconds old. The new
layout applies from the next key. A tuios that serves SSH or web clients from
a Mac uses the layout of that Mac.

`keyboard_layout` overrides the layout that tuios reads. With
`keyboard_layout = "us"`, tuios runs the binding. With
`keyboard_layout = "other"`, the character goes to the pane.

To use the `opt+` bindings on every layout, set your terminal to send Option
as Alt. See [The fix](#the-fix).

Some terminals, such as Ghostty and kitty, send the character and also report
Alt. tuios then runs the `opt+` binding on every layout. For example,
Option+8 types `•` and switches to workspace 8.

To set the behaviour yourself, use `option_glyphs`:

```toml
[keybindings]
option_glyphs = "auto"   # auto, alt, bind, type
```

- `auto` uses the layout of the Mac, as above. This is the default.
- `alt` runs the binding only when the terminal reports Alt.
- `bind` always runs the binding. Use it only on a US keyboard.
- `type` always sends the character to the pane. Use it if you type
  characters such as `#`, `•` or `{` with Option.

Two kinds of chord cannot be read:

- **Dead keys.** Option+e, i, n, u and backtick emit nothing at all until a
  second key ends the composition. `alt+n` is bound to "next pane" in terminal
  mode, and on a stock macOS terminal it takes two presses.
- **Rewritten chords.** Option+Left and Option+Right are sent as the readline
  word motions, `ESC b` and `ESC f`. Nothing in what arrives says an arrow key
  was pressed. Ghostty ships keybinds that do this, and they win even with
  Option-as-Alt turned on.

Command chords never reach a program inside a terminal at all; macOS routes
them to the menu bar.

### The fix

Turn on your terminal's Option-as-Alt setting:

| Terminal | Setting |
|---|---|
| Ghostty | `macos-option-as-alt = true` in `~/.config/ghostty/config` |
| Terminal.app | Settings, Profiles, Keyboard, tick "Use Option as Meta Key" |
| iTerm2 | Settings, Profiles, Keys, set Left Option key to "Esc+" |
| kitty | `macos_option_as_alt yes` in `~/.config/kitty/kitty.conf` |
| WezTerm | `send_composed_key_when_left_alt_is_pressed = false` |
| Alacritty | `option_as_alt = "Both"` under `[window]` |
| VS Code | turn on `terminal.integrated.macOptionIsMeta` |
| Tern | set `option_as_alt` in Tern's `settings.json` |

Ghostty needs two more lines, because its own keybinds rewrite the arrows
before any encoding happens:

```
keybind = alt+left=unbind
keybind = alt+right=unbind
```

tuios shows this on screen one time, when an Option chord arrives as a
character and not as Alt. On a layout other than US or ABC it does not show
it, because the character can be text.

### One Option key for typing

Some terminals let you set the two Option keys differently. Use the left Option
key for tuios and the right Option key to type characters such as `#`, `•` or
`{`. In WezTerm:

```lua
config.send_composed_key_when_left_alt_is_pressed = false
config.send_composed_key_when_right_alt_is_pressed = true
```

In iTerm2, set Left Option key to "Esc+" and Right Option key to "Normal".
Then set this, so that the right Option key types characters into the pane:

```toml
[keybindings]
option_glyphs = "type"
```

The left Option key sends Alt and runs tuios bindings. The right Option key
types characters into the pane.

### What works without changing anything

The prefix. Every navigation command has a prefix binding, and the prefix is an
ordinary `ctrl` chord that no terminal interferes with:

| Keys | What it does |
|---|---|
| `ctrl+b` then an arrow | Focus the pane in that direction |
| `ctrl+b n` / `ctrl+b p` | Next and previous pane |
| `ctrl+b (` / `ctrl+b )` | Previous and next session |
| `ctrl+b K` / `ctrl+b J` | Previous and next agent pane |
| `ctrl+b a` | Launcher |
| `ctrl+b 0` to `ctrl+b 9` | Jump to a pane |

The prefix stays armed for half a second after a command worth repeating, so
`ctrl+b` then left left left walks three panes on one prefix press. This is
tmux's `repeat-time`, and `appearance.prefix_repeat_time` changes it. Zero
turns it off.

These actions repeat when you bind them under the leader: the focus moves,
`next_window`, `prev_window`, `next_workspace`, `prev_workspace`, the
`resize_pane_*` steps, the `resize_master_*` and `resize_height_*` steps, and
the `scroll_*` moves and width cycle. `ctrl+b o` and `ctrl+b O` repeat too.
Other actions run once.

`keybindings.repeat` sets your own list, as tmux `bind -r` does. The list
replaces the default list. An empty list turns repeat off:

```toml
[keybindings]
# n and p switch workspaces once, so the next n or p you type reaches the shell
repeat = ["terminal_focus_left", "terminal_focus_right", "focus_up",
          "focus_down"]

[keybindings.prefix_mode]
prefix_next_window = ["tab"]
prefix_prev_window = ["shift+tab"]
next_workspace = ["n"]
prev_workspace = ["p"]
```

An action in the list repeats only when a key runs it after the leader. tuios
warns about an entry with no such key, and about a misspelt action.

With `keybindings.lock` on, there is no repeat window in terminal mode. A
repeatable action keeps its menu open until you press `esc`, with no time
limit. The open menu takes only repeatable keys. Any other key goes to the
pane, and tuios locks again. See [Lock mode](#lock-mode).

Workspace switching on `opt+1` to `opt+9` works with no configuration on a
US or ABC keyboard layout. It also works in a terminal that reports Alt with
the character, such as Ghostty and kitty. On other layouts in Terminal.app
and iTerm2, Option+1 types its character and does not switch. Set the
terminal to send Option as Alt.

## Modes

Section: `[keybindings.mode_control]`. These keys work in window mode.

The default keys of this section are in [Default keys: Window mode](keybindings-defaults.md#window-mode).

To leave terminal mode, press <kbd>Ctrl</kbd>+<kbd>B</kbd> <kbd>Esc</kbd>, or the direct key from [Terminal mode](#terminal-mode).

`hold_window_mode` needs a terminal that speaks the Kitty keyboard protocol (Ghostty, kitty, WezTerm, foot, Alacritty), because only that protocol reports key releases. Bind it to an ordinary spare key, such as an unused function key from `f1` to `f12`. Binding a modifier such as `leftalt` also works, but then every keystroke in the session arrives as an escape code.

## Window mode

### Windows

Section: `[keybindings.window_management]`.

The default keys of this section are in [Default keys: Window mode](keybindings-defaults.md#window-mode).

Section `[keybindings.restore_minimized]` restores one minimized window by position:

The default keys of this section are in [Default keys: Window mode](keybindings-defaults.md#window-mode).

Section `[keybindings.system]` has one binding: <kbd>B</kbd> is `toggle_spotlight`, which lights one part of the screen and dims the rest. See [Spotlight](#spotlight).

### Workspaces

Section: `[keybindings.workspaces]`. There are nine workspaces. The modifier is <kbd>Option</kbd> on macOS and <kbd>Alt</kbd> elsewhere.

The default keys of this section are in [Default keys: Window mode](keybindings-defaults.md#window-mode).

`rename_workspace` opens the rename editor on the current workspace. It has no default key. <kbd>Ctrl</kbd>+<kbd>B</kbd> <kbd>w</kbd> <kbd>r</kbd> does the same from the prefix.

### Layout and snapping

Section: `[keybindings.layout]`.

The default keys of this section are in [Default keys: Window mode](keybindings-defaults.md#window-mode).

`resize_master_shrink_left` has no default because <kbd>,</kbd> opens settings. Bind it to a free key if you want it.

Corner snapping is on the [layout prefix](#layout-prefix), not on the bare digits.

### BSP splits

Also in `[keybindings.layout]`. See [BSP Tiling](https://tuios.dev/docs/bsp-tiling).

The default keys of this section are in [Default keys: Window mode](keybindings-defaults.md#window-mode).

The preselect keys use <kbd>Option</kbd> on macOS. The prefix menu has its own copies of the four split actions, and rebinding one set does not change the other.

## Terminal mode

Section: `[keybindings.terminal_mode]`. These keys work in terminal mode with no prefix. Everything else goes to the pane.

**Linux, others:**


The default keys of this section are in [Default keys: Terminal mode](keybindings-defaults.md#terminal-mode).

**macOS:**


The default keys of this section are in [Default keys: Terminal mode](keybindings-defaults.md#terminal-mode).


> **Alt+Left and Alt+Right cost you word motions.** Readline, fish and zsh use <kbd>Alt</kbd>+<kbd>←</kbd> and <kbd>Alt</kbd>+<kbd>→</kbd> to move a word at a time. To give them back, run `tuios keybinds free alt+left` and `tuios keybinds free alt+right`. <kbd>Ctrl</kbd>+<kbd>B</kbd> then an arrow still moves focus.

Plain <kbd>Ctrl</kbd>+<kbd>V</kbd> is not bound. It reaches the pane, so vim's visual block mode works.

<kbd>Shift</kbd>+<kbd>↑</kbd> and <kbd>Shift</kbd>+<kbd>↓</kbd> scroll the pane into its history only when the program is on the main screen and did not turn on a mouse mode. In other panes, TUIOS sends the keys to the program, so nvim, less and htop get them. In copy mode the keys scroll. This is the same rule as for the mouse wheel, and the same rule as in kitty. <kbd>Shift</kbd>+<kbd>PgUp</kbd> and <kbd>Shift</kbd>+<kbd>PgDn</kbd> follow the same rule, and scroll one page of the pane at a time.

### Middle-click paste

In terminal mode, a middle click pastes from the clipboard. It does not paste the primary selection. A program that uses the mouse, such as vim with `mouse=a`, lazygit or tmux, gets a plain middle press. In `[keybindings.terminal_mode]`, `middle` names the middle button. It takes `ctrl`, `alt` and `shift`, such as `ctrl+middle`. A binding with a modifier works over a program that uses the mouse too. Other tables do not accept `middle`.

```toml
[keybindings.terminal_mode]
# Paste only on ctrl+middle, and give the plain middle click to every program
terminal_paste_host = ["ctrl+shift+v", "super+v", "shift+super+v", "ctrl+middle"]
```

## Send files to another machine

- In the files list of the rail, the menu of a file has Send to machine. It copies the file to the receive folder of the machine you pick.
- When you paste one recent picture from your temporary folder into a remote pane, tuios sends it automatically. For other files, press `Enter` to send them or choose **Paste the path** to paste the original paths.

See [`tuios cp`](CLI_REFERENCE.md#tuios-cp) and [Copy files between machines](https://tuios.dev/docs/remote-hosts#copy-files-between-machines).

## Global keys

Section: `[keybindings.global]`. These keys work in window mode and terminal mode.

The default keys of this section are in [Default keys: Global](keybindings-defaults.md#global).

The **command palette** searches commands, sessions and windows. Start the query with `@` to filter panes by agent state (`@n` for needs input), or with `#` to search actions to rebind. Each row shows the key you bound to its action, such as `prefix+a`, and no key when the action has none. A change to the config shows the next time you open the palette.

The **app launcher** lists every executable on `$PATH`, ranked by use. <kbd>Enter</kbd> runs the selection in a new pane with no shell in between. <kbd>Tab</kbd> types the command into a new shell pane instead, so you can add arguments there.

Type the arguments after the program's name, such as `sleep 5` or `git log --oneline | head`. The list keeps the program that the first word picks. <kbd>Enter</kbd> then runs the whole line in a new shell pane, so quotes, pipes and variables work as in your shell. The pane keeps the shell after the program ends. <kbd>Tab</kbd> types the whole line and does not run it. The footer shows `space arguments`.

These two keys take <kbd>Ctrl</kbd>+<kbd>P</kbd> from fish and vim and <kbd>Alt</kbd>+<kbd>Space</kbd> from readline. Set an action to `[]` to give its key back. On macOS, <kbd>Option</kbd>+<kbd>Space</kbd> types a non-breaking space, so use <kbd>Ctrl</kbd>+<kbd>B</kbd> <kbd>a</kbd> for the launcher.

## Prefix commands

Press <kbd>Ctrl</kbd>+<kbd>B</kbd>, then the key. Section: `[keybindings.prefix_mode]`.

The default keys of this section are in [Default keys: Prefix (ctrl+b)](keybindings-defaults.md#prefix-ctrlb).

In terminal mode, pressing the leader twice sends one literal <kbd>Ctrl</kbd>+<kbd>B</kbd> to the pane.

The which-key popup that opens after the leader shows the keys of your config. A key that you rebind shows in its new place. An action that you unbind has no row. A row for a range of keys, such as `1-9`, shows only the keys that are bound. For example, if you unbind the key for workspace 5, the row shows `1-4/6-9`. Set `appearance.whichkey_enabled = false` to turn the popup off.

After a command worth repeating, such as an arrow, <kbd>o</kbd> or <kbd>O</kbd>, the prefix stays armed for 500 ms. <kbd>Ctrl</kbd>+<kbd>B</kbd> then <kbd>←</kbd> <kbd>←</kbd> <kbd>←</kbd> moves three panes. Change this with `appearance.prefix_repeat_time`. `0` turns it off.

### Window prefix

<kbd>Ctrl</kbd>+<kbd>B</kbd> <kbd>t</kbd>, then the key. Section: `[keybindings.window_prefix]`.

The default keys of this section are in [Default keys: Window prefix (ctrl+b t)](keybindings-defaults.md#window-prefix-ctrlb-t).

### Minimize prefix

<kbd>Ctrl</kbd>+<kbd>B</kbd> <kbd>m</kbd>, then the key. Section: `[keybindings.minimize_prefix]`.

The default keys of this section are in [Default keys: Minimize prefix (ctrl+b m)](keybindings-defaults.md#minimize-prefix-ctrlb-m).

### Workspace prefix

<kbd>Ctrl</kbd>+<kbd>B</kbd> <kbd>w</kbd>, then the key. Section: `[keybindings.workspace_prefix]`.

The default keys of this section are in [Default keys: Workspace prefix (ctrl+b w)](keybindings-defaults.md#workspace-prefix-ctrlb-w).

### Layout prefix

<kbd>Ctrl</kbd>+<kbd>B</kbd> <kbd>L</kbd>, then the key. Section: `[keybindings.layout_prefix]`.

The default keys of this section are in [Default keys: Layout prefix (ctrl+b L)](keybindings-defaults.md#layout-prefix-ctrlb-l).

Actions `resize_width_10` to `resize_width_40` and `resize_height_10` to `resize_height_40` also exist, with no default key.

Loading a layout moves the existing windows into place. It does not close any. Extra windows are minimized. `tuios layout` manages saved templates from the shell.

### Tape prefix

<kbd>Ctrl</kbd>+<kbd>B</kbd> <kbd>T</kbd>, then the key. Section: `[keybindings.tape_prefix]`. See [Tape Recording](https://tuios.dev/docs/tape-recording).

The default keys of this section are in [Default keys: Tape prefix (ctrl+b T)](keybindings-defaults.md#tape-prefix-ctrlb-t).

While a tape plays, section `[keybindings.script]` is active: <kbd>Ctrl</kbd>+<kbd>P</kbd> is `script_pause` and pauses or resumes playback.

### Debug prefix

<kbd>Ctrl</kbd>+<kbd>B</kbd> <kbd>D</kbd>, then the key. Section: `[keybindings.debug_prefix]`.

The default keys of this section are in [Default keys: Debug prefix (ctrl+b D)](keybindings-defaults.md#debug-prefix-ctrlb-d).

## Session rail

Section: `[keybindings.sidebar]`. Active while the rail has the keyboard: press <kbd>s</kbd> in window mode, or <kbd>Ctrl</kbd>+<kbd>B</kbd> <kbd>e</kbd>.

The default keys of this section are in [Default keys: Sidebar](keybindings-defaults.md#sidebar).

When the cursor is on a row in the files section, section `[keybindings.sidebar_files]` answers first:

The default keys of this section are in [Default keys: Sidebar files](keybindings-defaults.md#sidebar-files).

See [The files section](CONFIGURATION.md#the-files-section).

When the cursor is on an agent row, section `[keybindings.sidebar_agents]` answers first. So <kbd>r</kbd> and <kbd>x</kbd> act on the agent there, and keep their rail meaning on every other row:

The default keys of this section are in [Default keys: Sidebar agents](keybindings-defaults.md#sidebar-agents).

<kbd>Enter</kbd> on the `+N at rest` line shows the agent rows folded there.

### Next and previous session

`next_session` and `prev_session` go to the next or previous session on this machine, in the order the rail's sessions section draws them. They wrap at the ends. They skip the sessions that a folded repository group hides, as the rail's cursor does. A main checkout's session that is the group's row stays in the cycle. From a session inside a folded group, they go to the row above or below the group.

The default keys are <kbd>Alt</kbd>+<kbd>Shift</kbd>+<kbd>N</kbd> and <kbd>Alt</kbd>+<kbd>Shift</kbd>+<kbd>P</kbd>, and <kbd>Ctrl</kbd>+<kbd>B</kbd> <kbd>)</kbd> and <kbd>Ctrl</kbd>+<kbd>B</kbd> <kbd>(</kbd>.

`switch_session_1` to `switch_session_9` open the session with that number in the rail. A fold does not change the numbers, so the number of a hidden session still opens it.

## Inbox and mailbox

The [agents view](https://tuios.dev/docs/agent-inbox#the-agents-view) shows every agent, and the Inbox items are its Needs you group. Open it with <kbd>Ctrl</kbd>+<kbd>B</kbd> <kbd>i</kbd>. Its keys are in `[keybindings.inbox]`:

The default keys of this section are in [Default keys: Inbox](keybindings-defaults.md#inbox).

With marks, <kbd>r</kbd> replies to each marked agent, <kbd>1</kbd> lists the approvals to allow, <kbd>3</kbd> rejects them, <kbd>d</kbd> dismisses and <kbd>z</kbd> snoozes. See [Many agents at once](https://tuios.dev/docs/agent-inbox#many-agents-at-once).

A key new in the agents view yields to your own: when your `[keybindings.inbox]` already gives <kbd>n</kbd>, <kbd>R</kbd>, <kbd>a</kbd>, <kbd>x</kbd> or another new key to an action, that action keeps it. `tuios keybinds doctor` lists each one. A config that kept the old default `inbox_deny_reason = ["n"]` moves it to <kbd>R</kbd>, so <kbd>n</kbd> starts a new agent.

On an approval the Inbox holds for you, <kbd>1</kbd> allows it once, <kbd>2</kbd> always allows it and <kbd>3</kbd> rejects it. On a question put with `ask-human`, a digit picks that answer. The digits are not bindings.

The prompt that <kbd>Space</kbd> opens has its own section, `[keybindings.inbox_peek]`:

The default keys of this section are in [Default keys: Inbox prompt](keybindings-defaults.md#inbox-prompt).

A digit chooses that numbered option of the prompt.

The mailbox (<kbd>m</kbd> in the Inbox) uses `[keybindings.mail]`: <kbd>j</kbd>/<kbd>k</kbd> (`mail_down`, `mail_up`), <kbd>PgDn</kbd>/<kbd>PgUp</kbd> (`mail_page_down`, `mail_page_up`), <kbd>Enter</kbd> opens a thread (`mail_open`), <kbd>r</kbd> replies (`mail_reply`), <kbd>y</kbd> copies the message in view (`mail_copy`), <kbd>o</kbd> goes to the pane (`mail_focus_pane`), <kbd>n</kbd> writes a new message to an agent (`mail_new`) and <kbd>Esc</kbd> or <kbd>q</kbd> goes back (`mail_back`).

The reply editor and the message editor take every key. <kbd>Enter</kbd> sends, <kbd>Ctrl</kbd>+<kbd>J</kbd> or <kbd>Shift</kbd>+<kbd>Enter</kbd> adds a line, <kbd>Ctrl</kbd>+<kbd>V</kbd> attaches the clipboard image, <kbd>@</kbd> names an agent, a pane or a file, <kbd>↑</kbd> and <kbd>Ctrl</kbd>+<kbd>R</kbd> bring back an earlier reply, and <kbd>Ctrl</kbd>+<kbd>G</kbd> opens `$EDITOR`. These keys are not bindings. The full list is in [The reply editor](https://tuios.dev/docs/agent-inbox#the-reply-editor).

The footers name whatever key your config binds. Until an agent has been seen, the prefix menu, the help and the palette leave out the agent keys and entries, so a person who runs no agents is not shown them. The keys work before that too, except <kbd>Ctrl</kbd>+<kbd>B</kbd> <kbd>O</kbd>, which types <kbd>O</kbd> into the pane until then.

### Next and previous agent

`next_agent` and `prev_agent` go to the next or previous agent pane, in the order the rail's agents section lists them. They wrap at the ends. From a pane with no agent, they go to the first and the last. An agent in another session or workspace is switched to.

The default keys are <kbd>Alt</kbd>+<kbd>Shift</kbd>+<kbd>J</kbd> and <kbd>Alt</kbd>+<kbd>Shift</kbd>+<kbd>K</kbd> (with <kbd>Option</kbd> on macOS), and <kbd>Ctrl</kbd>+<kbd>B</kbd> <kbd>J</kbd> and <kbd>Ctrl</kbd>+<kbd>B</kbd> <kbd>K</kbd>. The chords also work in terminal mode and while the rail has the keyboard.

## Lists and the settings page

Every list moves the same way: the palette, the launcher, the settings page, the Inbox, the mailbox, the keybind manager, the theme editor, the pickers, go-to, the navigator, the menus and the tape manager. The keys are the `[keybindings.lists]` section, and a list's footer names the keys that section binds.

The default keys of this section are in [Default keys: Lists](keybindings-defaults.md#lists).

Set `appearance.wrap_lists = false` to stop at the ends instead of wrapping. The theme editor and the keybind manager keep a cursor for each tab, so a tab you come back to is on the row you left.

Every short text field, such as a filter, a search or the rename dialog, has a caret and takes the same keys as the agent answer fields:

The default keys of this section are in [Default keys: Lists](keybindings-defaults.md#lists).

In a list's filter, <kbd>Home</kbd> and <kbd>End</kbd> move the list, and in the settings and help searches <kbd>←</kbd> <kbd>→</kbd> keep their own meaning, so there the caret moves on the other keys. The agents view's answer fields also undo with <kbd>Ctrl</kbd>+<kbd>Z</kbd>, select with <kbd>Shift</kbd> and a move key, and wrap a long line.

### List keys

The movement keys are in the `[keybindings.lists]` section. Each action takes the keys that do it:

| Action | Default keys |
|---|---|
| `list_up` | `up`, `ctrl+p`, `k` |
| `list_down` | `down`, `ctrl+n`, `j` |
| `list_page_up` | `pgup` |
| `list_page_down` | `pgdown` |
| `list_first` | `home`, `g` |
| `list_last` | `end`, `G` |

A key that is one printable character is a letter key. Only a list with no filter to type into reads it. A list with a filter keeps its letters for the filter. To move on <kbd>Ctrl</kbd>+<kbd>J</kbd> and <kbd>Ctrl</kbd>+<kbd>K</kbd> as well as the arrows:

```toml
[keybindings.lists]
list_down = ["down", "ctrl+j"]
list_up   = ["up", "ctrl+k"]
```

An action that you set replaces its default keys. The example above gives `ctrl+n`, `ctrl+p`, `j` and `k` back to the pane or the filter. An action that you leave out keeps its defaults. `list_page_down = []` unbinds it.

The settings page (<kbd>,</kbd> in window mode, or <kbd>Ctrl</kbd>+<kbd>B</kbd> <kbd>,</kbd>) reopens on the tab, row and search you left it on:

The default keys of this section are in [Default keys: Lists](keybindings-defaults.md#lists).

A row whose value differs from its default has a dot after its name, including the hand-drawn rows such as the theme and shared borders, which have no reset. See [The in-app settings page](CONFIGURATION.md#the-in-app-settings-page) for the search.

The key hints at the foot of a panel stay on one row. When they do not fit, they get shorter in steps. First, `ctrl+` becomes `^`, `alt+` becomes `M-` and `shift+` becomes `S-`. Then the least important hints go, one whole hint at a time. The way out, such as `esc`, stays. Only when the most important hints still do not fit do their labels go, from the last hint back. A hint is never cut in the middle of a word.

### Delete a word

<kbd>Alt</kbd>+<kbd>Backspace</kbd>, <kbd>Ctrl</kbd>+<kbd>W</kbd> and <kbd>Ctrl</kbd>+<kbd>Backspace</kbd> delete the last word of a short text field, such as a filter or the rename dialog. The keys skip the characters at the end that are not part of a word, then take the word. A word is letters, digits and `_`. So `src/dir1/dir2` becomes `src/dir1/`, then `src/`, then nothing.

## Leave copy mode, and other keys

- <kbd>Enter</kbd> leaves copy mode and gives the pane the keyboard back. From a selection it copies the selection first, as <kbd>y</kbd> does and as tmux's copy-mode-vi does. In the search prompt and after <kbd>f</kbd> or <kbd>t</kbd>, <kbd>Enter</kbd> still runs the search. The action is `copy_mode_exit`. Set `copy_mode_exit = []` in `[keybindings.copy_mode]` to give <kbd>Enter</kbd> its old meaning, which was nothing.
- <kbd>Ctrl</kbd>+<kbd>C</kbd> leaves copy mode from normal mode, a selection, the search prompt or <kbd>f</kbd>/<kbd>t</kbd>. Nothing is copied.
- In a <kbd>v</kbd> or <kbd>V</kbd> selection, <kbd>o</kbd> moves the copy cursor to the other end of the selection. The selected text does not change. If the other end is outside the pane, the pane scrolls to show it.
- `terminal_focus_left`, `terminal_focus_right`, `terminal_focus_up` and `terminal_focus_down` also work in copy mode. In window mode, the window mode focus keys work. Focus moves to the next pane, and the old pane stays in copy mode. A focus key that copy mode also uses keeps its copy mode action. A key under the leader does not work in copy mode, because copy mode uses <kbd>Ctrl</kbd>+<kbd>B</kbd> for page up.

## Search in copy mode

The prompt shows `/` or `?` for the direction. The search starts at the copy cursor. When no match is found in that direction, the search continues from the other end of the buffer. <kbd>n</kbd> and <kbd>N</kbd> also start at the copy cursor. After you move the cursor, they find the nearest match. When a search finds more than 1000 matches, the prompt shows `1000+`.

In a selection, <kbd>/</kbd> and <kbd>?</kbd> open the same prompt. The selection stays on the screen. Each match moves the copy cursor, and the end of the selection moves with it, as in tmux. <kbd>Enter</kbd> keeps the selection with its new end. <kbd>Esc</kbd> puts the cursor and the end back. <kbd>n</kbd> and <kbd>N</kbd> also move the end of the selection to the next match. Then <kbd>y</kbd> copies the selection.

Two actions start copy mode and open the search prompt with one key. They have no default key.

| Action | Palette entry | Does |
|--------|---------------|------|
| `copy_mode_search_forward` | `Copy mode: search forward` | Start copy mode and open the `/` prompt |
| `copy_mode_search_backward` | `Copy mode: search backward` | Start copy mode and open the `?` prompt |

They do the same as tmux `bind-key b copy-mode \; send-keys ?`. Bind one in any section. This example puts the backward search on <kbd>Ctrl</kbd>+<kbd>B</kbd> <kbd>/</kbd>:

```toml
[keybindings.prefix_mode]
copy_mode_search_backward = ["/"]
```

If the pane is already in copy mode, the action opens the prompt and does not move the cursor. In multi copy mode, the prompt opens in each pane of the mode.

In copy mode, only a key in the `global`, `terminal_mode` or `window_management` section starts the action. A key after the leader does not, because copy mode uses <kbd>Ctrl</kbd>+<kbd>B</kbd> for page up. In copy mode, <kbd>/</kbd> and <kbd>?</kbd> open the same prompts.

TUIOS cannot put two actions on one key. `tuios send-keys` cannot do it either, because a key from `send-keys` does not go to copy mode.

## Mouse

| Gesture | Does |
|---------|------|
| Click a pane | Focus it |
| Double-click a pane | In window mode, also start typing in it. `appearance.click_to_type` makes it a single click, or turns it off |
| Drag a title bar | Move the window. In tiling, drop it on the middle of a pane to swap the two. In BSP, drop it on the edge of a pane to split that pane. See [Moving a window with the mouse](https://tuios.dev/docs/bsp-tiling#moving-a-window-with-the-mouse) |
| <kbd>Alt</kbd> + drag | Move the window from anywhere inside it (`appearance.alt_drag`) |
| Right-drag | Resize the window |
| Right-click | In window mode, open the menu for the pane, the dock or the desktop |
| <kbd>Shift</kbd> or <kbd>Ctrl</kbd> + right-click | Open the pane menu even when the program in the pane uses the mouse |
| Title bar buttons | Minimize, zoom or close |
| Click a dock item | Restore a minimized window |
| Wheel up | Enter copy mode and scroll, when the program is not using the mouse |
| Middle click | In terminal mode, paste from the clipboard. See [Middle-click paste](#middle-click-paste) |
| Drag the right border | Scroll with the scrollbar |
| Hover a link | Show where it goes. The label shows the real target, also when the text on the screen is different |
| <kbd>Ctrl</kbd> + click a link | Open it. <kbd>Shift</kbd>+click also opens it, but most terminals keep it for their own selection. See [Links](https://tuios.dev/docs/links) |

In floating mode, drop a window on a screen edge to snap it: the left or right edge for a half, a corner for a quarter, the top center for the full screen.

In copy mode, a click moves the cursor and a drag selects. Dragging past the top or bottom of the pane scrolls.

<kbd>Ctrl</kbd>+drag still moves the pane. A link opens only when the pointer does not move. `appearance.link_click` sets which click opens a link.

## Menus over the rail, the Inbox and other overlays

`open_menu:NAME` also works in the sections of an overlay: `sidebar`,
`sidebar_files`, `sidebar_agents`, `quick_look`, `quick_look_inside`, `inbox`,
`inbox_peek`, `mail`, `transfers` and `review`. The menu opens over the
overlay, and its keys run that overlay's own actions, so name actions of the
same section.

```toml
[keybindings.inbox]
"open_menu:triage" = ["x"]

[menus.triage]
title = "Triage"
items = [
  { action = "inbox_dismiss", key = "d" },
  { action = "inbox_snooze", key = "s" },
  { action = "inbox_close", key = "c" },
]
```

In the Inbox, `x d` dismisses the selected item and `x c` closes the Inbox.
`esc` closes the menu and leaves the overlay open, and the next key is the
overlay's own again. A menu that the overlay's menu opens runs over the same
overlay. A sticky menu stays open while the overlay does. Copy mode is not one
of these sections: bind its menus in `terminal_mode` or under the leader.

## Keybind presets

`keybindings.preset` gives the keys of tmux, GNU screen or zellij after the leader:

```toml
[keybindings]
preset = "tmux"
```

Or press <kbd>U</kbd> in window mode, or pick "Keybind preset" in the command palette. The picker shows each preset with three of its keys, and the keys that the program in your pane loses to it. Press <kbd>Enter</kbd> to use the preset. Or run `tuios keybinds preset tmux`. `tuios keybinds preset` shows the preset in use, and `tuios keybinds preset list` shows them all.

| Preset | Leader | What it does |
|--------|--------|--------------|
| `tuios` | <kbd>Ctrl</kbd>+<kbd>B</kbd> | The TUIOS keys. This is the default |
| `tmux` | <kbd>Ctrl</kbd>+<kbd>B</kbd> | tmux 3.8's keys after the leader |
| `screen` | <kbd>Ctrl</kbd>+<kbd>A</kbd> | GNU screen's keys after the leader |
| `i3` | `ctrl+b` | Use Super in terminal mode for i3 and sway shortcuts. |
| `zellij` | <kbd>Ctrl</kbd>+<kbd>G</kbd> | zellij's unlock-first keys. After the leader, <kbd>p</kbd> opens the window menu, <kbd>t</kbd> the workspace menu, <kbd>s</kbd> copy mode and <kbd>o</kbd> go-to on the sessions. The next key runs one action. It turns on [lock mode](#lock-mode) |

- A preset changes the leader, the keys after the leader and the terminal-mode keys. Window mode, the rail, copy mode and the agents view keep the TUIOS keys.
- A TUIOS feature whose key the preset uses moves to the TUIOS menu. Press the leader, then <kbd>Ctrl</kbd>+<kbd>T</kbd>, then the key it had.
- Your own bindings win over the preset. `tuios keybinds doctor` lists each preset key that your bindings take.
- `tuios keybinds cheatsheet tmux` shows the keys that work as in tmux, the TUIOS keys that moved, and what tmux has that TUIOS does not.

## Palette commands you can bind

Every row of the command palette runs an action, so you can bind any of them, and name them in a tape. These have no default key:

| Action | Does |
|---|---|
| `new_window_on_host` | Open a new window on another machine |
| `toggle_shared_borders` | Toggle shared borders between neighbouring panes |
| `next_saved_layout`, `prev_saved_layout` | Load the next or the previous saved layout |
| `layout_bsp`, `layout_master_stack`, `layout_scrolling`, `layout_off` | Tile the workspace as a BSP tree, as master and stack, or as scrolling columns, or turn tiling off |
| `clear_multifocus` | Take every pane out of multifocus |
| `multi_copy_mode` | Copy mode in every pane of the multifocus set |
| `all_windows` | Show every window of every workspace |
| `theme_picker`, `look_picker` | Choose a theme, or a look: a theme with its borders and dock |
| `edit_theme` | Edit the current theme |
| `share_look` | Share my look |
| `toggle_focus_follows_mouse` | Toggle focus follows mouse |
| `add_machine` | Add a machine |
| `open_mailbox` | Open the agents' mailbox |
| `dispatch_pause`, `dispatch_resume` | Pause all task dispatch, or start it again |

Put the key in a section where it should work, such as `window_management` or `global`:

```toml
[keybindings.window_management]
layout_bsp = ["alt+b"]

[keybindings.global]
theme_picker = ["alt+t"]
```

The palette shows each row's key once you bind it.

## Customizing

Bindings live in the sections under `[keybindings]` in `config.toml`, listed below. Each action takes a list of keys.

```toml
[keybindings]
leader_key = "ctrl+a"

[keybindings.window_management]
new_window = ["n", "ctrl+t"]
close_window = []          # unbind: the key goes back to the pane
```

An empty list and a missing line are different. A missing action gets its default back at the next load. An empty list stays empty. Key syntax and every section are on the [Configuration](CONFIGURATION.md#keybindings-the-keybindings-table) page.

The `[keybindings]` sections can also be in a file that `config.toml` includes, or in a file in `config.d`. The tables merge key by key. A `[[keybindings.command]]` entry in a later file changes the earlier entry with the same `name`, or with the same `key` when one of them has no name. Add `disabled = true` to an entry to remove the earlier entry that it matches. The keybind manager and `tuios keybinds unbind` write a change to the file that sets the action. See [Split the Config](https://tuios.dev/docs/config-files).

### Keys TUIOS cannot read

TUIOS ignores a key that it cannot read, such as `ctrl+nope`, and loads the rest of the file. `tuios keybinds doctor` reads the config the same way as the running app. The leader, the conflicts and the keys taken from the pane in the report are the ones that TUIOS uses.

The doctor lists the ignored keys under `KEYS TUIOS CANNOT READ`, grouped by file. Each line names the key, the problem, the section and the action. It also says what TUIOS does instead. This report is for a file with a bad leader, a bad `new_window` key and an `opt+1` key:

```
tuios keybinds: 2 keys tuios cannot read, 7 keys a guest wants
leader: ctrl+b

KEYS TUIOS CANNOT READ (certain)
  tuios ignores these keys.
  Correct them in config.toml.
    hyper+a                invalid modifier: hyper [keybindings.leader_key]. The leader is ctrl+b until you correct it.
    ctrl+nope              unknown special key: nope [window_management.new_window]. new_window uses its default key, n.

OPT KEYS READ AS ALT (certain)
  For information. tuios reads opt+ as alt+ on this system. Nothing needs a change.
  opt+1                  read as alt+1 [workspaces.switch_workspace_1]
```

An action with no other key gets its default key. If another action already has that default key, the line says so, and the action has no key. Correct each key in the file that the doctor names.

Keys spelled with `opt+` are under `OPT KEYS READ AS ALT`. They are for information. You do not need to change them.

See [When a key is wrong](CONFIGURATION.md#when-a-key-is-wrong).

`tuios keybinds browse` opens the rows of `tuios keybinds list --json` in an explorer. Press <kbd>/</kbd> to search, and <kbd>Tab</kbd> or a click on a tab to show one scope. The detail pane shows the keys, the action, the scope and the description. <kbd>q</kbd> or <kbd>Esc</kbd> leaves it. Add a search to start with it: `tuios keybinds browse spotlight`. `tuios keybinds list` prints plain text, on a terminal too.

The **keybind manager** (<kbd>Ctrl</kbd>+<kbd>B</kbd> <kbd>k</kbd>) shows the same analysis in four tabs: Bindings, Conflicts, Guests and Record. Each tab keeps its place. Record captures the next key you press. On a binding, <kbd>Ctrl</kbd>+<kbd>D</kbd> removes it and <kbd>Ctrl</kbd>+<kbd>X</kbd> takes its key off every action. The first row of Bindings is the leader. To change the leader, select that row, press <kbd>Ctrl</kbd>+<kbd>R</kbd>, press the new key, then press <kbd>Enter</kbd>. A key that an action uses in global, window or terminal mode is refused. Free that key first.

> **Keybinding edits apply at once.** A keybinding saved in `config.toml` works at the next key press in the running client. You do not need to restart TUIOS or attach again. Changes made with the keybind manager also apply at once.

> **keybinds list-custom does not report leader_key.** `tuios keybinds list-custom` compares every keybinding section. It does not report `leader_key`. Use `tuios keybinds doctor` or read the file for that.
