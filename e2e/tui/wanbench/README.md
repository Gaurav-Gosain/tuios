# wanbench

wanbench compares `tuios connect` with ssh, mosh and Eternal Terminal (ET) on an emulated wide area link. Each client attaches to a tuios session on the far side, so every client shows the same program.

## Run it

```sh
ET=path/to/et/build e2e/tui/wanbench/run.sh OUT .dev/tuios [PROFILE...]
```

The script needs `unshare`, `nsenter`, `ip`, `sshd`, `ssh-keygen` and `script`. It does not need root. mosh runs when `mosh` and `mosh-server` are on PATH. ET runs when `ET` names a folder with the `et`, `etserver` and `etterminal` binaries. `ONLY="ssh trp"` runs some of the clients. `NEGATIVE=1` runs only a client that never shows a key, and that run must fail.

The script writes one folder for each profile to OUT, and `OUT/report.md` with one row for each client and profile. Each folder holds a JSON file for each client with every sample and the final screen, `summary.txt`, `commands.txt` with the exact command of each client, and `run.log`.

## Host links

`HOSTS=1` runs a host link bench in place of the clients. A near daemon gets one host, the far machine, over ssh and then over TRP. The bench measures:

- open: the time from the start of the near daemon to the host reported up, five times. `none` is the same start with no host.
- list: one `tuios ls --all-hosts` with the link up, ten times.

The bench fails when the host does not come up, or when `ls` does not list the far session. Then it gives the far daemon a host, and checks that `tuios connect --call list-host-sessions` shows that host to a TRP client. The times go to `hosts.txt` and `summary.txt`.

## Transfers

`XFER=1` times `tuios cp` in place of the clients. `DATA` names a folder with the data sets. `XFER_SETS` names the sets, and `BIG` names the file for the rows that take one file. The bench copies each set:

- on this machine, in the `x-lan` profile (`local`),
- to a `tuios://` URI and back (`trp-direct up` and `down`),
- to the far machine as a host on ssh and on TRP (`host-ssh`, `host-trp`),
- with scp and `rsync --whole-file`, and down with curl and `aria2c -x1` to `-x16`.

Each row shows the size, the time, the rate, the CPU of every process but the link, the peak memory of the largest process, the time to the first byte on the target, and the bytes on the link. The bench checks each copy against the source. `XFER_TMPFS=1` puts the targets in memory. `XFER_TIMEOUT` stops a row after that many seconds, 300 by default. `XFER_PROBE=1` measures the raw link with socat and ssh, on 1 and more connections.

The transfer profiles have no rate limit, except `x-relay` (20 ms round trip, 4 ms jitter each way, 40 Mbit/s, a queue of 30 ms) and `x-custom` with `XRATE`: `x-lan` (no delay), `x-wan` (50 ms round trip), `x-far` (150 ms), `x-lossy` (50 ms, 1 % loss each way), `x-lossy-far` (150 ms, 1 % loss) and `x-custom` (`XDELAY`, `XLOSS`, `XRATE`, `XQUEUE` and `XJITTER`).

## Profiles

| Profile | Round trip | Jitter, each way | Loss, each way | Rate, each way | Phases |
|---|---|---|---|---|---|
| `lan` | no added delay | 0 | 0 | no limit | type, flood |
| `rtt50` | 50 ms | 0 | 0 | 10 Mbit/s | type, flood |
| `rtt150` | 150 ms | 0 | 1 % | 10 Mbit/s | type, flood |
| `rtt300` | 300 ms | 20 ms | 3 % | 10 Mbit/s | type, flood |
| `outage` | 50 ms | 0 | 0 | 10 Mbit/s | outage |

## The link

The script makes a user namespace with its own network, pid and mount namespaces. Two network namespaces in it are joined by two tun devices. `wanbench link` moves the packets between the tun devices in user space. In each direction it drops packets at random, limits the rate with a drop-tail queue of 100 ms, and holds each packet for the delay plus a uniform jitter. Packets stay in order. SIGUSR1 drops every packet for 10 s. The kernel TCP and UDP stacks on both sides see real loss.

The far namespace runs a tuios daemon, `tuios server`, `sshd` and `etserver` on 10.9.0.2. The clients run on 10.9.0.1. Each client attaches to a new far session.

## The clients

| Client | Command |
|---|---|
| ssh | `ssh HOST "script -qfec 'tuios attach S' /dev/null"` |
| mosh | `mosh HOST -- tuios attach S` |
| et | `et --command "tuios attach S" HOST` |
| trp | `tuios connect --state-sync=false --predict off --pin PIN tuios://HOST/S` |
| trp-state | `tuios connect --state-sync --predict off --pin PIN tuios://HOST/S` |
| trp-predict | `tuios connect --state-sync=false --predict on --pin PIN tuios://HOST/S` |
| trp-both | `tuios connect --state-sync --predict on --pin PIN tuios://HOST/S` |

trp-both is what `tuios connect` does with no flags. The last three run only when `tuios connect --help` shows `--state-sync`. A build without that flag runs trp with no flags. sshd runs as a plain user, so it cannot make a pty. ssh runs with no pty and `script` makes the far pty. mosh gets an ssh that drops `-tt`, and mosh-server makes its own pty. mosh and ET run with their default settings.

## What it measures

- Connect: the time from the start of the client to the first screen of the pane. The pane shows a marker before the client starts. The client connects four times, and the report shows the median and the range. TRP gets the pin on the command line, so its connect has no SSH step.
- Key: the time from the write of a key to the key on the screen, at a shell prompt. 100 keys, one at a time, 120 to 180 ms apart.
- Flood: `wanbench flood` runs in the far pane. It writes 500 KB/s for 8 s into a scroll region. The last row shows the count of keys it read and the last key. The bench types a key every 150 to 250 ms and times each key to the last row. "Flood to screen" is the time from the start of the flood on the screen to its end on the screen. "MB down" is the bytes that crossed the link to the client during the flood.
- Recovery: the link drops every packet for 10 s. 2 s into the outage, the bench types `echo R$((i+42))Z` and Enter. Recovery is the time from the end of the outage to the output of that command on the screen. The bench does this three times.
- CPU: the user and system time of the near client and its children, and of every process in the far namespace, over the whole run of the client. The far side includes the tuios daemon, the shell and the flood program, which are the same for every client.

## Limits

- The link is in user space because `sch_netem` is not available on the test machine. It does not reorder packets.
- sshd runs the login shell of the user for each command. The script points `XDG_CONFIG_HOME` at an empty folder, so the shell reads no user config.
- The times include the load of the machine. Run the bench on a quiet machine, and compare rows of one run.
