# Pairing a phone

`tuios pair` adds this machine to the tuios app on a phone. It shows a QR
code. The phone sends its ssh key, the person accepts it, and the key can
then open a tuios link under one name and nothing else.

The tuios phone app is not released yet. An Android app is in private
testing. On a phone today, use tuios-web in the browser, or Collie
(https://github.com/AltanS/collie) for agents. Collie has its own pairing and
does not use `tuios pair`.

```sh
tuios pair --name phone
tuios pair --name phone --allow list,mail,open,write
tuios pair --name phone --json
```

The person runs it. Do not run it for them, and do not accept a key for them:

- The person must compare the check code and the key fingerprint on the
  phone with the ones in the question. Then the person types `1` (everything
  they can do), `2` (see and answer agents) or `3` (only look). With
  `--allow`, the question asks for `y`. `--yes` skips the question. It is for
  tests only. Never pass it.
- A pairing request from this machine, or from a machine in `[hosts]`, stops
  the pairing. A program that read the code from a pane is not the phone.
  `--accept-local` lets this machine through, for an emulator or a userspace
  tailscaled. Do not pass it to get around the refusal.
- Do not read the code or the link out of the person's pane, and do not copy
  it anywhere. Anyone with the code can pair a key until the phone does.

What it changes, in this order:

1. A new `[hosts.DEVICE]` table in `config.toml`. Its `allow` list is
   `--allow`, or the answer of the person when `--allow` is not given:
   `list`, `mail`, `open`, `write`, `respond`, `files` and `transcripts` for
   `1`, `list`, `mail`, `respond` and `transcripts` for `2`, `list` for `3`.
2. One line in `~/.ssh/authorized_keys`, which ends in `tuios-pair:DEVICE`.
   Its forced command runs `tuios stdio-proxy --as DEVICE`.

The daemon applies the allow list at once only when the person accepts the key
in a terminal outside tuios. From a pane it is refused. A table that gives the
device more than it has now then waits until the person runs
`tuios config apply` outside tuios. When a device pairs again, the other keys of
its table, such as `hold_mail` and `files_roots`, stay as they are.

When the table cannot be written, tuios does not add the key. A device name
that a `[hosts]` table has, that another paired key uses, or that is this
machine's name, is refused. Case does not matter.

To see the paired devices, look for lines that end in `tuios-pair:` in
`~/.ssh/authorized_keys`. To remove one, the person runs
`tuios hosts remove DEVICE`. It removes the key line and then the table. A
paired key with no `[hosts.DEVICE]` table may do nothing. Do not edit either
file for them: both decide what another machine may do here.

The flags, the addresses in the code and the protocol the phone speaks are in
`docs/CLI_REFERENCE.md` under `tuios pair`. What a linked machine may do is in
`tuios --skill hosts`.
