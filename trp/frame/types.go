package frame

import "strconv"

// Type is a frame type. It names the message in the body. Types below 0x80
// take one header byte, so every type the hot path sends is in that range.
//
// A reader skips a frame of a type it does not know, by its length. The
// numbers are part of the protocol: a number is never reused for another
// message.
type Type uint64

// Frame types of TRP version 1. The comment names the body.
const (
	// Connection and stream control.
	TypeStreamOpen Type = 0x01 // StreamOpen: first frame of every stream
	TypeError      Type = 0x02 // Error: the sender ends the stream or the connection
	TypePing       Type = 0x03 // Ping: heartbeat with load figures
	TypePong       Type = 0x04 // Pong: answer to a Ping
	TypePaths      Type = 0x05 // Paths: direct candidates of the sender

	// Session setup.
	TypeHello      Type = 0x08 // Hello: first frame from the client
	TypeWelcome    Type = 0x09 // Welcome: the server accepts the client
	TypeAuth       Type = 0x0a // Auth: SSH key proof or token
	TypeAuthResult Type = 0x0b // AuthResult: granted scopes or the refusal

	// Control.
	TypeVerb       Type = 0x10 // Verb: a JSON verb request
	TypeVerbResult Type = 0x11 // VerbResult: the reply to a Verb
	TypeEvent      Type = 0x12 // Event: a pushed event
	TypeAttach     Type = 0x13 // Attach: one message of the tuios attach protocol

	// Panes.
	TypePaneOutputHeader Type = 0x20 // PaneOutputHeader: pane and start offset of an output stream
	TypePaneOutput       Type = 0x21 // raw VT bytes, no protobuf wrapper
	TypePaneState        Type = 0x22 // PaneState: screen diff from an acknowledged base
	TypePaneStateAck     Type = 0x23 // PaneStateAck: the client holds this state
	TypeInput            Type = 0x24 // Input: keys, paste or mouse for a pane
	TypeInputAck         Type = 0x25 // InputAck: highest input seq written to the PTY
	TypePresence         Type = 0x26 // Presence: focus, pane and size

	// Graphics.
	TypeImageBegin Type = 0x30 // ImageBegin: hash, size and format of an image
	TypeImageChunk Type = 0x31 // ImageChunk: image bytes at an offset
	TypeImageRef   Type = 0x32 // ImageRef: place an image by hash
	TypeImageHave  Type = 0x33 // ImageHave: the client holds these hashes

	// Transfers.
	TypeTransferOffer  Type = 0x38 // TransferOffer: a file to send
	TypeTransferAccept Type = 0x39 // TransferAccept: accept from an offset
	TypeTransferChunk  Type = 0x3a // TransferChunk: file bytes at an offset
	TypeTransferEnd    Type = 0x3b // TransferEnd: checksum and status

	// Agents.
	TypeAgent Type = 0x40 // Agent: an agent message

	// Forwards.
	TypeForwardOpen Type = 0x48 // ForwardOpen: the loopback port of a forward
	TypeForwardData Type = 0x49 // ForwardData: bytes of a forwarded connection
)

var typeNames = map[Type]string{
	TypeStreamOpen: "StreamOpen", TypeError: "Error", TypePing: "Ping", TypePong: "Pong", TypePaths: "Paths",
	TypeHello: "Hello", TypeWelcome: "Welcome", TypeAuth: "Auth", TypeAuthResult: "AuthResult",
	TypeVerb: "Verb", TypeVerbResult: "VerbResult", TypeEvent: "Event", TypeAttach: "Attach",
	TypePaneOutputHeader: "PaneOutputHeader", TypePaneOutput: "PaneOutput", TypePaneState: "PaneState",
	TypePaneStateAck: "PaneStateAck", TypeInput: "Input", TypeInputAck: "InputAck", TypePresence: "Presence",
	TypeImageBegin: "ImageBegin", TypeImageChunk: "ImageChunk", TypeImageRef: "ImageRef", TypeImageHave: "ImageHave",
	TypeTransferOffer: "TransferOffer", TypeTransferAccept: "TransferAccept", TypeTransferChunk: "TransferChunk",
	TypeTransferEnd: "TransferEnd", TypeAgent: "Agent",
	TypeForwardOpen: "ForwardOpen", TypeForwardData: "ForwardData",
}

// Known reports whether t is a type of TRP version 1.
func (t Type) Known() bool {
	_, ok := typeNames[t]
	return ok
}

// String returns the message name of t, or the number in hex for an unknown
// type.
func (t Type) String() string {
	if s, ok := typeNames[t]; ok {
		return s
	}
	return "Type(0x" + strconv.FormatUint(uint64(t), 16) + ")"
}

// Family is the kind of a stream. The StreamOpen frame at the start of a
// stream names it, and the receiver routes the stream by it.
type Family uint32

// Stream families of TRP version 1.
const (
	FamilyControl    Family = 1  // verbs and replies, both ways
	FamilyEvents     Family = 2  // events, server to client
	FamilyPaneOutput Family = 3  // one pane's output, server to client
	FamilyInput      Family = 4  // one pane's input, client to server, acks back
	FamilyGraphics   Family = 5  // one image, server to client
	FamilyTransfer   Family = 6  // one file transfer, the bulk lane
	FamilyForward    Family = 7  // one forwarded TCP connection, the bulk lane
	FamilyAttach     Family = 8  // the attach of a full tuios client, both ways
	FamilyDaemon     Family = 9  // one connection to the daemon socket, both ways
	FamilyPaneState  Family = 10 // one pane's screen state, server to client
	FamilyLink       Family = 11 // one stream of a host link, both ways
	FamilyLinkBulk   Family = 12 // one stream of a host link, the bulk lane
)

var familyNames = map[Family]string{
	FamilyControl: "control", FamilyEvents: "events", FamilyPaneOutput: "pane-output",
	FamilyInput: "input", FamilyGraphics: "graphics", FamilyTransfer: "transfer", FamilyForward: "forward", FamilyAttach: "attach",
	FamilyDaemon: "daemon", FamilyPaneState: "pane-state", FamilyLink: "link", FamilyLinkBulk: "link-bulk",
}

// Known reports whether f is a family of TRP version 1. A receiver refuses a
// stream of an unknown family.
func (f Family) Known() bool {
	_, ok := familyNames[f]
	return ok
}

// Bulk reports whether streams of family f go in the paced bulk lane.
func (f Family) Bulk() bool {
	return f == FamilyGraphics || f == FamilyTransfer || f == FamilyForward || f == FamilyLinkBulk
}

// String returns the name of f.
func (f Family) String() string {
	if s, ok := familyNames[f]; ok {
		return s
	}
	return "Family(" + strconv.FormatUint(uint64(f), 10) + ")"
}
