# Glyph Sets

A theme decides what colour TUIOS's chrome is. A glyph set decides what shape it
is: which corner the border turns, what the window controls are pictures of,
what a rule and a separator are drawn with, which mark the session rail wears on
the row you are on.

Everything here is one option, `appearance.glyphs`, plus a file format for
writing your own.

## Table of Contents

- [Selecting a Set](#selecting-a-set)
- [The Built-in Sets](#the-built-in-sets)
- [The Border](#the-border)
- [Writing a Set](#writing-a-set)
- [Roles](#roles)
- [Agent-State Marks](#agent-state-marks)
- [Cell Widths](#cell-widths)
- [What the Terminal Can Draw](#what-the-terminal-can-draw)
- [ASCII Mode](#ascii-mode)
- [Limitations](#limitations)

## Selecting a Set

By config file:

```toml
[appearance]
glyphs = "heavy"
```

At runtime, with no restart:

```bash
tuios set-config appearance.glyphs heavy
```

Press `,` in window mode to open Settings.
Under **Appearance**, select **Glyph set** below the theme rows.
Press Enter to search the sets.
Each row shows the corner, window controls and rail marks of one set.
Move the selection to preview the set.
The two lines below the picker show the role count and the roles that tuios skips.

To see what is available and what each one draws:

```bash
tuios list-glyphs
tuios list-glyphs heavy
```

## The Built-in Sets

| Id | What it is |
|---|---|
| `default` | What TUIOS ships: rounded frame, Nerd Font powerline caps, `✕` and `□` controls |
| `unicode` | Box drawing and geometric shapes for the frame, controls and marks, with no Nerd Font private-use glyphs among them, for a good font that is not a patched one. The dock icons below are not roles and are unaffected |
| `heavy` | One stroke weight heavier throughout, border and junctions included |
| `ascii` | Nothing outside 7-bit ASCII |

They are also the sets to `inherit` from when writing your own.

## The Border

A set may carry a border and most do not. The border that draws is whichever
`appearance.border_style` names, and `glyphs` is the value meaning "the active
set's":

```toml
[appearance]
glyphs = "heavy"
border_style = "glyphs"
```

A set could have been allowed to win whenever it defines a border, which is one
fewer thing to say. It would also mean selecting a set silently turned a setting
you had already made into a no-op, with nothing on screen to say why. Naming it
keeps both settings live.

A set that names only some of the border's runes gets the rounded border for the
rest, so "square corners, everything else as usual" is four lines.

## Writing a Set

Write `<id>.json` into `~/.config/tuios/glyphs/` (the exact path is printed by
`tuios list-glyphs`). Give it `inherits` to start from a built-in:

```json
{
  "display_name": "Mine",
  "inherits": "heavy",
  "bullet": "◦",
  "focus": "▐",
  "border": {
    "top_left": "╔",
    "top_right": "╗",
    "bottom_left": "╚",
    "bottom_right": "╝"
  }
}
```

Every field is optional. An absent `id` is taken from the filename, and an
absent role keeps whatever the inherited set says, falling through in the end to
the glyph TUIOS ships. Inheritance is followed up to eight levels and a loop
stops rather than hangs.

Select a new glyph set by its file name without the extension.

```bash
tuios set-config appearance.glyphs mine
tuios list-glyphs mine
```

After you edit a loaded file, open the glyph picker to reload it.
Run `tuios list-glyphs` to check the files on disk.

A file that does not parse is skipped rather than applied, and `list-glyphs`
reports it under `problems` with the reason.

## Roles

`tuios list-glyphs` prints the full list. In groups:

- **Window controls:** `close`, `maximize`, `minimize`, `dot` (the traffic-light
  disc), `pill_left`, `pill_right`
- **Rules and separators:** `rule` (the hairline, repeated), `separator` (the
  dock's gap between groups), `arrow_left`, `arrow_right` (overflow chevrons)
- **Rail marks:** `focus` ("you are here"), `marker` ("you are here" with
  `appearance.sidebar.row_style = "marker"`), `attention` ("this one wants a
  human"), `bullet` (a resting row), `add`, `collapse`, `expand`,
  `tree_branch` and `tree_last` (in front of a worktree session under its
  repository), `fold_open` and `fold_shut` (on a machine's group header in the
  sessions section, saying whether its rows are on screen under it)
- **Rail section icons:** `section_sessions`, `section_terminals`,
  `section_agents`, `section_files`, `section_git`, in front of the section
  headers with `appearance.sidebar.header_style = "icon"`
- **Files section:** `folder`, `parent` (the `..` row), `file`. These are what
  the rail's listing draws when `appearance.sidebar.file_icons` is off or the
  terminal is in ASCII mode; with icons on, a nerd font codepoint per file type
  is drawn over them, in the file type's own colour unless
  `appearance.sidebar.file_icon_colors` is off
- **Agent-state marks:** `state_working`, `state_needs_input`, `state_idle`,
  `state_done`, `state_errored`, `state_unknown`, `state_waiting` (an agent at
  rest whose subagents still run). See [Agent-State Marks](#agent-state-marks)
- **Scrollbar:** `scrollbar_thumb`, `scrollbar_track`
- **Text:** `ellipsis`, `sigil`, `dash_rule`
- **Border:** `border.top`, `border.bottom`, `border.left`, `border.right`, the
  four corners, and the five junctions `middle`, `middle_top`, `middle_bottom`,
  `middle_left`, `middle_right`

Roles are named for what they draw rather than where, because one role is
usually drawn in several places: `rule` is the pane's hairline and the dock's,
`bullet` is the rail's resting mark in both the full rail and the collapsed
strip.

`appearance.scrollbar.thumb` and `appearance.scrollbar.track` still exist and
still win over the set, because they are the narrower statement.

`scrollbar_thumb` also draws the scroll thumb of a rail section that
overflows, in the rail's edge rule, with no track. `appearance.scrollbar.thumb`
does not reach it: it is the pane bar's. With no set, the rail's thumb is `┃`,
and `#` under `--ascii-only`. A thumb that is the same glyph as the rule is
drawn as `█` instead (`#` under `--ascii-only`), so it still shows.

## Agent-State Marks

The `state_*` roles are the marks a pane's agent state wears on every surface
that shows one: the rail and its collapsed strip, the window title, the command
palette, go-to, the Inbox, the cockpit and
the dock's notifications. A role the set leaves alone keeps the mark TUIOS
ships (`●` working, `▲` needs you, `○` idle, `■` done, `×` errored, `□`
unknown, `◊` waiting), and the cockpit keeps its own design for it. Of the
built-in sets only `ascii` names them, with the ASCII forms below.

A mark may be one cell or two, so it can be an emoji:

```json
{
  "display_name": "Hands",
  "inherits": "default",
  "state_needs_input": "✋",
  "state_errored": "⛔",
  "state_working": "◆"
}
```

A mark at the head of a row and the gap after it take as many cells as the
widest mark the set draws, and one more. With the shipped marks, all one cell,
that is two cells: a mark and one blank. A set with a two-cell mark such as
`✋` makes it three, so `✋` keeps one blank before its name and a one-cell mark
two. The column follows the set rather than the rows on screen, so a pane
changing state never moves the names of the others. The names after the marks
therefore start in one column, on the rail and its subagent rows, in the
navigator, go-to, the palette, the Inbox and the cockpit; a row
with no mark leaves the whole column blank. The cockpit keeps two blanks after
a one-cell mark where it has room, and a two-cell mark takes the first of them,
so its names stay where the shipped marks put them:

```
▎✋ hand-pane
 ◆  work-pane
 ○  rest-pane
```

Where a mark does not lead a row, it is measured: a title, a count beside a
mark, the cockpit's header and a dock message are measured with the mark they
carry, and keep a space after it.
The collapsed strip has one column for a mark, so a two-cell mark there takes
the gutter cell beside it as well, and the strip's alarm badge keeps its count
and drops the mark when both do not fit.

Under `--ascii-only` a mark that is not 7-bit gives way to the ASCII form
(`*`, `!`, `o`, `#`, `x`, `?`, `%`).

## Cell Widths

Most roles must be exactly one cell, and a glyph that misses is dropped back to
the default with a line in `problems` saying so:

```bash
tuios list-glyphs mine --json | jq -r '.problems[]?'
```

```
glyph set mine: close is 2 cells wide and the layout budgets 1, so it keeps the default
```

For window controls, tuios budgets 1 cell for each glyph and adds the padding
itself. `tree_branch` and `tree_last` must be 3 cells wide, including the
trailing space. `separator`, `ellipsis`, `collapse`, and `expand` take any
width. Border runes must be 1 cell wide.

The `state_*` marks may be one cell or two. A mark must measure the same as a
whole and character by character, which refuses an emoji that is wide only
because of what follows it: `⚠` is one cell, and `⚠️` (with the emoji
variation selector), a skin tone or a joined family measure two cells as a
whole but are drawn one cell wide by some terminals, which would shift every
cell after the mark. A mark that is wide by itself, `✋`, `⛔` or `🔥`, is two
cells on every terminal.

No role may hold a control character or a byte that is not UTF-8: a glyph is
written into the frame as it is, so an escape in a set file would reach the
terminal as a sequence. Such a role keeps the default and is reported in
`problems` like a role of the wrong width.

## What the Terminal Can Draw

When the config names no glyph set and `--ascii-only` is not given, tuios reads
the client's environment when it starts and picks the glyphs the terminal can
draw:

- **A locale that is not UTF-8.** The first of `LC_ALL`, `LC_CTYPE` and `LANG`
  that is set decides. A value that does not name UTF-8 (`C`, `POSIX`,
  `en_US.ISO-8859-1`) means the terminal decodes bytes in another encoding,
  so tuios runs as if `--ascii-only` were given. None of the three set at all
  is not read as the C locale: a fresh container and a macOS terminal with
  locale variables turned off both draw UTF-8 fine.
- **`TERM=linux`, the Linux console.** Its font has box drawing and no Nerd
  Font icons, so the chrome takes the `unicode` set and the dock, notification
  and context menu icons take their ASCII forms.

The same rule applies to Nerd Font icons in names and titles: session names,
workspace names and pane titles. tuios shows them, one cell each. On the Linux
console and under `--ascii-only`, tuios removes them, because they show as
empty boxes there.

A glyph set in the config (`appearance.glyphs`, any value but the default) or
`--ascii-only` always wins. `tuios list-glyphs` prints what the terminal it
runs in would pick and why, and the client logs its choice with `--debug`.

The choice is made by each local client from the terminal it runs in, so two
clients on one session can draw different glyphs. Clients served by `tuios ssh`
and `tuios-web` are not detected this way: the server's environment says
nothing about the remote terminal.

## ASCII Mode

The `--ascii-only` flag tells tuios that the terminal displays only 7-bit ASCII. It overrides non-ASCII roles in your
active glyph set with ASCII fallbacks while keeping any roles already in ASCII.
To select the ASCII glyph set in `config.toml`, set `appearance.glyphs = "ascii"`.

`tuios list-glyphs <id>` prints `ascii-safe` when every role in the set is
7-bit ASCII (`"ascii": true` with `--json`).

## Limitations

- **The dock's semantic icons are not roles.** The mode chip, the window and
  workspace counts and the session controls are Nerd Font pictures of a meaning
  rather than shapes in a frame. `--ascii-only` replaces them when the font
  cannot draw them; a glyph set does not.
- **A set changes shape, not colour.** Every glyph is still drawn in the ink the
  contrast model picks for the surface it lands on, so a set cannot make chrome
  illegible. Colour is the theme's job.
- **Flat directory.** Only `*.json` files directly under the glyphs directory
  are loaded; subdirectories are ignored.
- **The hovered traffic-light symbols are fixed.** Hovered traffic lights
  always draw `⊗`, `⊖`, and `⊕` (or `x`, `-`, and `+` in ASCII mode).

## Related Documentation

- [THEMES.md](THEMES.md): the colour half of the same question
- [CONFIGURATION.md](CONFIGURATION.md): the config file and every other option
