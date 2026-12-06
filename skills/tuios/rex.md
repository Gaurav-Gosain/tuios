# tuios and Rex

Rex is a terminal app and server with tabs, splits and a command palette.
The tuios integration for Rex puts tuios actions in Rex's palette, and shows
tuios panes in Rex blocks with `tuios pane-view`. This topic is for an agent
that runs in Rex, or in a tuios pane that Rex shows.

## Where you run

| You see | You run in | Address |
| --- | --- | --- |
| `$TUIOS_ENV` is `1` | a tuios pane. Rex may show it in a block. | `$TUIOS_PANE_ID` |
| `$REX_BLOCK` is set and `$TUIOS_ENV` is not | a bare Rex block, with no tuios pane | the Rex block |

To find the Rex blocks that show your pane, read `rex_blocks` of your pane:

```sh
tuios list-windows --all --json
```

An empty `rex_blocks` means no Rex block shows the pane now.

## Report your state

Report your state with tuios, as in any pane. The Rex block that shows the
pane gets it as a status record: a dot or a progress pie on the tab, a row in
Rex's Activity view, and a notification when you need the person.

```sh
tuios set-agent-state working -m 'refactor payments'
tuios set-agent-state needs_input --kind approval -m 'approve make deploy'
tuios set-agent-state idle
```

## Open work in Rex

Each tuios action in Rex runs with `rex do`. With all its arguments, an action
asks nothing. Without them it asks the person in the Rex palette, and from a
script with no Rex app it fails with `no_client`. So always give every
argument.

`rex do` acts on the focused block of a Rex session. From a tuios pane, name
the session with `-s SESSION` and the block with `-b BLOCK`, a block of your
pane's `rex_blocks`.

| I want to | Run |
| --- | --- |
| Show a tuios pane in a new split | `rex do tuios_open_pane session=work window=build` |
| Show every pane of a session in a new tab | `rex do tuios_mirror_session session=work` |
| Open a session of another machine as tabs | `rex do tuios_host_open session=build:api` |
| Start several agents on one prompt, in one tab | `rex do tuios_fan count=3 prompt='Add a retry.' agent=claude folder=/src/app` |
| Open a saved tuios layout in a new tab | `rex do tuios_layout_load layout=three-up` |
| Watch a pane in a small corner view | `rex do tuios_pip session=work window=agent` |
| Close the corner view | `rex do tuios_pip off=true` |
| Copy files in a new split, with progress on the tab | `rex do tuios_cp src=/src/app/dist dst=build:` |
| Check which tuios the actions run | `rex do tuios_check` |

The fan action stops after 30 seconds. For a repository with a slow setup
hook, run `tuios fan` in a shell, then `tuios_mirror_session` on each session.

## Copy files

`tuios cp` in a Rex block reports the copy as one status record with the id
`tuios-cp`: working with the share of bytes done, then done or error. Rex
shows it on the tab and in its Activity view.

```sh
tuios cp ./dist build:
tuios transfers
```

## Check the integration

```sh
tuios integration status rex
```

It says whether Rex loaded the tuios actions, and whether `tuios.lua` is the
version that this tuios ships.

## Rules

1. Close only the blocks and the views that you opened.
2. Do not type into a Rex block with `rex send` or `rex send-key`. Use
   `tuios send-text` on the tuios pane, so the rules of `tuios --skill` hold.
3. A question in the Rex palette is for the person. Do not answer it.
