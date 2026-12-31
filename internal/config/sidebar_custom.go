package config

import (
	"fmt"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
)

// SidebarCustomConfig is [appearance.sidebar.custom].
//
// It stays out of the option registry on purpose, so set-option and
// set-config cannot set the command. The command runs outside every pane on
// every refresh, as dock commands and hooks do, and in the default open mode
// any pane can call set-option. The section's place in the layout stays
// settable; only what it runs is not. daemon.respond_from_shell is kept out
// of the registry for the same reason.
type SidebarCustomConfig struct {
	// Title is the section's heading. Empty means SidebarCustomDefaultTitle.
	Title string `toml:"title,omitempty"`
	// Command is run through sh -c. Each line of its stdout is a row.
	Command string `toml:"command,omitempty"`
	// Refresh is when to run it: "once" (the default), a duration such as
	// "30s", or "event:TYPE[,TYPE]". "push" is refused. A stream source
	// ignores it: the stream says when its rows change.
	Refresh string `toml:"refresh,omitempty"`
	// Source is how stdout is read: "text" (the default), one row per line;
	// "json", one JSON row set per run; or "stream", a command that stays
	// running and writes one JSON row set per line.
	Source string `toml:"source,omitempty"`
	// MaxRows caps the rows of a JSON row set. 0 means
	// SidebarCustomDefaultRows, and SidebarCustomMaxRows is the ceiling.
	MaxRows int `toml:"max_rows,omitempty"`
}

// The sources of the custom section.
const (
	SidebarCustomSourceText   = "text"
	SidebarCustomSourceJSON   = "json"
	SidebarCustomSourceStream = "stream"
)

// SidebarCustomSources lists the sources, the default first.
func SidebarCustomSources() []string {
	return []string{SidebarCustomSourceText, SidebarCustomSourceJSON, SidebarCustomSourceStream}
}

const (
	// SidebarCustomDefaultRows is the row cap of a JSON row set when
	// max_rows is not set.
	SidebarCustomDefaultRows = 50
	// SidebarCustomMaxRows is the highest max_rows. A larger value is cut
	// to it.
	SidebarCustomMaxRows = 200
	// SidebarCustomStreamGap is the shortest time between two redraws of a
	// stream. A row set that arrives sooner waits, and a newer one replaces
	// it, so a stream that writes in a tight loop costs at most this rate.
	SidebarCustomStreamGap = 250 * time.Millisecond
)

// ResolvedSource is the source the section reads, with an unknown value
// read as text.
func (c SidebarCustomConfig) ResolvedSource() string {
	switch s := strings.ToLower(strings.TrimSpace(c.Source)); s {
	case SidebarCustomSourceJSON, SidebarCustomSourceStream:
		return s
	}
	return SidebarCustomSourceText
}

// ResolvedMaxRows is the row cap of a JSON row set.
func (c SidebarCustomConfig) ResolvedMaxRows() int {
	switch {
	case c.MaxRows <= 0:
		return SidebarCustomDefaultRows
	case c.MaxRows > SidebarCustomMaxRows:
		return SidebarCustomMaxRows
	}
	return c.MaxRows
}

// ResolvedRefresh is the refresh the section runs on. A stream gets push,
// which only the stream source can ask for.
func (c SidebarCustomConfig) ResolvedRefresh() (DockRefresh, error) {
	if c.ResolvedSource() == SidebarCustomSourceStream {
		return DockRefresh{Kind: DockRefreshPush}, nil
	}
	return ParseSidebarCustomRefresh(c.Refresh)
}

// SidebarCustomDefaultTitle is the heading the section draws when the table
// names none.
const SidebarCustomDefaultTitle = "Custom"

// ResolvedTitle is the heading the section draws.
func (c SidebarCustomConfig) ResolvedTitle() string {
	if t := strings.TrimSpace(c.Title); t != "" {
		return t
	}
	return SidebarCustomDefaultTitle
}

// HasCommand reports whether the table names a command to run.
func (c SidebarCustomConfig) HasCommand() bool {
	return strings.TrimSpace(c.Command) != ""
}

// ParseSidebarCustomRefresh reads the section's refresh field. It is the
// dock's grammar with push taken out.
func ParseSidebarCustomRefresh(s string) (DockRefresh, error) {
	refresh, err := ParseDockRefresh(s)
	if err != nil {
		return DockRefresh{}, err
	}
	if refresh.Kind == DockRefreshPush {
		return DockRefresh{}, errfmt.Errorf("the rail section refuses refresh %q. "+
			"A command that keeps running cannot see a change of the focus or of the section's size. "+
			"Use once, a duration or event:TYPE, or set source = \"stream\"", strings.TrimSpace(s))
	}
	return refresh, nil
}

// SidebarCustomPlaced reports whether the layout names the custom section.
func SidebarCustomPlaced(sections string) bool {
	for _, e := range ParseSidebarSections(sections) {
		if e.Name == SidebarSectionCustom {
			return true
		}
	}
	return false
}

func validateSidebarCustom(cfg *UserConfig, result *ValidationResult) {
	sidebar := cfg.Appearance.Sidebar
	var override *SidebarEdgeConfig
	if sidebar.Position == "left" {
		override = sidebar.Left
	} else if sidebar.Position != "hidden" {
		override = sidebar.Right
	}
	if override != nil && override.Custom != nil {
		return
	}
	custom := sidebar.Custom
	sections := sidebar.Sections
	if override != nil && override.Sections != "" {
		sections = override.Sections
	}
	placed := SidebarCustomPlaced(sections)
	warn := func(key, message string) {
		result.Warnings = append(result.Warnings, ValidationError{
			Field: "appearance.sidebar.custom", Key: key, Message: message,
		})
	}
	if placed && !custom.HasCommand() {
		warn("command", "the layout names the custom section but no command is set, so it draws its title over nothing")
	}
	if !placed && custom.HasCommand() {
		warn("command", `a command is set but "custom" is not in appearance.sidebar.sections, so it never runs`)
	}
	validateSidebarSource(custom, warn)
}

func validateSidebarSource(custom SidebarCustomConfig, warn func(string, string)) {
	if s := strings.TrimSpace(custom.Source); s != "" && !strings.EqualFold(s, custom.ResolvedSource()) {
		warn("source", fmt.Sprintf("source %q is not one of %s. The section reads text", s, strings.Join(SidebarCustomSources(), ", ")))
	}
	if custom.MaxRows < 0 || custom.MaxRows > SidebarCustomMaxRows {
		warn("max_rows", fmt.Sprintf("max_rows %d is out of range. The section uses %d. The range is 1 to %d",
			custom.MaxRows, custom.ResolvedMaxRows(), SidebarCustomMaxRows))
	}
	if custom.ResolvedSource() == SidebarCustomSourceStream {
		if r := strings.TrimSpace(custom.Refresh); r != "" && r != "once" {
			warn("refresh", fmt.Sprintf("The stream ignores refresh %q. Remove the refresh setting.", r))
		}
		return
	}
	refresh, err := ParseSidebarCustomRefresh(custom.Refresh)
	switch {
	case err != nil:
		warn("refresh", err.Error()+". The section runs nothing")
	case refresh.Kind == DockRefreshEvent:
		for _, event := range refresh.Events {
			if IsDockEventType(event) {
				continue
			}
			warn("refresh", fmt.Sprintf("nothing fires %q, so the section never refreshes. The events are %s",
				event, strings.Join(DockEventTypes(), ", ")))
		}
	}
}
