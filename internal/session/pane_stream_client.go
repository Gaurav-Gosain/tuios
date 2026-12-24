package session

import "github.com/Gaurav-Gosain/tuios/internal/daemonclient"

// Frame types of a pane stream. See daemonclient.
const (
	PaneFrameSnapshot = daemonclient.PaneFrameSnapshot
	PaneFrameOutput   = daemonclient.PaneFrameOutput
	PaneFrameResize   = daemonclient.PaneFrameResize
	PaneFrameError    = daemonclient.PaneFrameError
	PaneFrameEnd      = daemonclient.PaneFrameEnd
	PaneFrameInput    = daemonclient.PaneFrameInput
	PaneFrameLease    = daemonclient.PaneFrameLease
	PaneFrameViewer   = daemonclient.PaneFrameViewer
	PaneFrameShown    = daemonclient.PaneFrameShown
	PaneFrameHistory  = daemonclient.PaneFrameHistory
	PaneFrameGraphics = daemonclient.PaneFrameGraphics
	PaneFrameInputAt  = daemonclient.PaneFrameInputAt
	PaneFrameActivity = daemonclient.PaneFrameActivity
)

// The values of an F frame.
const (
	PaneHidden  = daemonclient.PaneHidden
	PaneVisible = daemonclient.PaneVisible
	PaneFocused = daemonclient.PaneFocused
)

// PaneStreamMaxInput is the most input one frame may carry.
const PaneStreamMaxInput = daemonclient.PaneStreamMaxInput

// PaneStreamReply is the stream-pane verb's reply line.
type PaneStreamReply = daemonclient.PaneStreamReply

// PaneStream is one open stream-pane connection.
type PaneStream = daemonclient.PaneStream

// PaneFrameSeq reads the seq that S, O and R frames start with.
func PaneFrameSeq(payload []byte) (uint64, bool) { return daemonclient.PaneFrameSeq(payload) }
