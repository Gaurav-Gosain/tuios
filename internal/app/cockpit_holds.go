package app

import (
	"strings"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

func inboxListHolds(client *session.VerbClient) (rows []session.HoldRow, ok bool) {
	var res struct {
		Holds []session.HoldRow `json:"holds"`
	}
	raw, err := client.CallWithTimeout("list-holds", nil, 5*time.Second)
	return res.Holds, err == nil && jsonx.Unmarshal(raw, &res) == nil
}

func holdOnThing(h *session.HoldRow) bool { return h != nil && (h.Number != 0 || h.WaitsFor != "") }

func (m *OS) ckHoldWords(e sidebarAgentEntry) (words, note string) {
	for i := range m.Inbox.ck.holds {
		h := &m.Inbox.ck.holds[i]
		if e.WindowID == "" || h.Holder != e.WindowID && h.HolderRemotePane != e.WindowID || !holdOnThing(h) {
			continue
		}
		var names []string
		for name := range strings.SplitSeq(h.Name, ", ") {
			names = append(names, printableTitle(name[strings.LastIndexAny(name, "/\\:")+1:]))
		}
		name := strings.Join(names, ", ")
		if h.WaitsFor != "" {
			return "waits for " + name, "Waits for " + name + ". It is held by " + printableTitle(h.WaitsFor) + "."
		}
		words, note = "holds "+name, "Holds "+name+": "+printableTitle(h.Reason)+"."
	}
	return words, note
}
