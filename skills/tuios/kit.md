# Build a terminal UI: kit in a script, or a TML app

Pick the tool by the job:

- A script needs one answer or one picture: `tuios kit`. It is also a small
  binary of its own, `kit` (`go install tuios.dev/ui/cli/cmd/kit@latest`).
- A screen stays open and updates from commands: a TML app, run with
  `tuios tml run app.tml` or `kit run app.tml`.
- You show a result to the person in tuios: read the `tml` topic.

Both work in any terminal, in a tuios pane, and over SSH. Neither needs the
daemon.

## kit in a script

The UI draws on the terminal. Standard input is data. The answer goes to
standard output, so `x=$(tuios kit choose ...)` works.

| Command | Does | Example |
| --- | --- | --- |
| `confirm` | Asks yes or no | `tuios kit confirm "Deploy?" && make deploy` |
| `choose` | Picks lines, `--multi` for more than one | `git branch --format='%(refname:short)' \| tuios kit choose` |
| `filter` | Type to find a line, `--free` keeps typed text | `ls \| tuios kit filter --free` |
| `input` | One line of text, `--password` hides it | `name=$(tuios kit input --header "Branch name")` |
| `write` | Text on several lines, ctrl+d ends | `msg=$(tuios kit write --header "Commit message")` |
| `table` | CSV, TSV or JSON, sort, pick a row as CSV | `tuios kit table < pods.csv` |
| `spin` | Runs a command with a spinner | `tuios kit spin --title "Tests" -- go test ./...` |
| `chart` | Draws numbers: line, area, bar, spark | `printf 'mon 12\ntue 30\n' \| tuios kit chart --kind bar` |
| `run` | Runs a TML app | `tuios kit run app.tml` |

Exit status: 0 for yes or an answer, 1 for no or nothing chosen, 2 for a bad
command line, 130 for esc or ctrl+c. `spin` exits with its command's status.
`table --print` and `chart` print a still picture, and so does `table` when
there is no terminal. `--accent '#e0af68'` or `KIT_ACCENT` sets the accent.

Do not run an interactive kit command in your own pane to ask the person. Use
`tuios ask-human` or a TML surface (`tml` topic). kit is for scripts the
person runs.

## A TML app

A TML app is one `.tml` file: the components of the `tml` topic, plus
commands that fill the state.

- `<data bind="state.x" cmd="..." every="5s" format="json"/>` runs `cmd`
  with `sh -c` and puts its output at `state.x`. `format` is `json`,
  `lines` (a list of strings), `csv` (a list of objects, numbers as numbers)
  or `text`. Without `every` it runs once. A failure sets `state.x_error`.
- `run('state.out', ['git', 'log', state.branch])` runs a command on a key or
  a click and puts its output at `state.out`. A list runs with no shell, so
  state values cannot inject shell code. Never build a shell string from
  state. While it runs, `state.out_running` is true. A failure sets
  `state.out_error`.
- `refresh('state.x')` runs the data command for `state.x` again.
- `<code value="{state.out}"/>` shows command output.
- `close(v)` ends the app, and `tml run` prints `v` as JSON.
- Give every path a starting value in `<state>`, so the first frame draws.

Trust: `tml run` asks the person before the first run of each command, and
shows it. A changed command asks again. `--allow-commands` runs them without a
question: use it only for a file you wrote. `tuios tml show` runs no commands. A
data element and a run action there do nothing. `--no-commands` shows a file
without running its commands.

Build a standalone app with `tuios tml build app.tml -o app`.
Run `./app --commands` to list its commands. Use `./app --no-commands` to preview it.
Use `./app --allow-commands` only with a design you trust.

Export Go source with `tuios tml export app.tml --go myapp`.
Add code to `onClose` in `myapp/main.go`. Run `go build` in `myapp`.

A status board:

```xml
<tml version="1" title="Disk">
  <state>{"disks": [], "when": ""}</state>
  <data bind="state.disks" cmd="df -h --output=target,size,used,pcent -x tmpfs -x devtmpfs | sed -E 's/ +/,/g; 1s/.*/mount,size,used,use/'" every="10s" format="csv"/>
  <data bind="state.when" cmd="date +%H:%M:%S" every="10s"/>
  <col gap="1" pad="1">
    <row gap="2"><heading>Disks</heading><spacer/><text role="mute">{state.when}</text></row>
    <table rows="state.disks">
      <column field="mount" title="Mount" w="fill"/>
      <column field="size" title="Size" align="right"/>
      <column field="used" title="Used" align="right"/>
      <column field="use" title="Use" align="right"/>
    </table>
    <row gap="2">
      <button key="r" on-press="refresh('state.disks')">Refresh</button>
      <spacer/><text role="mute">q quit</text>
    </row>
  </col>
</tml>
```

A tool with buttons:

```xml
<tml version="1" title="Git">
  <state>{"log": [], "out": ""}</state>
  <data bind="state.log" cmd="git log -n 6 --format='%h  %ar  %s'" format="lines"/>
  <col gap="1" pad="1">
    <heading>Recent commits</heading>
    <list items="state.log" as="l"><text wrap="none">{l}</text></list>
    <row gap="2">
      <button key="s" kind="primary" on-press="run('state.out', ['git', 'status', '--short'])">Status</button>
      <button key="d" on-press="run('state.out', ['git', 'diff', '--stat'])">Diff stat</button>
    </row>
    <code if="state.out != ''" value="{state.out}"/>
  </col>
</tml>
```

A question that a script reads:

```xml
<tml version="1" title="Release">
  <state>{"kind": "patch"}</state>
  <col gap="1" pad="1">
    <text>Which release?</text>
    <row gap="2">
      <button key="p" kind="primary" on-press="close('patch')">Patch</button>
      <button key="m" on-press="close('minor')">Minor</button>
      <button key="esc" on-press="close()">Cancel</button>
    </row>
  </col>
</tml>
```

`kind=$(tuios tml run release.tml)` gives `"patch"` or `"minor"`.

## Check it before you hand it over

1. `tuios tml validate app.tml` prints each problem with the fix. Fix them
   all.
2. `tuios tml render app.tml` prints the first frame as text, with the state
   in `<state>`. It runs no commands.
3. Run each `cmd` in a shell once and check that its output matches
   `format`.
