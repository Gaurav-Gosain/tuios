# kit

kit asks questions and shows data in a terminal, from a shell script. It
draws with the tuios.dev/ui component kit: themes that fit the terminal,
mouse and hover, real charts and sortable tables.

```sh
go install tuios.dev/ui/cli/cmd/kit@latest
```

tuios has the same commands as `tuios kit`.

## Commands

| Command | What it does |
| --- | --- |
| `kit confirm QUESTION` | Asks yes or no. The exit status is 0 for yes and 1 for no. |
| `kit choose [ITEM...]` | Shows a list to choose from. Type to filter. `--multi` lets the person mark more than one item. |
| `kit table < DATA` | Shows CSV, TSV or JSON as a table. Click a column head or press s to sort. Prints the chosen row as CSV. |
| `kit spin -- COMMAND` | Shows a spinner while the command runs. Prints the output when the command fails. |
| `kit chart < NUMBERS` | Prints a line, area, bar or spark chart of the numbers. |

The frame draws under the prompt and goes away when the command ends.
Standard input stays free for data, and the answer goes to standard output.
esc and ctrl+c cancel with status 130.

## Examples

```sh
kit confirm "Deploy to production?" && make deploy

git branch --format='%(refname:short)' | kit choose --header "Switch to" | xargs git switch

kubectl get pods -o json | jq '[.items[] | {name: .metadata.name, phase: .status.phase}]' | kit table

kit spin --title "Running the tests" -- go test ./...

awk '{print $2}' latency.log | kit chart --kind area --title "Latency (ms)"
```

## Colours

kit asks the terminal for its background and fits the theme to it. Set
`KIT_ACCENT` or `--accent` to a colour such as `#e0af68` to change the
accent. `NO_COLOR` turns colour off.
