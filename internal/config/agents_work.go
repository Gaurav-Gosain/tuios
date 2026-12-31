package config

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
)

// RiskConfig is the [agents.approvals.risk] table.
type RiskConfig struct {
	// Builtin keeps the rules tuios ships. Unset means true.
	Builtin *bool `toml:"builtin,omitempty"`
	// PanesMayAllow lets a pane holding the respond grant allow an approval
	// that matched a rule. Off by default: such a pane may deny it and not
	// allow it, and only the person allows it.
	PanesMayAllow bool `toml:"panes_may_allow,omitempty"`
	// Rules are rules of the person's own, added to the shipped ones.
	Rules []RiskRuleConfig `toml:"rule,omitempty"`
}

// RiskRuleConfig is one [[agents.approvals.risk.rule]].
type RiskRuleConfig struct {
	// Name is what the Inbox and the risk list call the rule.
	Name string `toml:"name"`
	// Tools are the tool names the rule applies to. Empty applies it to
	// every tool.
	Tools []string `toml:"tools,omitempty"`
	// Pattern is an RE2 regular expression matched against each command
	// segment of the call.
	Pattern string `toml:"pattern"`
}

// BuiltinRules reports whether the shipped risk rules apply.
func (r RiskConfig) BuiltinRules() bool {
	return r.Builtin == nil || *r.Builtin
}

// PlansHeld reports whether plans are held for the Inbox, for the harnesses
// Enabled names.
func (c ApprovalsConfig) PlansHeld() bool {
	return c.HoldPlans == nil || *c.HoldPlans
}

// Recap modes: where the away recap is shown.
const (
	// RecapToast shows it in the dock when the person comes back to a pane,
	// as well as in the Inbox and agent-log.
	RecapToast = "toast"
	// RecapInbox shows it only in the Inbox's Finished detail and agent-log.
	RecapInbox = "inbox"
	// RecapOff shows it only in agent-log.
	RecapOff = "off"
)

// RecapModes lists the valid values for agents.recap.mode.
var RecapModes = []string{RecapToast, RecapInbox, RecapOff}

// DefaultRecapAway is how long the person must have been away from a pane
// for the dock to show a recap when they come back.
const DefaultRecapAway = 10 * time.Minute

// DefaultRecapTestPatterns are the commands the recap reads as a test run.
var DefaultRecapTestPatterns = []string{
	"go test", "npm test", "pnpm test", "yarn test", "bun test", "pytest",
	"cargo test", "make test", "jest", "vitest", "mvn test", "gradle test",
}

// RecapConfig is the [agents.recap] table.
type RecapConfig struct {
	// Mode is one of RecapModes. Empty means toast.
	Mode string `toml:"mode,omitempty"`
	// Away is a Go duration ("10m"). Empty means DefaultRecapAway.
	Away string `toml:"away,omitempty"`
	// TestPatterns replaces DefaultRecapTestPatterns when set.
	TestPatterns []string `toml:"test_patterns,omitempty"`
}

// ResolvedRecap is RecapConfig with its defaults applied and bad values
// replaced by them.
type ResolvedRecap struct {
	Mode         string
	Away         time.Duration
	TestPatterns []string
}

// Resolved applies the defaults. A value validation warns about reads as its
// default.
func (c RecapConfig) Resolved() ResolvedRecap {
	out := ResolvedRecap{Mode: RecapToast, Away: DefaultRecapAway, TestPatterns: DefaultRecapTestPatterns}
	if m := strings.ToLower(strings.TrimSpace(c.Mode)); slices.Contains(RecapModes, m) {
		out.Mode = m
	}
	if d, err := time.ParseDuration(strings.TrimSpace(c.Away)); err == nil && d > 0 {
		out.Away = d
	}
	if len(c.TestPatterns) > 0 {
		out.TestPatterns = slices.Clone(c.TestPatterns)
	}
	return out
}

// Queue bounds: how many messages one pane's delivery queue may hold.
const (
	DefaultQueueMax = 8
	MaxQueueMax     = 64
)

// QueueConfig is the [agents.queue] table.
type QueueConfig struct {
	// Max is how many messages one pane's queue holds. Zero means the
	// default, 8; values past 64 read as 64.
	Max int `toml:"max,omitempty"`
}

// MaxEntries is Max with its default and bound applied.
func (c QueueConfig) MaxEntries() int {
	switch {
	case c.Max <= 0:
		return DefaultQueueMax
	case c.Max > MaxQueueMax:
		return MaxQueueMax
	}
	return c.Max
}

// MailConfig is the [agents.mail] table.
type MailConfig struct {
	// Wake types a one-line prompt into an agent at rest that has mail it
	// was not told about, through the delivery queue. Unset means true.
	Wake *bool `toml:"wake,omitempty"`
	// QuestionsToParent sends a question from a delegated child agent to
	// its parent agent by mail first, and to the person's Inbox after ten
	// minutes with no answer. False sends it to the Inbox at once. Unset
	// means true.
	QuestionsToParent *bool `toml:"questions_to_parent,omitempty"`
	// AllowCommands makes start-agent pass a rule for that one session to a
	// harness that takes one, so the agent reads its own mail and sends mail
	// without a question. Unset means true.
	AllowCommands *bool `toml:"allow_commands,omitempty"`
	// Archive keeps the direct mail a session's ring drops in a file in the
	// state folder, until the session ends. Unset means true.
	Archive *bool `toml:"archive,omitempty"`
	// News says which agent gets mail when an agent that it started
	// finishes, stops, goes silent or ends: parent, root (the parent and the
	// first agent of the chain) or off. Empty means parent.
	News string `toml:"news,omitempty"`
}

// The values of agents.mail.news and of start-agent --news.
const (
	AgentNewsParent = "parent"
	AgentNewsRoot   = "root"
	AgentNewsOff    = "off"
)

// AgentNewsModes lists the values of agents.mail.news.
var AgentNewsModes = []string{AgentNewsParent, AgentNewsRoot, AgentNewsOff}

// NewsMode is News with its default applied.
func (c MailConfig) NewsMode() string {
	if m := strings.ToLower(strings.TrimSpace(c.News)); slices.Contains(AgentNewsModes, m) {
		return m
	}
	return AgentNewsParent
}

// WakeOn reports whether an idle agent is told about its mail. It is unless
// the file says wake = false.
func (c MailConfig) WakeOn() bool { return c.Wake == nil || *c.Wake }

// AllowCommandsOn reports whether a started agent may use its mail without a
// question of its harness. It may unless the file says allow_commands = false.
func (c MailConfig) AllowCommandsOn() bool { return c.AllowCommands == nil || *c.AllowCommands }

// ArchiveOn reports whether the mail a ring drops is kept on disk. It is
// unless the file says archive = false.
func (c MailConfig) ArchiveOn() bool { return c.Archive == nil || *c.Archive }

// QuestionsToParentOn reports whether a delegated child's question goes to
// its parent agent first. It does unless the file says
// questions_to_parent = false.
func (c MailConfig) QuestionsToParentOn() bool {
	return c.QuestionsToParent == nil || *c.QuestionsToParent
}

// Checkpoint bounds: how many checkpoints one pane keeps.
const (
	DefaultCheckpointClosedDays  = 30
	DefaultCheckpointClosedLimit = 2000
	DefaultCheckpointKeep        = 50
	MaxCheckpointKeep            = 1000
)

// CheckpointsConfig is the [agents.checkpoints] table.
type CheckpointsConfig struct {
	// Enabled saves a checkpoint of a pane's git work tree each time its
	// agent finishes a turn. Unset means true.
	Enabled *bool `toml:"enabled,omitempty"`
	// Keep is how many checkpoints one pane keeps. Zero means the default,
	// 50; values past 1000 read as 1000.
	Keep int `toml:"keep,omitempty"`
	// ClosedDays and ClosedLimit apply across closed panes of a repository.
	ClosedDays  int `toml:"closed_days,omitempty"`
	ClosedLimit int `toml:"closed_limit,omitempty"`
	// MigrateLegacy permits archiving numbered refs with no local owner.
	MigrateLegacy bool `toml:"migrate_legacy,omitempty"`
	// MaxUntrackedMB is the size past which an untracked file is left out
	// of a checkpoint, in megabytes, and is not read by review, review-stage,
	// fan compare or fan diff either. Zero means the default, 50. A negative
	// value means no limit.
	MaxUntrackedMB int `toml:"max_untracked_mb,omitempty"`
}

// DefaultCheckpointMaxUntrackedMB is the default of max_untracked_mb.
const DefaultCheckpointMaxUntrackedMB = 50

// MaxUntrackedBytes is MaxUntrackedMB in bytes with its default applied, and
// zero for no limit.
func (c CheckpointsConfig) MaxUntrackedBytes() int64 {
	switch {
	case c.MaxUntrackedMB < 0:
		return 0
	case c.MaxUntrackedMB == 0:
		return DefaultCheckpointMaxUntrackedMB << 20
	}
	return int64(c.MaxUntrackedMB) << 20
}

// On reports whether checkpoints are taken.
func (c CheckpointsConfig) On() bool { return c.Enabled == nil || *c.Enabled }

// KeepCount is Keep with its default and bound applied.
func (c CheckpointsConfig) KeepCount() int {
	switch {
	case c.Keep <= 0:
		return DefaultCheckpointKeep
	case c.Keep > MaxCheckpointKeep:
		return MaxCheckpointKeep
	}
	return c.Keep
}

// ClosedRetention returns the lifetime and count target for closed panes.
func (c CheckpointsConfig) ClosedRetention() (days, limit int) {
	days, limit = c.ClosedDays, c.ClosedLimit
	if days <= 0 {
		days = DefaultCheckpointClosedDays
	}
	if limit <= 0 {
		limit = DefaultCheckpointClosedLimit
	}
	return days, limit
}

func validateAgentWork(cfg *UserConfig, result *ValidationResult) {
	warn := func(field, key, msg string) {
		result.Warnings = append(result.Warnings, ValidationError{Field: field, Key: key, Message: msg})
	}
	recap := cfg.Agents.Recap
	if m := strings.ToLower(strings.TrimSpace(recap.Mode)); m != "" && !slices.Contains(RecapModes, m) {
		warn("agents.recap", "mode", fmt.Sprintf("'%s' is not a valid value (allowed: %s); read as %s", recap.Mode, strings.Join(RecapModes, ", "), RecapToast))
	}
	if a := strings.TrimSpace(recap.Away); a != "" {
		if d, err := time.ParseDuration(a); err != nil || d <= 0 {
			warn("agents.recap", "away", fmt.Sprintf("'%s' is not a duration such as 10m. tuios reads it as %s", recap.Away, DefaultRecapAway))
		}
	}
	if h := strings.ToLower(strings.TrimSpace(cfg.Agents.HerdrProtocol)); h != "" && h != NormalizeHerdrProtocol(h) {
		warn("agents", "herdr_protocol", fmt.Sprintf("'%s' is not a valid value (allowed: %s, %s, %s); read as %s",
			cfg.Agents.HerdrProtocol, HerdrProtocolAlways, HerdrProtocolAgents, HerdrProtocolOff, HerdrProtocolAlways))
	}
	if h := strings.ToLower(strings.TrimSpace(cfg.Agents.HostProgramStatus)); h != "" && h != HostProgramStatusAuto && h != NormalizeHostProgramStatus(h) {
		warn("agents", "host_program_status", fmt.Sprintf("'%s' is not a valid value (allowed: %s, %s, %s); read as %s",
			cfg.Agents.HostProgramStatus, HostProgramStatusSession, HostProgramStatusPanes, HostProgramStatusOff, HostProgramStatusSession))
	}
	if v := strings.ToLower(strings.TrimSpace(cfg.Agents.SilentAfter)); v != "" && v != "off" {
		if _, err := time.ParseDuration(v); err != nil {
			warn("agents", "silent_after", fmt.Sprintf("'%s' is not a duration such as 10m. tuios reads it as %s", cfg.Agents.SilentAfter, DefaultSilentAfter))
		}
	}
	if n := strings.ToLower(strings.TrimSpace(cfg.Agents.Mail.News)); n != "" && n != cfg.Agents.Mail.NewsMode() {
		warn("agents.mail", "news", fmt.Sprintf("'%s' is not a valid value (allowed: %s); read as %s", cfg.Agents.Mail.News, strings.Join(AgentNewsModes, ", "), AgentNewsParent))
	}
	for key, value := range map[string]int{"closed_days": cfg.Agents.Checkpoints.ClosedDays, "closed_limit": cfg.Agents.Checkpoints.ClosedLimit} {
		if value < 0 {
			warn("agents.checkpoints", key, "A negative value uses the default. Set a positive number.")
		}
	}
	if k := cfg.Agents.Checkpoints.Keep; k < 0 || k > MaxCheckpointKeep {
		warn("agents.checkpoints", "keep", fmt.Sprintf("%d is outside 1 to %d, so it reads as %d", k, MaxCheckpointKeep, cfg.Agents.Checkpoints.KeepCount()))
	}
	if q := cfg.Agents.Queue.Max; q < 0 || q > MaxQueueMax {
		warn("agents.queue", "max", fmt.Sprintf("%d is outside 1 to %d. tuios reads it as %d", q, MaxQueueMax, cfg.Agents.Queue.MaxEntries()))
	}
	for i, rule := range cfg.Agents.Approvals.Risk.Rules {
		key := fmt.Sprintf("rule[%d]", i)
		if strings.TrimSpace(rule.Name) == "" {
			warn("agents.approvals.risk", key, "a rule has no name, so the Inbox cannot say which rule matched. tuios ignores the rule")
			continue
		}
		if _, err := regexp.Compile(rule.Pattern); err != nil || strings.TrimSpace(rule.Pattern) == "" {
			warn("agents.approvals.risk", key, fmt.Sprintf("rule %q has no pattern RE2 can compile. tuios ignores the rule", rule.Name))
		}
	}
}

// Durations of appearance.sidebar.agent_rest_fold.
const (
	// DefaultAgentRestFold is how long an agent row rests before the rail
	// folds it into one line.
	DefaultAgentRestFold = time.Hour
	// AgentRestFoldOff turns folding off.
	AgentRestFoldOff = "off"
)

// ParseAgentRestFold reads appearance.sidebar.agent_rest_fold: a Go duration,
// or off (or 0) for never. ok is false for anything else, which reads as the
// default.
func ParseAgentRestFold(v string) (d time.Duration, ok bool) {
	v = strings.ToLower(strings.TrimSpace(v))
	switch v {
	case "":
		return DefaultAgentRestFold, true
	case AgentRestFoldOff, "0":
		return 0, true
	}
	d, err := time.ParseDuration(v)
	if err != nil || d < 0 {
		return DefaultAgentRestFold, false
	}
	return d, true
}

func checkAgentRestFold(v string) error {
	if _, ok := ParseAgentRestFold(v); !ok {
		return errfmt.Errorf("%q is not a duration such as 1h, or off", v)
	}
	return nil
}

// ParseDoneHold reads how long a completed turn keeps its done mark.
// An invalid setting leaves the hold disabled.
func ParseDoneHold(v string) (time.Duration, bool) {
	v = strings.TrimSpace(v)
	if v == "" || v == "0" || strings.EqualFold(v, "off") {
		return 0, true
	}
	d, err := time.ParseDuration(v)
	if err != nil || d < 0 {
		return 0, false
	}
	return d, true
}

func checkDoneHold(v string) error {
	if _, ok := ParseDoneHold(v); !ok {
		return errfmt.Errorf("%q is not a valid duration. Use a duration such as 1h, off or 0", v)
	}
	return nil
}
