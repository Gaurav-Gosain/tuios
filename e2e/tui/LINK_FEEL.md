# Measure an interactive host link

Use a private test environment with Vim, Python 3 and ssh-keygen on the path.
Build the binary you want to measure. Run the test with that binary.

```sh
TUIOS_E2E=1 TUIOS_E2E_LINK_FEEL=1 TUIOS_E2E_BIN="$PWD/tuios" \
  go test -p=1 ./e2e/tui -run '^TestLinkFeel$' -v -count=1
```

Use `-run '^TestLinkFeel$/trp/120'` for one case. Alternate the two binaries when you compare versions.
Set `TUIOS_E2E_LINK_NO_LOSS=1` to keep the delay and jitter without loss.
Each case starts two private daemons and a real client. The proxy runs on the same machine.
The TRP case uses QUIC on loopback. The pipe case runs the SSH command locally with the far environment.

The proxy splits each 40, 120 or 250 ms round trip equally between directions.
It varies each delay by up to 10 percent. Each direction uses a seeded random generator.
A packet has a 1 percent chance of loss. The proxy drops selected UDP datagrams.
For the ordered pipe it delays a selected chunk by one extra round trip.
Later chunks wait behind it. This approximates retransmission without deleting bytes.
The test reports the actual counts. Scheduling and packet boundaries can vary between runs.

The clock starts at input. It stops when the near terminal shows the expected content.
Each result includes the median in milliseconds and round trips, then the samples in milliseconds.

- The session time ends at the first prompt in each of three remote sessions.
- The pane time ends when the other workspace shows its pane.
- The test checks two keys after the pane grows. It then clears the screen for the typing trials.
- The scroll jumps to the first of 3,000 lines in copy mode.
- The test types nine keys each at a shell prompt, in Vim insert mode and in a simulated agent box.
  The box redraws on each key. TRP can show a predicted key before its echo.
- The resize time ends when the far program reports the exact new PTY width and the unchanged height.
- The proxy holds both directions for three seconds. The test types three keys and samples the screen after 2.5 seconds.
  The resume time starts when the hold ends. It ends at the far program's updated count and matching text.
  A fourth key checks that input still works.

## Results on macOS arm64

The rig measured base `787a82940` and repair `1ea8ed3e2` on 26 December 2026.
The first comparison alternated binaries. The tables use the original base measurements and a fresh run after the last repair.
Each case measured one history jump and one hold.
It also measured three pane changes, three resizes, three first visits and nine keys per typing trial.
The tables show medians unless they identify individual keys. The small samples cannot estimate rare delays.

### Echo after a pane grows

The direct TRP test `TestTRPPredictionAfterGrow` fills 150 lines and grows the terminal from 30 to 45 rows.
At 160 ms RTT, main `77eea89e3` still showed the second key 15 rows above the prompt after two seconds.
The far shell had both keys. The predictor discarded history while the client pulled old lines back into view.
Each used a different row for the same cursor.

The client now removes pending predictions before a change in grid size.
It waits for a far frame with the new dimensions. It then waits for one real echo before drawing predictions.
If no frame arrives, the client continues to show far output and leaves prediction off.
The test checks both the final cursor and the underline on the next predicted key.
It failed on main and passed twice with the repair. The combined version also passed.

### First visit and resize

A first visit used to wait for pane IDs before requesting the screen.
The client now requests the visible screens with the attach.
The daemon sends up to 16 screens and 1 MiB of screen data.
The client requests missing screens separately.

A single remote client now sends the tiled pane sizes with the viewport.
Shared sessions still wait for the daemon to choose the size.
The resize test covers the first resize after a restore and a later resize.

A second pause affected the next resize on TRP at 40 ms.
The trace shows both sizes at the daemon after 23 ms.
It sent an old screen with the new size and waited for a draw report.
It sent the program redraw 58 ms later.
The daemon now keeps a frame request pending through the size change.
It sends the program output before the requested frame. Flood and backlog limits still apply.

### What the client showed

All six repaired cases passed. All three base TRP cases misplaced the second key after growth.
The far prompts contained both keys. The test cleared the screen before measuring typing.

- At 250 ms, TRP showed the first key in 249 to 268 ms. Median typing times were 1 to 4 ms.
  The second key in Vim took 824 ms. The timing alone cannot identify the cause.
  The pipe waited about one round trip for each key.
- Switching to a cached pane took 2 to 7 ms. Fetching old history took about one round trip.
- The two slowest first visits on base TRP at 250 ms took 823 and 862 ms.
  The code removes one round trip. The difference between these medians includes other delays.
- The three-second hold started immediately after a resize.
  At 2.5 seconds every client still showed the previous line. None showed a reconnect notice.
  Base TRP also showed predicted input. The repaired TRP client and both pipe clients showed no new keys yet.
  After release, both programs received all three keys in order. A fourth key also worked.
  At 250 ms, the updated line and count appeared 142 ms after release on the pipe and 143 ms on TRP.

### Check at 40 ms without packet loss

The proxy kept the same jitter. The second TRP resize took 102.9 and 107.7 ms in two trials before the frame change.
It took 47.1 ms after the change. The three final samples were 43.2, 47.1 and 44.2 ms.

## Time in round trips

Each pair gives the base first and the repair second. The resume time starts when the hold ends.

| Link | RTT ms | Shell | Vim | Agent box | Pane | History | Resize | First visit | Resume |
|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| Pipe | 40 | 1.087 / 1.130 | 1.115 / 1.147 | 1.075 / 1.180 | 0.068 / 0.145 | 1.170 / 1.285 | 2.413 / 1.182 | 2.995 / 1.932 | 0.595 / 0.645 |
| Pipe | 120 | 1.056 / 1.036 | 1.044 / 1.017 | 1.035 / 1.009 | 0.028 / 0.052 | 1.010 / 1.235 | 2.119 / 1.141 | 2.426 / 1.612 | 0.620 / 0.530 |
| Pipe | 250 | 1.034 / 1.034 | 1.012 / 1.085 | 1.011 / 0.984 | 0.010 / 0.021 | 1.036 / 1.138 | 2.087 / 1.074 | 2.235 / 1.155 | 0.541 / 0.569 |
| TRP | 40 | 0.022 / 0.022 | 0.025 / 0.025 | 0.022 / 0.048 | 0.055 / 0.077 | 1.198 / 1.093 | 3.052 / 1.120 | 2.925 / 1.870 | 0.948 / 0.628 |
| TRP | 120 | 0.019 / 0.013 | 0.011 / 0.011 | 0.010 / 0.013 | 0.040 / 0.020 | 1.065 / 1.008 | 2.071 / 1.177 | 2.488 / 1.353 | 0.568 / 0.560 |
| TRP | 250 | 0.015 / 0.006 | 0.021 / 0.013 | 0.018 / 0.014 | 0.009 / 0.018 | 1.031 / 1.040 | 2.146 / 1.106 | 3.292 / 1.240 | 0.588 / 0.573 |

## Time in milliseconds

Each pair gives the base first and the repair second. The resume time starts when the hold ends.

| Link | RTT ms | Shell | Vim | Agent box | Pane | History | Resize | First visit | Resume |
|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| Pipe | 40 | 43.5 / 45.2 | 44.6 / 45.9 | 43.0 / 47.2 | 2.7 / 5.8 | 46.8 / 51.4 | 96.5 / 47.3 | 119.8 / 77.3 | 23.8 / 25.8 |
| Pipe | 120 | 126.7 / 124.3 | 125.3 / 122.1 | 124.2 / 121.1 | 3.3 / 6.2 | 121.2 / 148.2 | 254.3 / 136.9 | 291.1 / 193.4 | 74.4 / 63.6 |
| Pipe | 250 | 258.5 / 258.5 | 252.9 / 271.2 | 252.8 / 245.9 | 2.6 / 5.2 | 259.1 / 284.4 | 521.7 / 268.6 | 558.8 / 288.8 | 135.2 / 142.3 |
| TRP | 40 | 0.9 / 0.9 | 1.0 / 1.0 | 0.9 / 1.9 | 2.2 / 3.1 | 47.9 / 43.7 | 122.1 / 44.8 | 117.0 / 74.8 | 37.9 / 25.1 |
| TRP | 120 | 2.3 / 1.5 | 1.3 / 1.3 | 1.2 / 1.6 | 4.8 / 2.4 | 127.8 / 121.0 | 248.5 / 141.3 | 298.6 / 162.3 | 68.1 / 67.2 |
| TRP | 250 | 3.7 / 1.4 | 5.2 / 3.2 | 4.4 / 3.5 | 2.3 / 4.4 | 257.7 / 260.1 | 536.5 / 276.6 | 823.1 / 309.9 | 146.9 / 143.3 |

## First key and longest wait

Each pair gives the first key and the slowest key in the repaired run, in milliseconds.

| Link | RTT ms | Shell | Vim | Agent box | First resize | Longest visit |
|---|---:|---:|---:|---:|---:|---:|
| Pipe | 40 | 47.3 / 47.3 | 113.1 / 113.1 | 50.1 / 56.5 | 47.3 | 83.7 |
| Pipe | 120 | 119.0 / 152.3 | 126.2 / 130.3 | 121.1 / 148.4 | 136.9 | 291.0 |
| Pipe | 250 | 256.5 / 275.1 | 276.0 / 303.6 | 258.2 / 279.2 | 267.5 | 544.0 |
| TRP | 40 | 41.1 / 41.1 | 41.6 / 43.4 | 44.5 / 44.5 | 44.5 | 78.3 |
| TRP | 120 | 123.4 / 123.4 | 121.5 / 121.5 | 128.0 / 128.0 | 129.7 | 165.9 |
| TRP | 250 | 267.9 / 267.9 | 249.4 / 824.0 | 248.7 / 248.7 | 276.6 | 316.6 |

## Observed loss

| Link | Base | Repair |
|---|---:|---:|
| Pipe chunks delayed | 25 of 1,927 (1.30%) | 17 of 1,728 (0.98%) |
| TRP datagrams dropped | 46 of 3,409 (1.35%) | 46 of 3,537 (1.30%) |

## Individual times in milliseconds

Each cell lists the three measurements in order.

| Link | RTT ms | First visit before | First visit after | Resize before | Resize after |
|---|---:|---|---|---|---|
| Pipe | 40 | 86.9, 119.8, 121.3 | 62.4, 77.3, 83.7 | 87.1, 96.5, 99.3 | 47.3, 44.0, 48.6 |
| Pipe | 120 | 248.1, 411.1, 291.1 | 142.5, 291.0, 193.4 | 254.3, 267.7, 245.4 | 136.9, 138.6, 120.2 |
| Pipe | 250 | 526.3, 816.3, 558.8 | 277.1, 544.0, 288.8 | 521.7, 525.3, 487.1 | 267.5, 268.6, 268.6 |
| TRP | 40 | 98.5, 123.0, 117.0 | 61.3, 78.3, 74.8 | 114.4, 122.1, 122.2 | 44.5, 44.8, 48.7 |
| TRP | 120 | 262.3, 298.6, 306.2 | 134.0, 165.9, 162.3 | 396.2, 248.5, 243.9 | 129.7, 141.3, 234.3 |
| TRP | 250 | 823.1, 861.8, 554.7 | 291.3, 309.9, 316.6 | 526.8, 536.5, 540.6 | 276.6, 275.5, 300.9 |
