//go:build js

package app

import "charm.land/lipgloss/v2"

const overlayKindProjectNotice = "projectnotice"

type projectNoticeState struct{ open bool }

func (m *OS) projectNoticeOnStart(bool) {}

// ProjectNoticeOpen is always false in the browser build.
func (m *OS) ProjectNoticeOpen() bool { return false }

// CloseProjectNotice does nothing in the browser build.
func (m *OS) CloseProjectNotice() {}

// ProjectNoticeEsc never takes esc in the browser build.
func (m *OS) ProjectNoticeEsc() bool { return false }

// ProjectNoticeClick never takes a click in the browser build.
func (m *OS) ProjectNoticeClick(int, int) bool { return false }

func (m *OS) renderProjectNotice(layers []*lipgloss.Layer) []*lipgloss.Layer { return layers }
