package session

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/integration"
)

// AgentRunID matches a lead pane and its conversation without sending the conversation ID to its children.
func AgentRunID(window, harness, conversation string) string {
	if window == "" || harness == "" || conversation == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(window + "\x00" + harness + "\x00" + conversation))
	return hex.EncodeToString(sum[:16])
}

func resumeLead(w *WindowState) (run, machine, as string) {
	if w.AgentLaunch != nil && (!w.AgentLaunch.Led || resumeLaunchOf(w) == nil) {
		return "", "", ""
	}
	if ref, link := w.StartedBy, w.AgentLink; ref != nil && link != nil {
		return AgentRunID(ref.Window, link.Harness, link.AgentSessionID), "", ""
	}
	if l := w.LinkLead; l != nil && l.Machine != "" && l.As != "" {
		return l.Run, l.Machine, l.As
	}
	return "", "", ""
}

func hostResumeDisplay(out *AttentionItem, in AttentionItem) {
	if in.Kind != AttentionResume || in.AgentSessionID == "" {
		return
	}
	out.AgentResume = true
	out.Ended = attentionText(in.Ended, attentionMaxSummary)
	out.LastActivity = activityExcerpt(in.LastActivity)
	out.EndedAt = in.EndedAt
	out.NewPane = in.NewPane
	out.WaitsFor = attentionText(in.WaitsFor, 32)
	for _, flag := range in.LeftOut[:min(len(in.LeftOut), hostAttentionMaxOptions)] {
		out.LeftOut = append(out.LeftOut, attentionText(flag, 64))
	}
	for _, flag := range in.RiskyFlags[:min(len(in.RiskyFlags), hostAttentionMaxOptions)] {
		out.RiskyFlags = append(out.RiskyFlags, attentionText(flag, 64))
	}
	if in.LeadMachine != "" && in.LeadMachine == config.ThisMachine() && in.LeadAs == out.Host && len(in.LeadRun) == 32 {
		if _, err := hex.DecodeString(in.LeadRun); err == nil {
			out.LeadRun = in.LeadRun
		}
	}
}

func activityExcerpt(text string) string {
	s := attentionText(integration.FirstLine(text), attentionMaxSummary)
	if strings.Contains(s, "--resume") || strings.Contains(s, "--append-system-prompt") || strings.HasPrefix(s, "Omitted --") {
		return ""
	}
	return s
}

func resumeActivity(e AgentActivityEntry) string {
	switch e.Kind {
	case ActivityTurnEnd, ActivitySaid:
		return activityExcerpt(e.Text)
	case ActivityTool, ActivityToolDone, ActivityToolFailed:
		switch strings.ToLower(e.Tool) {
		case "read", "read_file":
			return "Read a file"
		case "edit", "write", "apply_patch", "write_file":
			return "Worked on a file"
		case "grep", "glob", "search":
			return "Searched files"
		case "bash", "shell", "exec_command":
			return "Ran a command"
		}
	}
	return ""
}

func (p *PTY) exitTime() int64 {
	p.exitedMu.RLock()
	defer p.exitedMu.RUnlock()
	return p.exitedAt
}
