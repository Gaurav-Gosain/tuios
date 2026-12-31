# TRP door model

This folder holds a Lean 4 model of the places at the door of TRP. The model
is the specification of `pool` in `trp/transport/gate.go`: who gets a place
before a key is proved, and who loses one when the pool is full.

The work has three parts:

1. An executable model of the pool (`GateSpec/Model.lean`).
2. Proofs of the rules the door must keep (`GateSpec/Proofs.lean`).
3. A differential test that runs random pools through the model and through
   the Go code, and compares each step (`trp/transport/gate_spec_test.go`,
   build tag `spec`).

Run it with `just spec` from the repository root. `spec/tasks/README.md` says
how to install the Lean toolchain.

| Flag | What it does |
| --- | --- |
| `-gate.seed=N` | Use seed N. 0 picks a seed from the clock. The test logs the seed |
| `-gate.n=N` | Run N pools of 40 steps. The default is 20,000 |
| `-gate.bin=PATH` | Use the model executable at PATH |

## What is proved

The proofs hold for every pool and every newcomer, not only for the tested ones.

| Theorem | What it says |
| --- | --- |
| `refused` | A newcomer is refused only when its address is at its limit, or when the pool is full, every connection still has its time, and no network holds two places more than the newcomer's network |
| `flood_needs_a_network_per_place` | A client from a new network, with its address below the limit, is refused only when a different network holds every place |
| `evicted` | A connection that still has its time pays only for a crowded network or a crowded address |
| `lone_client_keeps_its_place` | A client that is alone in its network, with fewer than four silent closes, keeps its place for four seconds |
| `give_keeps_the_limit` | The pool never holds more connections than its limit |

## What is not modelled

- The back-off after failed keys, and the store of known clients.
- The QUIC retry, and connections whose address is not proved yet.
- Locks and goroutines. The Go code runs the pool under one mutex.
- How an IP address becomes a network and a host key.
