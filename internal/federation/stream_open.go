package federation

import (
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
)

// StreamOpen is what the hub says about a connection when it opens the stream
// for it, carried in the open frame's payload. An empty payload decodes to the
// zero value, so a hub that sends nothing and a proxy that reads nothing still
// link.
//
// The payload is written by the hub's mux and never by the client whose bytes
// the stream then carries: those go in data frames. So a field here is the
// hub's own statement, which a client on the hub cannot forge by what it
// sends.
type StreamOpen struct {
	Command bool `json:"-"`
	// Human says the hub checked the process that asked for this connection
	// and found it is not inside one of the hub's own panes, so an attach made
	// through it may be issued the nonce that verifies a reply from human. It
	// is false for everything else: a caller in a pane, a connection the hub
	// daemon opens for itself, and every stream from a hub that predates it.
	Human bool `json:"human,omitempty"`
	// From is the name the hub gives for itself. The machine the stream
	// arrives at resolves its link policy for the hub from it, unless the
	// proxy there was pinned to a name with --as, which wins. It is the
	// hub's claim and nothing more: a hub whose ssh key runs any command can
	// claim any name, which is why only a pinned name is a boundary. Empty
	// from a hub that predates it.
	From string `json:"from,omitempty"`
	// Pane is the window id of the pane of the hub that asked for this
	// connection, and PaneAgent says that an agent runs in it. The hub finds
	// the pane from the process that asked, never from what that process
	// says. Empty for a caller outside every pane, for one the hub places
	// only by its environment, and from a hub that predates it. It is worth
	// what From is worth: only on a pinned link can the far side rely on the
	// machine that states it.
	Pane      string `json:"pane,omitempty"`
	PaneAgent bool   `json:"pane_agent,omitempty"`
	// Key is a secret that the hub keeps for this one host and states with a
	// pane. The far side keeps a digest of it when the person there lets the
	// agents of this machine lead agents, so another machine that claims From
	// does not get what the person allowed. Empty from a hub that predates it.
	Key string `json:"key,omitempty"`
	// Bulk marks a stream that carries file bytes: it writes small frames,
	// waits behind every other stream for the pipe, and keeps to a window the
	// reader grants in credit frames. Only a hub that speaks credit frames
	// sets it. See bulk.go.
	Bulk bool `json:"bulk,omitempty"`
	// Window marks an ordinary stream that keeps to a window the same way a
	// bulk stream does, without the bulk stream's place behind every other
	// stream. It is what keeps a pane that writes faster than this side reads
	// from filling the link's shared read loop. A proxy that predates it
	// ignores it and answers with no credit, and the stream then runs
	// without a window as before.
	Window bool `json:"window,omitempty"`
	// HalfClose marks a stream that carries a TCP connection (port-connect).
	// Its ends pass on a half-close with frameEOF instead of closing the whole
	// stream, so a client that shuts its write side still gets the answer.
	// A proxy that predates it ignores it and sends no frameHalfOK, and the
	// opener then closes the whole stream instead of half of it.
	HalfClose bool `json:"half_close,omitempty"`
	// X11Offer marks the stream the hub opens once per link to offer X11
	// forwarding. It carries the offer and the answer (see internal/x11fwd)
	// and stays open while forwarding is on. A proxy that does not say it
	// forwards X11 in its preamble is never sent one.
	X11Offer bool `json:"x11_offer,omitempty"`
	// X11 marks a stream the far side opens toward the hub for one X client
	// connection. It is the only stream the far side may open, and the hub
	// takes it only after its offer was answered.
	X11 bool `json:"x11,omitempty"`
	// Attach asks for a stream that speaks the attach protocol of a client.
	// A TRP link that may attach opens one on the TRP attach path, so images
	// go by hash and keys are predicted. Every other link opens an ordinary
	// stream to the daemon, which speaks the same protocol.
	Attach bool `json:"-"`
}

const maxStreamOpenPayload = 1024

func (o StreamOpen) encode() []byte {
	if o == (StreamOpen{}) {
		return nil
	}
	b, err := jsonx.Marshal(o)
	if err != nil {
		return nil
	}
	return b
}

func decodeStreamOpen(payload []byte) StreamOpen {
	var o StreamOpen
	if len(payload) == 0 || len(payload) > maxStreamOpenPayload {
		return o
	}
	if err := jsonx.Unmarshal(payload, &o); err != nil {
		return StreamOpen{}
	}
	return o
}
