import argparse
import fcntl
import json
import os
import pty
import re
import select
import signal
import struct
import sys
import termios
import time


def proc_cpu_sec(pid):
    try:
        with open(f"/proc/{pid}/stat", "r") as f:
            data = f.read()
        rparen = data.rfind(")")
        fields = data[rparen + 2 :].split()
        utime = int(fields[11])
        stime = int(fields[12])
        return (utime + stime) / os.sysconf("SC_CLK_TCK")
    except OSError:
        return 0.0


def run_once(binary, proto, page, cols, rows, settle, idle_sec, mouse_sec):
    t_spawn = time.monotonic()
    pid, fd = pty.fork()
    if pid == 0:
        os.environ.update(
            TERM="xterm-kitty",
            COLORTERM="truecolor",
            TERM_PROGRAM="kitty",
        )
        os.execv(binary, [os.path.basename(binary), "-agent", "", "-pictures", proto, "-page", page])
    fcntl.ioctl(fd, termios.TIOCSWINSZ, struct.pack("HHHH", rows, cols, cols * 10, rows * 20))

    total_dur = settle + idle_sec + mouse_sec + (0.15 if mouse_sec > 0 else 0.0)
    buf = bytearray()
    events = []
    first_frame_ms = -1.0
    cpu_idle_start = None
    cpu_idle_end = None
    mouse_next = settle + idle_sec
    mouse_end = settle + idle_sec + mouse_sec
    mouse_sent = 0
    bg_replied = False
    da_replied = False
    t16_replied = False
    t14_replied = False
    kitty_replied = set()

    while True:
        now = time.monotonic() - t_spawn
        if cpu_idle_start is None and now >= settle:
            cpu_idle_start = proc_cpu_sec(pid)
        if cpu_idle_end is None and now >= settle + idle_sec:
            cpu_idle_end = proc_cpu_sec(pid)
        if now >= total_dur:
            break

        if mouse_sec > 0 and now >= mouse_next and now < mouse_end:
            i = mouse_sent
            x = 2 + ((19 + i) % max(cols - 4, 1))
            y = 3 + ((7 + i) % max(rows - 6, 1))
            try:
                os.write(fd, f"\x1b[<35;{x};{y}M".encode())
            except OSError:
                break
            mouse_sent += 1
            mouse_next += 0.02

        timeout = 0.005
        if mouse_sec > 0 and now < mouse_end:
            rem = mouse_next - now
            if 0 < rem < timeout:
                timeout = rem
        r, _, _ = select.select([fd], [], [], timeout)
        if not r:
            continue
        try:
            d = os.read(fd, 1 << 20)
        except OSError:
            break
        if not d:
            break
        ts = time.monotonic() - t_spawn
        events.append((ts, d))
        buf.extend(d)

        if first_frame_ms < 0 and b"tuios/ui" in buf:
            first_frame_ms = ts * 1000.0

        if not t16_replied and b"\x1b[16t" in d:
            t16_replied = True
            os.write(fd, b"\x1b[6;20;10t")
        if not t14_replied and b"\x1b[14t" in d:
            t14_replied = True
            os.write(fd, f"\x1b[4;{rows * 20};{cols * 10}t".encode())
        if not da_replied and (b"\x1b[c" in d or b"\x1b[0c" in d):
            da_replied = True
            os.write(fd, b"\x1b[?62;4;22c")
        if not bg_replied and b"\x1b]11;?" in d:
            bg_replied = True
            os.write(fd, b"\x1b]11;rgb:0000/0000/0000\x1b\\")
        for m in re.findall(rb"\x1b_G[^;\x1b]*a=q[^;\x1b]*", d):
            k = re.search(rb"i=(\d+)", m)
            if k:
                kid = k.group(1)
                if kid not in kitty_replied:
                    kitty_replied.add(kid)
                    os.write(fd, b"\x1b_Gi=" + kid + b";OK\x1b\\")

    if cpu_idle_end is None:
        cpu_idle_end = proc_cpu_sec(pid)
    if cpu_idle_start is None:
        cpu_idle_start = 0.0

    try:
        os.kill(pid, signal.SIGKILL)
    except OSError:
        pass
    try:
        os.waitpid(pid, 0)
    except OSError:
        pass
    try:
        os.close(fd)
    except OSError:
        pass

    bytes_0_1s = sum(len(d) for ts, d in events if 0.0 <= ts < 1.0)
    idle_chunks = [(ts, d) for ts, d in events if settle <= ts < settle + idle_sec]
    idle_bytes = sum(len(d) for _, d in idle_chunks)
    idle_sync = sum(d.count(b"\x1b[?2026l") for _, d in idle_chunks)
    idle_bursts = 0
    last_ts = -1.0
    for ts, _ in idle_chunks:
        if last_ts < 0 or ts - last_ts > 0.005:
            idle_bursts += 1
        last_ts = ts
    idle_wakeups = idle_sync if idle_sync > 0 else idle_bursts

    mouse_chunks = [(ts, d) for ts, d in events if settle + idle_sec <= ts < total_dur]
    mouse_bytes = sum(len(d) for _, d in mouse_chunks)

    return {
        "page": page,
        "cols": cols,
        "rows": rows,
        "proto": proto,
        "first_frame_ms": round(first_frame_ms, 2),
        "bytes_0_1s": bytes_0_1s,
        "idle_sec": idle_sec,
        "idle_bytes": idle_bytes,
        "idle_bytes_per_sec": round(idle_bytes / idle_sec, 1) if idle_sec > 0 else 0.0,
        "idle_wakeups": idle_wakeups,
        "idle_wakeups_per_sec": round(idle_wakeups / idle_sec, 2) if idle_sec > 0 else 0.0,
        "idle_cpu_ms": round(max(cpu_idle_end - cpu_idle_start, 0.0) * 1000.0, 2),
        "mouse_sec": mouse_sec,
        "mouse_sent": mouse_sent,
        "mouse_bytes": mouse_bytes,
        "mouse_bytes_per_sec": round(mouse_bytes / mouse_sec, 1) if mouse_sec > 0 else 0.0,
    }


def main():
    p = argparse.ArgumentParser()
    p.add_argument("--bin", default="./gallery")
    p.add_argument("--proto", default="kitty")
    p.add_argument("--page", required=True)
    p.add_argument("--cols", type=int, default=200)
    p.add_argument("--rows", type=int, default=60)
    p.add_argument("--settle", type=float, default=1.0)
    p.add_argument("--idle", type=float, default=10.0)
    p.add_argument("--mouse", type=float, default=2.0)
    p.add_argument("--json", action="store_true")
    args = p.parse_args()

    res = run_once(
        args.bin,
        args.proto,
        args.page,
        args.cols,
        args.rows,
        args.settle,
        args.idle,
        args.mouse,
    )
    if args.json:
        print(json.dumps(res))
    else:
        print(
            f"{res['page']:12s} {res['cols']}x{res['rows']} "
            f"first={res['first_frame_ms']:6.1f}ms "
            f"0-1s={res['bytes_0_1s']:7d}B "
            f"idle={res['idle_bytes_per_sec']:8.1f}B/s "
            f"wake={res['idle_wakeups_per_sec']:5.2f}/s "
            f"cpu={res['idle_cpu_ms']:6.1f}ms "
            f"mouse={res['mouse_bytes_per_sec']:8.1f}B/s"
        )


if __name__ == "__main__":
    main()
