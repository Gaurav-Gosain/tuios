package session

import (
	"slices"

	"github.com/Gaurav-Gosain/tuios/internal/testknob"
)

// Feature names one thing a client and a daemon can do on the wire beyond
// what the protocol version promises. Each side lists the features it has in
// the handshake (HelloPayload.Features, WelcomePayload.Features), and a
// feature is on for a connection only when both listed it.
//
// gob leaves a field the peer does not know empty, so a peer from a build
// before a feature lists nothing for it, and the feature stays off. That is
// what makes a new feature safe for both pairings of mixed versions without a
// field of its own.
//
// Each feature is a constant in this file, with a doc line that says what it
// changes on the wire, and is in knownFeatures. The lint
// TestFeatureNamesAreDeclaredInFeaturesGo holds every Has call to them.
type Feature string

const (
	// FeatureRemoteHistory: the client reads history lines of a pane it does
	// not hold from the daemon by number, with MsgReadHistory. Listed only by
	// a build whose emulator numbers its history. See pty_history.go.
	FeatureRemoteHistory Feature = "remote-history"
	// FeatureHistoryCursor accepts an end position in a numbered history epoch.
	FeatureHistoryCursor Feature = "history-cursor"
	// FeaturePTYFrames: the daemon sends a pane the client is behind on as
	// frames of its screen (MsgPTYFrame) instead of bytes, and the client
	// reports that it is behind with MsgPTYLag. On only with
	// FeatureRemoteHistory, which brings back the lines a frame does not
	// carry. See pty_frames.go.
	FeaturePTYFrames Feature = "pty-frames"
	// FeaturePTYFrameAcks: the client reports each frame of a pane once it
	// draws it (MsgPTYFrameDrawn), and the daemon sends the next frame only
	// after that report. On only with FeaturePTYFrames. See pty_frames.go.
	FeaturePTYFrameAcks Feature = "pty-frame-acks"
	// FeatureGraphicsHold: the daemon follows each kitty graphics frame with a
	// mark (MsgPTYGraphicsMark), the client reports each mark once its
	// terminal took the frame (MsgPTYGraphicsTaken), and the daemon holds the
	// pane while every client that paces it has a frame its terminal has not
	// taken. See graphics_backpressure.go.
	FeatureGraphicsHold Feature = "graphics-hold"
	// FeatureClientAway: the daemon reads MsgClientAway and routes no
	// command to a client that is away. A relay such as the TRP server reads
	// it from the welcome. It needs nothing from the client, so a client may
	// leave it out of its hello. See client_away.go.
	FeatureClientAway Feature = "client-away"
	// FeaturePasteFrames: the client sends every host paste inside bracketed
	// paste markers, and the daemon takes the markers off when the pane has
	// bracketed paste off at the moment it writes. The daemon reads the
	// pane's mode from its own emulator, which is ahead of the client's copy,
	// so a paste that lands right as a shell prompt turns the mode on is not
	// typed into the shell. See pasteForPane.
	FeaturePasteFrames Feature = "paste-frames"
)

var knownFeatures = []Feature{FeatureRemoteHistory, FeatureHistoryCursor, FeaturePTYFrames, FeaturePTYFrameAcks, FeatureGraphicsHold, FeatureClientAway, FeaturePasteFrames}

func featureOn(f Feature) bool {
	switch f {
	case FeatureHistoryCursor:
		return numbersHistory() && testknob.String("history_cursor") != "off"
	case FeatureRemoteHistory:
		return numbersHistory() && testknob.String("remote_history") != "off"
	case FeaturePTYFrames:
		return numbersHistory() && testknob.String("pty_frames") != "off"
	case FeaturePTYFrameAcks:
		return featureOn(FeaturePTYFrames) && testknob.String("pty_frame_acks") != "off"
	case FeatureGraphicsHold:
		return testknob.String("graphics_hold") != "off"
	case FeatureClientAway:
		return testknob.String("client_away") != "off"
	case FeaturePasteFrames:
		return testknob.String("paste_frames") != "off"
	}
	return true
}

func featureNames() []string {
	var names []string
	for _, f := range knownFeatures {
		if featureOn(f) {
			names = append(names, string(f))
		}
	}
	return names
}

// FeatureSet is the features both sides of a connection listed.
type FeatureSet struct {
	on []Feature
}

func negotiateFeatures(peer []string) FeatureSet {
	var set FeatureSet
	for _, f := range knownFeatures {
		if featureOn(f) && slices.Contains(peer, string(f)) {
			set.on = append(set.on, f)
		}
	}
	return set
}

// Has reports whether both sides listed f.
func (s FeatureSet) Has(f Feature) bool { return slices.Contains(s.on, f) }

// HasFeature reports whether this client and the daemon both listed f in the
// handshake.
func (c *TUIClient) HasFeature(f Feature) bool { return c.features.Has(f) }
