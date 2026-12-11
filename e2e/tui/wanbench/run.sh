#!/usr/bin/env bash
# run.sh OUT TUIOS [PROFILE...]: runs every client of wanbench on each link
# profile and writes one folder of results per profile to OUT, then a table.
#
# Profiles: lan, rtt50, rtt150, rtt300, outage, idle, idle5, outage-tcp,
# idle-tcp. The default is the first five. idle5 holds five attaches at
# once. The -tcp profiles drop every UDP packet, so TRP runs on its TCP
# carrier and mosh is skipped. The idle profiles also run local, a plain
# tuios attach to the far daemon, as the cost with no network. IDLE sets
# the length of the idle phase, 60s by default. OUTAGES sets the count of
# outages, 3 by default.
# The far machine is a network namespace with its own tuios daemon, a TRP
# server, sshd, and etserver when ET is set, on 10.9.0.2. The clients run on
# 10.9.0.1. Both namespaces live in a user namespace with its own pid and
# mount namespace, so no root is needed and every process ends with the run.
#
# ET, when set, is a folder with the et, etserver and etterminal binaries of
# Eternal Terminal. mosh runs when mosh and mosh-server are on PATH. ONLY,
# when set, is a list of the clients to run, such as ONLY="ssh trp".
set -euo pipefail
OUT=$(realpath -m "$1")
TUIOS=$(realpath "$2")
shift 2
HERE=$(cd "$(dirname "$0")" && pwd)
if [ -z "${WANBENCH_PROFILE:-}" ]; then
	PROFILES=("$@")
	[ ${#PROFILES[@]} -gt 0 ] || PROFILES=(lan rtt50 rtt150 rtt300 outage)
	mkdir -p "$OUT"
	(cd "$HERE" && go build -o "$OUT/wanbench" .)
	dirs=()
	for p in "${PROFILES[@]}"; do
		env WANBENCH_PROFILE="$p" unshare -U --map-current-user -n -m -p -f --mount-proc --keep-caps "$0" "$OUT" "$TUIOS" || echo "$p: failed" >&2
		dirs+=("$OUT/$p")
	done
	"$OUT/wanbench" report "${dirs[@]}" | tee "$OUT/report.md"
	exit
fi

P=$WANBENCH_PROFILE
JITTER=0
LOSS=0
RATE=10e6
PHASES=type,flood
ATTACHES=1
NOUDP=
case $P in
lan) DELAY=0s RATE=0 ;;
rtt50) DELAY=25ms ;;
rtt150) DELAY=75ms LOSS=0.01 ;;
rtt300) DELAY=150ms JITTER=20ms LOSS=0.03 ;;
outage) DELAY=25ms PHASES=outage ;;
idle) DELAY=25ms PHASES=idle ;;
idle5) DELAY=25ms PHASES=idle ATTACHES=5 ;;
outage-tcp) DELAY=25ms PHASES=outage NOUDP=1 ;;
idle-tcp) DELAY=25ms PHASES=idle NOUDP=1 ;;
*)
	echo "unknown profile $P" >&2
	exit 2
	;;
esac
D=$OUT/$P
rm -rf "$D"
mkdir -p "$D"
# The link writes its counters to /tmp, a tmpfs, so a slow disk cannot
# hold them back.
mount -t tmpfs tmpfs /tmp
ip link set lo up
unshare -n --keep-caps sleep infinity &
HOLD=$!
NS=/proc/$HOLD/ns/net
sleep 0.2
"$OUT/wanbench" link -ns "$NS" -delay "$DELAY" -jitter "$JITTER" -loss "$LOSS" -rate "$RATE" -outage 10s -stats /tmp/link.json ${NOUDP:+-no-udp} &
LINK=$!
sleep 1
FAR="nsenter --net=$NS"

base_env() {
	local b=$1
	for k in HOME XDG_RUNTIME_DIR XDG_CONFIG_HOME XDG_STATE_HOME XDG_CACHE_HOME XDG_DATA_HOME; do
		mkdir -p "$b/$k"
		chmod 700 "$b/$k"
		printf '%s=%s\n' "$k" "$b/$k"
	done
	printf 'SHELL=/bin/sh\nLANG=C.UTF-8\nLC_ALL=C.UTF-8\n'
}
R=$D/far
C=$D/near
mapfile -t RENV < <(base_env "$R")
mapfile -t CENV < <(base_env "$C")
for v in $(env | grep -o '^TUIOS_[A-Z_]*' || true); do unset "$v"; done
unset SSH_AUTH_SOCK

mkdir -p "$C/HOME/.ssh" "$R/HOME/.ssh"
ssh-keygen -q -t ed25519 -N '' -C wanbench -f "$C/HOME/.ssh/id_ed25519"
cp "$C/HOME/.ssh/id_ed25519.pub" "$R/HOME/.ssh/authorized_keys"
ssh-keygen -q -t ed25519 -N '' -f "$D/host_key"
cat >"$D/sshd_config" <<EOF
Port 2222
ListenAddress 10.9.0.2
HostKey $D/host_key
AuthorizedKeysFile $R/HOME/.ssh/authorized_keys
StrictModes no
UsePAM no
PasswordAuthentication no
KbdInteractiveAuthentication no
PidFile none
SetEnv XDG_CONFIG_HOME=$R/XDG_CONFIG_HOME
EOF
cat >"$D/ssh_config" <<EOF
Host 10.9.0.2
  Port 2222
  User $(id -un)
  IdentityFile $C/HOME/.ssh/id_ed25519
  IdentitiesOnly yes
  StrictHostKeyChecking no
  UserKnownHostsFile /dev/null
  ControlMaster no
  LogLevel ERROR
EOF
$FAR /usr/bin/sshd -D -e -f "$D/sshd_config" 2>"$D/sshd.log" &

$FAR env "${RENV[@]}" "$TUIOS" new base --detach --cwd "$R/HOME" >/dev/null
$FAR env "${RENV[@]}" "$TUIOS" server --listen 10.9.0.2:7878 >"$D/server.log" 2>&1 &
for _ in $(seq 100); do [ -s "$R/XDG_STATE_HOME/tuios/trp/server.json" ] && break; sleep 0.1; done
PIN=$(sed -n 's/.*"pin": *"\([^"]*\)".*/\1/p' "$R/XDG_STATE_HOME/tuios/trp/server.json")
if [ -n "${ET:-}" ]; then
	$FAR "$ET/etserver" --port 2022 --bindip 10.9.0.2 --serverfifo "$D/et.fifo" --logdir "$D/etlog" >"$D/etserver.log" 2>&1 &
fi

REMOTE="env TERM=xterm-256color ${RENV[*]} $TUIOS attach"
SSH="ssh -F $D/ssh_config"
# sshd runs as a plain user, so it cannot hand out a pty. ssh runs with no
# pty, the near tty goes raw, and script(1) makes the far pty.
cat >"$D/ssh-attach.sh" <<EOF
#!/bin/sh
stty raw -echo
exec $SSH -T 10.9.0.2 "script -qfec 'stty rows 30 cols 100; $REMOTE \$1' /dev/null"
EOF
chmod +x "$D/ssh-attach.sh"
# mosh asks ssh for a pty with -tt, which sshd as a plain user refuses. This
# ssh drops the -t flags. mosh-server makes its own pty.
cat >"$D/ssh-notty.sh" <<EOF
#!/bin/sh
for a; do shift; case \$a in -t|-tt) ;; *) set -- "\$@" "\$a" ;; esac; done
exec $SSH -T "\$@"
EOF
chmod +x "$D/ssh-notty.sh"

echo "profile $P: delay $DELAY each way, jitter $JITTER, loss $LOSS each way, rate $RATE bit/s each way, 100 ms queue" >"$D/summary.txt"
# run NAME CMD...: runs one client on a far session of its own. @S in CMD
# is the name of the session.
run() {
	local name=$1
	shift
	if [ -n "${ONLY:-}" ] && [[ " $ONLY " != *" $name "* ]]; then return; fi
	local s="w-$name" args=() a
	env "${RENV[@]}" "$TUIOS" new "$s" --detach --cwd "$R/HOME" >/dev/null
	sleep 1
	env "${RENV[@]}" "$TUIOS" send-text -s "$s" 'clear; echo WANBENCH-READY' >/dev/null
	env "${RENV[@]}" "$TUIOS" send-keys -s "$s" Enter >/dev/null
	for a in "$@"; do args+=("${a//@S/$s}"); done
	echo "== $name: ${args[*]}" >>"$D/commands.txt"
	env "${CENV[@]}" "$OUT/wanbench" run -name "$name" -stats /tmp/link.json -out "$D/$name.json" \
		-ns "$NS" -link "$LINK" -phases "$PHASES" -attaches "$ATTACHES" -idle "${IDLE:-60s}" -outages "${OUTAGES:-3}" -flood-bin "$OUT/wanbench" \
		-cleanup 'pkill -x mosh-server; pkill -x etterminal; pkill -x script; true' \
		-- "${args[@]}" 2>>"$D/run.log" | tee -a "$D/summary.txt" || echo "$name: failed" | tee -a "$D/summary.txt"
	env "${RENV[@]}" "$TUIOS" kill-session "$s" >/dev/null 2>&1 || true
	sleep 2
}
# HOSTS=1 times the host link of a near daemon to the far machine, over ssh
# and over TRP, instead of the clients. open is from the start of the near
# daemon to the host reported up, and none is the same start with no host.
# list is one 'tuios ls --all-hosts' with the link up.
hosts_bench() {
	local cfg="$C/XDG_CONFIG_HOME/tuios/config.toml" sshw="$D/ssh-link.sh" via i t0 t1 ok out
	printf '#!/bin/sh\nexec ssh -F %s "$@"\n' "$D/ssh_config" >"$sshw"
	chmod +x "$sshw"
	mkdir -p "$(dirname "$cfg")" "$C/XDG_STATE_HOME/tuios/trp"
	printf '10.9.0.2:7878 %s\n' "$PIN" >"$C/XDG_STATE_HOME/tuios/trp/known_pins"
	near() { env "${CENV[@]}" TUIOS_SSH="$sshw" "$TUIOS" "$@"; }
	ms() { echo $((($(date +%s%N) - $1) / 1000000)); }
	for via in none ssh trp; do
		if [ "$via" = none ]; then
			: >"$cfg"
		else
			printf '[hosts.far]\naddr = "10.9.0.2"\ncommand = "env %s %s"\ntransport = "%s"\n' "${RENV[*]}" "$TUIOS" "$via" >"$cfg"
		fi
		for i in 1 2 3 4 5; do
			near kill-session hb >/dev/null 2>&1 || true
			near kill-server >/dev/null 2>&1 || true
			t0=$(date +%s%N)
			near new hb --detach >/dev/null
			ok=
			for _ in $(seq 1500); do
				if [ "$via" = none ] || near hosts --json 2>/dev/null | grep -q '"status": *"up"'; then ok=1; break; fi
				sleep 0.01
			done
			[ -n "$ok" ] || { echo "hosts $via: the host never came up" | tee -a "$D/summary.txt"; near hosts >>"$D/run.log" 2>&1; exit 1; }
			echo "open $via $(ms "$t0")" >>"$D/hosts.txt"
		done
		[ "$via" = none ] && continue
		for i in $(seq 10); do
			t0=$(date +%s%N)
			out=$(near ls --all-hosts 2>&1)
			echo "list $via $(ms "$t0")" >>"$D/hosts.txt"
			[[ $out == *base* ]] || { echo "hosts $via: ls --all-hosts did not list the far session" | tee -a "$D/summary.txt"; echo "$out" >>"$D/run.log"; exit 1; }
		done
		near hosts >>"$D/hosts-$via.txt" 2>&1
	done
	near kill-session hb >/dev/null 2>&1 || true
	near kill-server >/dev/null 2>&1 || true
	env "${RENV[@]}" "$TUIOS" hosts add elsewhere 10.9.0.99 >/dev/null
	out=$(env "${CENV[@]}" "$TUIOS" connect --pin "$PIN" tuios://10.9.0.2:7878 --call list-host-sessions 2>&1)
	[[ $out == *elsewhere* ]] || { echo "hosts: a TRP client does not see the hosts of the far daemon" | tee -a "$D/summary.txt"; echo "$out" >>"$D/run.log"; exit 1; }
	echo "far hosts: a TRP client sees the far host elsewhere" | tee -a "$D/summary.txt"
	awk '{k=$1" "$2; v[k]=v[k]" "$3} END {for (k in v) print k":"v[k]}' "$D/hosts.txt" | sort | tee -a "$D/summary.txt"
}
if [ -n "${HOSTS:-}" ]; then
	hosts_bench
	env "${RENV[@]}" "$TUIOS" kill-server >/dev/null 2>&1 || true
	exit 0
fi
# NEGATIVE=1 runs only a client that never shows a key, to show that the
# bench fails when no key comes back.
if [ -n "${NEGATIVE:-}" ]; then
	run noecho sh -c 'echo WANBENCH-READY; stty -echo; exec cat >/dev/null' @S
	exit 0
fi
case $P in
idle*) run local env "${RENV[@]}" "$TUIOS" attach @S ;;
esac
run ssh "$D/ssh-attach.sh" @S
if [ -n "$NOUDP" ]; then
	echo "mosh: needs UDP, skipped" | tee -a "$D/summary.txt"
elif command -v mosh >/dev/null && command -v mosh-server >/dev/null; then
	run mosh mosh --ssh="$D/ssh-notty.sh" 10.9.0.2 -- $REMOTE @S
else
	echo "mosh: not installed, skipped" | tee -a "$D/summary.txt"
fi
if [ -n "${ET:-}" ]; then
	run et "$ET/et" -F "$D/ssh_config" --serverfifo "$D/et.fifo" --terminal-path "$ET/etterminal" \
		--telemetry=false --silent --port 2022 --command "$REMOTE @S" 10.9.0.2
else
	echo "et: ET not set, skipped" | tee -a "$D/summary.txt"
fi
# Each TRP client gives both flags, so a row means the same on a build where
# state sync and prediction are on by default and on one where they are off.
help=$("$TUIOS" connect --help 2>&1 || true)
if [[ $help == *--state-sync* ]]; then
	run trp "$TUIOS" connect --state-sync=false --predict off --pin "$PIN" tuios://10.9.0.2:7878/@S
	run trp-state "$TUIOS" connect --state-sync --predict off --pin "$PIN" tuios://10.9.0.2:7878/@S
	run trp-predict "$TUIOS" connect --state-sync=false --predict on --pin "$PIN" tuios://10.9.0.2:7878/@S
	run trp-both "$TUIOS" connect --state-sync --predict on --pin "$PIN" tuios://10.9.0.2:7878/@S
else
	run trp "$TUIOS" connect --pin "$PIN" tuios://10.9.0.2:7878/@S
fi
env "${RENV[@]}" "$TUIOS" kill-server >/dev/null 2>&1 || true
cp /tmp/link.json "$D/link.json"
