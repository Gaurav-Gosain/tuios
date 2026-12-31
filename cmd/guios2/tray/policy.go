// Package tray holds the Iris system tray popover and desktop notification
// policy for guios2. Notifications fire only when an agent needs the person
// or when a long task ends, and never for mail between agents.
package tray

import (
	"fmt"
	"sync"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2"

	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
	"github.com/Gaurav-Gosain/tuios/internal/guios/settings"
)

// EventKind identifies what happened in a daemon session.
type EventKind int

const (
	EventNeedsYou EventKind = iota
	EventTaskEnded
	EventAgentMail
	EventHumanMail
)

// Option is one clickable answer choice shown on a waiting tray item.
type Option struct {
	Value   string
	Label   string
	Primary bool
}

// OptionsFromAgent turns agent question or approval choices into tray action
// buttons. Approvals receive Allow/Deny buttons; questions keep their own
// answer options and never show Allow/Deny.
func OptionsFromAgent(choices []string, isApproval bool) []Option {
	if isApproval {
		if len(choices) == 0 {
			return []Option{
				{Value: "once", Label: "Allow", Primary: true},
				{Value: "deny", Label: "Deny"},
			}
		}
		var out []Option
		for i, c := range choices {
			lbl := c
			switch c {
			case "once", "approve":
				lbl = "Allow"
			case "always", "approve_always":
				lbl = "Allow always"
			case "deny":
				lbl = "Deny"
			}
			out = append(out, Option{Value: c, Label: lbl, Primary: i == 0})
		}
		return out
	}
	if len(choices) == 0 {
		return nil
	}
	out := make([]Option, len(choices))
	for i, c := range choices {
		out[i] = Option{Value: c, Label: c, Primary: i == 0}
	}
	return out
}

// Event describes one candidate notification from a local or remote daemon.
type Event struct {
	ID            string
	RowKey        string
	QuestionID    string
	Kind          EventKind
	Host          string
	Session       string
	Window        string
	Agent         string
	Title         string
	Body          string
	Duration      time.Duration
	Failed        bool
	BetweenAgents bool
	IsApproval    bool
	Options       []Option
}

// DefaultLongTaskThreshold is the minimum run time before a finished task
// notifies the person.
const DefaultLongTaskThreshold = 10 * time.Second

// Policy decides which events notify the person and enter the tray feed.
type Policy struct {
	LongTaskThreshold time.Duration
}

// ShouldNotify reports whether ev should trigger a desktop notification under
// cfg. Mail between agents always returns false.
func (p Policy) ShouldNotify(ev Event, cfg settings.Settings) bool {
	if ev.Kind == EventAgentMail || ev.BetweenAgents {
		return false
	}
	switch ev.Kind {
	case EventNeedsYou:
		return cfg.NotifyWaiting
	case EventTaskEnded:
		thresh := p.LongTaskThreshold
		if thresh <= 0 {
			thresh = DefaultLongTaskThreshold
		}
		if ev.Duration < thresh {
			return false
		}
		if ev.Failed {
			return cfg.NotifyFailed
		}
		return cfg.NotifyDone
	default:
		return false
	}
}

// ShouldShowInTray reports whether ev belongs in the tray popover. Mail
// between agents is never shown.
func (p Policy) ShouldShowInTray(ev Event) bool {
	if ev.Kind == EventAgentMail || ev.BetweenAgents {
		return false
	}
	switch ev.Kind {
	case EventNeedsYou:
		return true
	case EventTaskEnded:
		thresh := p.LongTaskThreshold
		if thresh <= 0 {
			thresh = DefaultLongTaskThreshold
		}
		return ev.Duration >= thresh
	default:
		return false
	}
}

// Notifier filters daemon events through Policy, deduplicates by event ID,
// and dispatches allowed OS notifications.
type Notifier struct {
	Policy   Policy
	Settings func() settings.Settings
	Send     func(mygo.NotificationOptions) error

	mu   sync.Mutex
	seen map[string]bool
}

// NewNotifier creates a Notifier backed by cfg and send. When send is nil,
// live OS notifications use mygo.NewNotification.
func NewNotifier(cfg func() settings.Settings, send func(mygo.NotificationOptions) error) *Notifier {
	if cfg == nil {
		cfg = settings.Default
	}
	if send == nil {
		send = func(o mygo.NotificationOptions) error {
			return mygo.NewNotification(o).Show()
		}
	}
	return &Notifier{
		Policy:   Policy{LongTaskThreshold: DefaultLongTaskThreshold},
		Settings: cfg,
		Send:     send,
		seen:     map[string]bool{},
	}
}

// Handle evaluates ev and sends a notification if Policy allows it and its
// ID has not already been sent. It returns true when a notification was sent.
func (n *Notifier) Handle(ev Event) bool {
	cfg := n.Settings()
	if !n.Policy.ShouldNotify(ev, cfg) {
		return false
	}
	n.mu.Lock()
	if ev.ID != "" && n.seen[ev.ID] {
		n.mu.Unlock()
		return false
	}
	if ev.ID != "" {
		n.seen[ev.ID] = true
	}
	n.mu.Unlock()

	title := ev.Title
	if title == "" {
		title = defaultTitle(ev)
	}
	sub := ev.Session
	if ev.Host != "" {
		if sub != "" {
			sub += " · " + ev.Host
		} else {
			sub = ev.Host
		}
	}
	var acts []mygo.NotificationAction
	for i, opt := range ev.Options {
		if i >= 4 {
			break
		}
		acts = append(acts, mygo.NotificationAction{
			ID:          fmt.Sprintf("opt:%d", i),
			Title:       opt.Label,
			Destructive: opt.Value == "deny",
		})
	}
	opts := mygo.NotificationOptions{
		ID:       ev.ID,
		Title:    title,
		Subtitle: sub,
		Body:     ev.Body,
		Silent:   !cfg.NotifySound,
		Actions:  acts,
	}
	return n.Send(opts) == nil
}

func defaultTitle(ev Event) string {
	who := ev.Agent
	if who != "" {
		who = proto.AgentDisplayName(who, "", "")
	}
	if who == "" {
		who = ev.Session
	}
	if who == "" {
		who = "Agent"
	}
	switch ev.Kind {
	case EventNeedsYou:
		return who + " needs you"
	case EventTaskEnded:
		if ev.Failed {
			return who + " failed"
		}
		return fmt.Sprintf("%s finished (%s)", who, formatDuration(ev.Duration))
	default:
		return who
	}
}

func formatDuration(d time.Duration) string {
	d = d.Round(time.Second)
	if d < time.Minute {
		return fmt.Sprintf("%ds", int(d.Seconds()))
	}
	m := int(d / time.Minute)
	sec := int((d % time.Minute) / time.Second)
	if sec == 0 {
		return fmt.Sprintf("%dm", m)
	}
	return fmt.Sprintf("%dm %ds", m, sec)
}
