# trpbench

trpbench measures `tuios connect` and `tuios attach` over ssh on an impaired link. It reports three things for each client:

- Keystroke to screen: the time from a typed key to the key on the screen of the near client. 200 keys, typed one at a time.
- Bytes: the bytes that cross the link while the client types, and during a flood.
- Correctness: after the flood, every line of the far screen (`tuios capture-pane`) must be on the near screen. A missing line is a difference between the two screens.

The flood is `for i in $(seq 100 499); do seq $((i*1000)) $((i*1000+999)); sleep 0.01; done`. It writes 2.8 MB at about 0.5 MB/s, which is more than the link carries.

## Run it

```sh
e2e/tui/trpbench/run.sh OUT path/to/tuios [DELAY LOSS RATE]
```

The defaults are 50ms, 0.01 and 2e6: 100 ms round trip, 1 % loss each way, and 2 Mbit/s each way. `ONLY="trp trp-state"` runs some of the clients. The script needs `unshare`, `nsenter`, `ip`, `sshd` and `script`. It does not need root.

The script makes a user namespace and two network namespaces. A tun device joins them, and `trpbench link` moves the packets between them. The link drops packets at random, holds each packet for the delay, and limits the rate with a drop-tail queue of 100 ms. The far namespace runs a tuios daemon, `tuios server` and `sshd`. Each client attaches to a new far session.

## Results

Run on 2026-12-06 on Linux (amd64), with the default link:

```sh
e2e/tui/trpbench/run.sh OUT .dev/tuios
```

| Client | Command | Key p50 | Key p95 | Keys lost | Bytes down, typing | Flood to screen | Bytes down, flood | Missing lines |
|---|---|---|---|---|---|---|---|---|
| ssh | `ssh HOST tuios attach S` | 107.0 ms | 130.4 ms | 0 | 28 308 | 6.0 s | 89 588 | 0 of 26 |
| trp | `tuios connect tuios://HOST/S` | 106.9 ms | 129.8 ms | 0 | 127 002 | 11.3 s | 1 962 313 | 0 of 26 |
| trp, state | `tuios connect --state-sync tuios://HOST/S` | 108.0 ms | 123.5 ms | 0 | 146 454 | 6.0 s | 104 226 | 0 of 26 |
| trp, predict | `tuios connect --predict on tuios://HOST/S` | 4.8 ms | 11.7 ms | 0 | 107 367 | 13.3 s | 2 156 956 | 0 of 26 |
| trp, both | `tuios connect --state-sync --predict on tuios://HOST/S` | 4.3 ms | 12.6 ms | 0 | 122 210 | 5.9 s | 103 848 | 0 of 26 |

"Flood to screen" is the time from the Enter of the flood to the last line on the near screen. A predicted key shows before its echo, so its time is not a round trip.

ssh is fast in the flood because the tuios daemon sends a screen state in place of the bytes to a client that falls behind. Plain TRP does not fall behind at the daemon: the TRP server reads every byte, and the link is the slow part. Screen state in TRP brings TRP to the speed of ssh, with about 5 % of the bytes of plain TRP.

TRP sends about 4 times the bytes of ssh while a person types. This bench does not show which part of TRP sends them.

Each run writes `summary.txt`, `commands.txt` with the exact command of each client, and one JSON file for each client with every key time and the final screens.
