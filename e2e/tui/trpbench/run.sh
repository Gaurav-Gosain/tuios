#!/usr/bin/env bash
# run.sh OUT TUIOS [DELAY LOSS RATE]: runs every client of trpbench over an
# impaired link and writes one JSON file per client and a summary to OUT.
#
# The far machine is a network namespace with its own tuios daemon, a TRP
# server and an sshd on 10.9.0.2. The clients run here, on 10.9.0.1. Both
# namespaces live in a user namespace, so no root is needed. DELAY is one
# way, so the round trip is twice it. Defaults: 50ms, 0.01, 2e6. ONLY, when
# set, is a list of the clients to run, such as ONLY="trp trp-state".
set -euo pipefail
OUT=$(realpath -m "$1")
TUIOS=$(realpath "$2")
DELAY=${3:-50ms}
LOSS=${4:-0.01}
RATE=${5:-2e6}
HERE=$(cd "$(dirname "$0")" && pwd)
mkdir -p "$OUT"
if [ -z "${TRPBENCH_INSIDE:-}" ]; then
	(cd "$HERE" && go build -o "$OUT/trpbench" .)
	exec env TRPBENCH_INSIDE=1 unshare -U --map-current-user -n --keep-caps "$0" "$OUT" "$TUIOS" "$DELAY" "$LOSS" "$RATE"
fi

ip link set lo up
unshare -n --keep-caps sleep infinity &
HOLD=$!
NS=/proc/$HOLD/ns/net
pids=("$HOLD")
R=$OUT/far
C=$OUT/near
RENV=()
cleanup() {
	if [ ${#RENV[@]} -gt 0 ]; then env "${RENV[@]}" "$TUIOS" kill-server >/dev/null 2>&1 || true; fi
	for p in "${pids[@]}"; do kill "$p" 2>/dev/null || true; done
}
trap cleanup EXIT
sleep 0.2
"$OUT/trpbench" link -ns "$NS" -delay "$DELAY" -loss "$LOSS" -rate "$RATE" -stats "$OUT/link.json" &
pids+=("$!")
sleep 1

base_env() {
	local b=$1
	for k in HOME XDG_RUNTIME_DIR XDG_CONFIG_HOME XDG_STATE_HOME XDG_CACHE_HOME XDG_DATA_HOME; do
		mkdir -p "$b/$k"
		chmod 700 "$b/$k"
		printf '%s=%s\n' "$k" "$b/$k"
	done
	printf 'SHELL=/bin/sh\nLANG=C.UTF-8\nLC_ALL=C.UTF-8\n'
}
mapfile -t RENV < <(base_env "$R")
mapfile -t CENV < <(base_env "$C")
for v in $(env | grep -o '^TUIOS_[A-Z_]*' || true); do unset "$v"; done
unset SSH_AUTH_SOCK

mkdir -p "$C/HOME/.ssh" "$R/HOME/.ssh"
ssh-keygen -q -t ed25519 -N '' -C trpbench -f "$C/HOME/.ssh/id_ed25519"
cp "$C/HOME/.ssh/id_ed25519.pub" "$R/HOME/.ssh/authorized_keys"
ssh-keygen -q -t ed25519 -N '' -f "$OUT/host_key"
cat >"$OUT/sshd_config" <<EOF
Port 2222
ListenAddress 10.9.0.2
HostKey $OUT/host_key
AuthorizedKeysFile $R/HOME/.ssh/authorized_keys
StrictModes no
UsePAM no
PasswordAuthentication no
KbdInteractiveAuthentication no
PidFile none
EOF
nsenter --net="$NS" /usr/bin/sshd -D -e -f "$OUT/sshd_config" 2>"$OUT/sshd.log" &
pids+=("$!")

env "${RENV[@]}" "$TUIOS" new base --detach >/dev/null
nsenter --net="$NS" env "${RENV[@]}" "$TUIOS" server --listen 10.9.0.2:7878 >"$OUT/server.log" 2>&1 &
SERVER=$!
pids+=("$SERVER")
for _ in $(seq 100); do [ -s "$R/XDG_STATE_HOME/tuios/trp/server.json" ] && break; sleep 0.1; done
PIN=$(sed -n 's/.*"pin": *"\([^"]*\)".*/\1/p' "$R/XDG_STATE_HOME/tuios/trp/server.json")

REMOTE_ENV="env TERM=xterm-256color ${RENV[*]}"
: >"$OUT/ssh_config"
SSH="ssh -F $OUT/ssh_config -p 2222 -i $C/HOME/.ssh/id_ed25519 -o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null -o ControlMaster=no -o LogLevel=ERROR"
# run NAME CMD...: runs one client on a far session of its own, so no
# client sees the screen or the UI state that an earlier one left. @S in
# CMD is the name of the session.
run() {
	local name=$1
	shift
	if [ -n "${ONLY:-}" ] && [[ " $ONLY " != *" $name "* ]]; then return; fi
	local s="w-$name" args=() a
	env "${RENV[@]}" "$TUIOS" new "$s" --detach >/dev/null
	for a in "$@"; do args+=("${a//@S/$s}"); done
	echo "== $name: ${args[*]}" >>"$OUT/commands.txt"
	env "${CENV[@]}" "$OUT/trpbench" run -name "$name" -stats "$OUT/link.json" -out "$OUT/$name.json" -capture "env ${RENV[*]} $TUIOS capture-pane -s $s" -- "${args[@]}" | tee -a "$OUT/summary.txt" || {
		echo "$name: failed" | tee -a "$OUT/summary.txt"
		# DUMP=1 asks the server for its goroutines when a client fails.
		if [ -n "${DUMP:-}" ]; then kill -QUIT "$SERVER"; sleep 1; fi
	}
	sleep 2
}
echo "link: delay $DELAY each way, loss $LOSS each way, rate $RATE bit/s each way, 100 ms queue" >"$OUT/summary.txt"
# sshd runs as a plain user here, so it cannot hand out a pty. ssh runs
# with no pty, the near tty goes raw, and script(1) makes the far pty.
cat >"$OUT/ssh-attach.sh" <<EOF
#!/bin/sh
stty raw -echo
exec $SSH -T 10.9.0.2 "script -qfec 'stty rows 30 cols 100; $REMOTE_ENV $TUIOS attach \$1' /dev/null"
EOF
chmod +x "$OUT/ssh-attach.sh"
run ssh "$OUT/ssh-attach.sh" @S
run trp "$TUIOS" connect --pin "$PIN" tuios://10.9.0.2:7878/@S
run trp-state "$TUIOS" connect --state-sync --pin "$PIN" tuios://10.9.0.2:7878/@S
run trp-predict "$TUIOS" connect --predict on --pin "$PIN" tuios://10.9.0.2:7878/@S
run trp-both "$TUIOS" connect --state-sync --predict on --pin "$PIN" tuios://10.9.0.2:7878/@S
