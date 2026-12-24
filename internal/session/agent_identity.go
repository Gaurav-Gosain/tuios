package session

import (
	"slices"
	"sync"

	"github.com/Gaurav-Gosain/tuios/internal/procinfo"
)

const keptIdentityMax = 256

type keptIdentity struct {
	start    uint64
	exeID    procinfo.FileID
	hasExeID bool
	comm     string
	argv     []string
	exe      string
	harness  string
	rule     string
}

type keptIdentities struct {
	mu   sync.Mutex
	byID map[int]keptIdentity
}

func (k keptIdentity) same(info foregroundInfo) bool {
	return k.comm == info.comm && slices.Equal(k.argv, info.argv)
}

func (k *keptIdentities) keep(info foregroundInfo, harnessID, rule string) {
	if k == nil || info.pid <= 0 || info.exe == "" {
		return
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	if was, ok := k.byID[info.pid]; ok && was.same(info) && was.exe == info.exe && was.harness == harnessID {
		return
	}
	start, ok := procinfo.StartTime(info.pid)
	if !ok {
		return
	}
	exeID, hasExeID := procinfo.ExeID(info.pid)
	if k.byID == nil {
		k.byID = map[int]keptIdentity{}
	}
	if len(k.byID) >= keptIdentityMax {
		for pid, was := range k.byID {
			if at, ok := procinfo.StartTime(pid); !ok || at != was.start {
				delete(k.byID, pid)
			}
		}
	}
	k.byID[info.pid] = keptIdentity{
		start:    start,
		exeID:    exeID,
		hasExeID: hasExeID,
		comm:     info.comm,
		argv:     slices.Clone(info.argv),
		exe:      info.exe,
		harness:  harnessID,
		rule:     rule,
	}
}

func (k *keptIdentities) find(info foregroundInfo) (harnessID, rule string, ok bool) {
	if k == nil || info.pid <= 0 {
		return "", "", false
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	was, ok := k.byID[info.pid]
	if !ok {
		return "", "", false
	}
	if start, timed := procinfo.StartTime(info.pid); !timed || start != was.start || !was.same(info) {
		delete(k.byID, info.pid)
		return "", "", false
	}
	if was.hasExeID {
		if exeID, ok := procinfo.ExeID(info.pid); !ok || exeID != was.exeID {
			delete(k.byID, info.pid)
			return "", "", false
		}
	}
	return was.harness, was.rule, true
}
