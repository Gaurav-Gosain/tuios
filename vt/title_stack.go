package vt

import "unicode/utf8"

const maxTitleStack = 10

// MaxTitleBytes is the longest window title or icon name the emulator keeps,
// in bytes. A program can send a title of megabytes in one OSC, and the
// title and every entry of the title stack go into each snapshot of the pane.
const MaxTitleBytes = 4096

// ClampTitle cuts s to at most MaxTitleBytes, at a rune boundary.
func ClampTitle(s string) string {
	if len(s) <= MaxTitleBytes {
		return s
	}
	n := MaxTitleBytes
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

type savedTitle struct {
	icon, title       string
	hasIcon, hasTitle bool
	explicitIcon      string
}

func (e *Emulator) pushTitle(which int) bool {
	if which < 0 || which > 2 {
		return false
	}
	entry := savedTitle{
		icon: e.iconName, hasIcon: which != 2,
		title: e.title, hasTitle: which != 1,
		explicitIcon: e.explicitIcon,
	}
	if len(e.titleStack) >= maxTitleStack {
		e.titleStack = append(e.titleStack[:0], e.titleStack[1:]...)
	}
	e.titleStack = append(e.titleStack, entry)
	return true
}

func (e *Emulator) popTitle(which int) bool {
	if which < 0 || which > 2 {
		return false
	}
	if len(e.titleStack) == 0 {
		return true
	}
	entry := e.titleStack[len(e.titleStack)-1]
	e.titleStack = e.titleStack[:len(e.titleStack)-1]
	if entry.hasIcon && which != 2 {
		e.iconName = entry.icon
		if e.cb.IconName != nil {
			e.cb.IconName(entry.icon)
		}
		if entry.explicitIcon != e.explicitIcon {
			e.explicitIcon = entry.explicitIcon
			if e.cb.ExplicitIconName != nil {
				e.cb.ExplicitIconName(entry.explicitIcon)
			}
		}
	}
	if entry.hasTitle && which != 1 {
		e.title = entry.title
		if e.cb.Title != nil {
			e.cb.Title(entry.title)
		}
	}
	return true
}

func (s savedTitle) entry() TitleEntry {
	return TitleEntry{Title: s.title, Icon: s.icon, HasTitle: s.hasTitle, HasIcon: s.hasIcon, ExplicitIcon: s.explicitIcon}
}

func savedTitleOf(e TitleEntry) savedTitle {
	return savedTitle{title: e.Title, icon: e.Icon, hasTitle: e.HasTitle, hasIcon: e.HasIcon, explicitIcon: e.ExplicitIcon}
}
