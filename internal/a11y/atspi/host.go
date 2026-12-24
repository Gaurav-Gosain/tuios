//go:build linux

package atspi

import (
	"context"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/a11y"
)

const (
	hostWait  = time.Second
	hostNodes = 4096
)

func (b *Bridge) findHost() (ref, bool) {
	ctx, cancel := context.WithTimeout(context.Background(), hostWait)
	defer cancel()
	kids := func(r ref) (out []ref) {
		_ = b.conn.Object(r.Name, r.Path).CallWithContext(ctx, ifAcc+".GetChildren", 0).Store(&out)
		return out
	}
	above := ancestors(os.Getpid())
	left := hostNodes
	var focused func(r ref) (ref, bool)
	focused = func(r ref) (ref, bool) {
		if left--; left < 0 || ctx.Err() != nil {
			return ref{}, false
		}
		o := b.conn.Object(r.Name, r.Path)
		var role uint32
		if o.CallWithContext(ctx, ifAcc+".GetRole", 0).Store(&role) == nil && a11y.Role(role) == a11y.RoleTerminal {
			var st []uint32
			ok := o.CallWithContext(ctx, ifAcc+".GetState", 0).Store(&st) == nil
			return r, ok && len(st) > 0 && a11y.States(st[0]).Has(a11y.Focused)
		}
		for _, k := range kids(r) {
			if h, ok := focused(k); ok {
				return h, true
			}
		}
		return ref{}, false
	}
	for _, app := range kids(ref{registry, rootPath}) {
		var pid uint32
		if b.conn.BusObject().CallWithContext(ctx, "org.freedesktop.DBus.GetConnectionUnixProcessID", 0, app.Name).Store(&pid) != nil || !above[int(pid)] {
			continue
		}
		if h, ok := focused(app); ok {
			return h, true
		}
	}
	return ref{}, false
}

func ancestors(pid int) map[int]bool {
	out := map[int]bool{}
	for {
		stat, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
		if err != nil {
			return out
		}
		f := strings.Fields(string(stat[strings.LastIndexByte(string(stat), ')')+1:]))
		if len(f) < 2 {
			return out
		}
		pid, err = strconv.Atoi(f[1])
		if err != nil || pid <= 1 || out[pid] {
			return out
		}
		out[pid] = true
	}
}
