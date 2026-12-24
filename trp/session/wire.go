package session

import (
	"encoding/binary"
	"errors"
	"unicode/utf8"

	"tuios.dev/trp/frame"
)

// ErrMalformed reports a message body that is not valid protobuf wire format
// for its message, or breaks a limit.
var ErrMalformed = errors.New("trp: malformed message")

const (
	wireVarint = 0
	wireI64    = 1
	wireBytes  = 2
	wireI32    = 5
)

func appendTag(b []byte, field, wt int) []byte {
	return binary.AppendUvarint(b, uint64(field)<<3|uint64(wt))
}

func appendVarintField(b []byte, field int, v uint64) []byte {
	if v == 0 {
		return b
	}
	return binary.AppendUvarint(appendTag(b, field, wireVarint), v)
}

func appendBoolField(b []byte, field int, v bool) []byte {
	if !v {
		return b
	}
	return appendVarintField(b, field, 1)
}

func appendBytesField(b []byte, field int, v []byte) []byte {
	if len(v) == 0 {
		return b
	}
	b = binary.AppendUvarint(appendTag(b, field, wireBytes), uint64(len(v)))
	return append(b, v...)
}

func appendStringField(b []byte, field int, v string) []byte {
	if v == "" {
		return b
	}
	b = binary.AppendUvarint(appendTag(b, field, wireBytes), uint64(len(v)))
	return append(b, v...)
}

type field struct {
	num int
	wt  int
	u   uint64
	b   []byte
}

func walk(b []byte, fn func(f field) error) error {
	for len(b) > 0 {
		tag, n := binary.Uvarint(b)
		if n <= 0 || tag>>3 == 0 || tag>>3 > 1<<29 {
			return ErrMalformed
		}
		b = b[n:]
		f := field{num: int(tag >> 3), wt: int(tag & 7)}
		switch f.wt {
		case wireVarint:
			v, n := binary.Uvarint(b)
			if n <= 0 {
				return ErrMalformed
			}
			f.u, b = v, b[n:]
		case wireI64:
			if len(b) < 8 {
				return ErrMalformed
			}
			f.u, b = binary.LittleEndian.Uint64(b), b[8:]
		case wireI32:
			if len(b) < 4 {
				return ErrMalformed
			}
			f.u, b = uint64(binary.LittleEndian.Uint32(b)), b[4:]
		case wireBytes:
			l, n := binary.Uvarint(b)
			if n <= 0 || l > uint64(len(b)-n) {
				return ErrMalformed
			}
			f.b, b = b[n:n+int(l)], b[n+int(l):]
		default:
			return ErrMalformed
		}
		if err := fn(f); err != nil {
			return err
		}
	}
	return nil
}

func (f field) bytes(limit int) ([]byte, error) {
	if f.wt != wireBytes || len(f.b) > limit {
		return nil, ErrMalformed
	}
	return append([]byte(nil), f.b...), nil
}

func (f field) str(limit int) (string, error) {
	if f.wt != wireBytes || len(f.b) > limit || !utf8.Valid(f.b) {
		return "", ErrMalformed
	}
	return string(f.b), nil
}

func (f field) varint() (uint64, error) {
	if f.wt != wireVarint {
		return 0, ErrMalformed
	}
	return f.u, nil
}

const (
	maxPaneID     = 64
	maxToken      = 256
	maxSig        = 16 << 10
	maxText       = 1024
	maxPaneSeqs   = 4096
	maxVerbName   = 64
	maxVerbParams = 1 << 20
	maxInput      = 64 << 10
	maxScopes     = 64
	maxScope      = 64
	nodeLen       = 32
	maxRelays     = 3
	maxRelayURL   = 512
	ticketLen     = 137
	maxHash       = 64
	maxHashes     = 4096
)

func (f field) exact(n int) ([]byte, error) {
	if f.wt != wireBytes || (len(f.b) != 0 && len(f.b) != n) {
		return nil, ErrMalformed
	}
	return f.bytes(n)
}

// StreamOpen is the first frame of every stream. It names the stream's family
// and, for a pane or a transfer, its target.
type StreamOpen struct {
	Family   uint32
	Pane     string
	Transfer uint64
	// Link is what the hub says about a link stream, as JSON. At most
	// MaxLinkOpen bytes.
	Link []byte
}

// MaxLinkOpen is the longest StreamOpen.Link.
const MaxLinkOpen = 192

// Append encodes m.
func (m *StreamOpen) Append(b []byte) []byte {
	b = appendVarintField(b, 1, uint64(m.Family))
	b = appendStringField(b, 2, m.Pane)
	b = appendVarintField(b, 3, m.Transfer)
	return appendBytesField(b, 4, m.Link)
}

// Decode reads m from a frame body.
func (m *StreamOpen) Decode(b []byte) error {
	*m = StreamOpen{}
	return walk(b, func(f field) (err error) {
		switch f.num {
		case 1:
			var v uint64
			v, err = f.varint()
			if v > 1<<32-1 {
				return ErrMalformed
			}
			m.Family = uint32(v)
		case 2:
			m.Pane, err = f.str(maxPaneID)
		case 3:
			m.Transfer, err = f.varint()
		case 4:
			m.Link, err = f.bytes(MaxLinkOpen)
		}
		return err
	})
}

// PaneSeq is the output offset a client holds for one pane.
type PaneSeq struct {
	Pane string
	Seq  uint64
}

// Hello is the client's first frame on the control stream.
type Hello struct {
	Version     uint64
	Caps        uint64
	ResumeToken []byte
	Panes       []PaneSeq
	Build       string
	// RelayKey is the client's node id on a relay (caps bit 1): empty, or
	// 32 bytes.
	RelayKey []byte
}

// Append encodes m.
func (m *Hello) Append(b []byte) []byte {
	b = appendVarintField(b, 1, m.Version)
	b = appendVarintField(b, 2, m.Caps)
	b = appendBytesField(b, 3, m.ResumeToken)
	for _, p := range m.Panes {
		var sub []byte
		sub = appendStringField(sub, 1, p.Pane)
		sub = appendVarintField(sub, 2, p.Seq)
		b = binary.AppendUvarint(appendTag(b, 4, wireBytes), uint64(len(sub)))
		b = append(b, sub...)
	}
	b = appendStringField(b, 5, m.Build)
	return appendBytesField(b, 6, m.RelayKey)
}

// Decode reads m from a frame body.
func (m *Hello) Decode(b []byte) error {
	*m = Hello{}
	return walk(b, func(f field) (err error) {
		switch f.num {
		case 1:
			m.Version, err = f.varint()
		case 2:
			m.Caps, err = f.varint()
		case 3:
			m.ResumeToken, err = f.bytes(maxToken)
		case 4:
			if f.wt != wireBytes || len(m.Panes) >= maxPaneSeqs {
				return ErrMalformed
			}
			var p PaneSeq
			err = walk(f.b, func(g field) (err error) {
				switch g.num {
				case 1:
					p.Pane, err = g.str(maxPaneID)
				case 2:
					p.Seq, err = g.varint()
				}
				return err
			})
			m.Panes = append(m.Panes, p)
		case 5:
			m.Build, err = f.str(maxText)
		case 6:
			m.RelayKey, err = f.exact(nodeLen)
		}
		return err
	})
}

// Auth proves the client's SSH key: Sig is an sshsig blob over the TLS
// exporter value of this connection. Or it gives an agent token: Token. A
// client sets one of the two.
type Auth struct {
	Sig   []byte
	Token []byte
}

// Append encodes m.
func (m *Auth) Append(b []byte) []byte {
	b = appendBytesField(b, 1, m.Sig)
	return appendBytesField(b, 2, m.Token)
}

// Decode reads m from a frame body.
func (m *Auth) Decode(b []byte) error {
	*m = Auth{}
	return walk(b, func(f field) (err error) {
		switch f.num {
		case 1:
			m.Sig, err = f.bytes(maxSig)
		case 2:
			m.Token, err = f.bytes(maxToken)
		}
		return err
	})
}

// AuthResult refuses one Auth. A client may then try another key.
type AuthResult struct {
	OK      bool
	Message string
}

// Append encodes m.
func (m *AuthResult) Append(b []byte) []byte {
	b = appendBoolField(b, 1, m.OK)
	return appendStringField(b, 2, m.Message)
}

// Decode reads m from a frame body.
func (m *AuthResult) Decode(b []byte) error {
	*m = AuthResult{}
	return walk(b, func(f field) (err error) {
		switch f.num {
		case 1:
			var v uint64
			v, err = f.varint()
			m.OK = v != 0
		case 2:
			m.Message, err = f.str(maxText)
		}
		return err
	})
}

// Welcome accepts the client. It carries a fresh resume token bound to the
// key or the agent token the client proved.
type Welcome struct {
	SessionID   []byte
	ResumeToken []byte
	Caps        uint64
	Resumed     bool
	Principal   string
	// Scopes are the scopes of an agent token. Empty for an SSH key.
	Scopes []string
	// Node is the server's node id: empty, or the 32-byte public key behind
	// its pin.
	Node []byte
	// Relays are the relay URLs the server homes on, at most 3.
	Relays []string
	// RelayTicket lets Hello.RelayKey send to the server through its relays:
	// empty, or 137 bytes.
	RelayTicket []byte
}

// Append encodes m.
func (m *Welcome) Append(b []byte) []byte {
	b = appendBytesField(b, 1, m.SessionID)
	b = appendBytesField(b, 2, m.ResumeToken)
	b = appendVarintField(b, 3, m.Caps)
	b = appendBoolField(b, 4, m.Resumed)
	b = appendStringField(b, 5, m.Principal)
	for _, s := range m.Scopes {
		b = appendTag(b, 6, wireBytes)
		b = binary.AppendUvarint(b, uint64(len(s)))
		b = append(b, s...)
	}
	b = appendBytesField(b, 7, m.Node)
	for _, r := range m.Relays {
		b = binary.AppendUvarint(appendTag(b, 8, wireBytes), uint64(len(r)))
		b = append(b, r...)
	}
	return appendBytesField(b, 9, m.RelayTicket)
}

// Decode reads m from a frame body.
func (m *Welcome) Decode(b []byte) error {
	*m = Welcome{}
	return walk(b, func(f field) (err error) {
		switch f.num {
		case 1:
			m.SessionID, err = f.bytes(maxToken)
		case 2:
			m.ResumeToken, err = f.bytes(maxToken)
		case 3:
			m.Caps, err = f.varint()
		case 4:
			var v uint64
			v, err = f.varint()
			m.Resumed = v != 0
		case 5:
			m.Principal, err = f.str(maxText)
		case 6:
			if len(m.Scopes) >= maxScopes {
				return ErrMalformed
			}
			var s string
			if s, err = f.str(maxScope); err == nil {
				m.Scopes = append(m.Scopes, s)
			}
		case 7:
			m.Node, err = f.exact(nodeLen)
		case 8:
			if len(m.Relays) >= maxRelays {
				return ErrMalformed
			}
			var r string
			r, err = f.str(maxRelayURL)
			m.Relays = append(m.Relays, r)
		case 9:
			m.RelayTicket, err = f.exact(ticketLen)
		}
		return err
	})
}

// ErrorMsg ends a stream or the connection with a code and a reason.
type ErrorMsg struct {
	Code    uint64
	Message string
}

// Append encodes m.
func (m *ErrorMsg) Append(b []byte) []byte {
	b = appendVarintField(b, 1, m.Code)
	return appendStringField(b, 2, m.Message)
}

// Decode reads m from a frame body.
func (m *ErrorMsg) Decode(b []byte) error {
	*m = ErrorMsg{}
	return walk(b, func(f field) (err error) {
		switch f.num {
		case 1:
			m.Code, err = f.varint()
		case 2:
			m.Message, err = f.str(maxText)
		}
		return err
	})
}

// Verb is one JSON verb request. Params is the JSON object of the verb.
type Verb struct {
	ID     uint64
	Name   string
	Params []byte
}

// Append encodes m.
func (m *Verb) Append(b []byte) []byte {
	b = appendVarintField(b, 1, m.ID)
	b = appendStringField(b, 2, m.Name)
	return appendBytesField(b, 3, m.Params)
}

// Decode reads m from a frame body.
func (m *Verb) Decode(b []byte) error {
	*m = Verb{}
	return walk(b, func(f field) (err error) {
		switch f.num {
		case 1:
			m.ID, err = f.varint()
		case 2:
			m.Name, err = f.str(maxVerbName)
		case 3:
			m.Params, err = f.bytes(maxVerbParams)
		}
		return err
	})
}

// VerbResult answers a Verb with the same ID.
type VerbResult struct {
	ID     uint64
	Result []byte
	Error  string
}

// Append encodes m.
func (m *VerbResult) Append(b []byte) []byte {
	b = appendVarintField(b, 1, m.ID)
	b = appendBytesField(b, 2, m.Result)
	return appendStringField(b, 3, m.Error)
}

// Decode reads m from a frame body.
func (m *VerbResult) Decode(b []byte) error {
	*m = VerbResult{}
	return walk(b, func(f field) (err error) {
		switch f.num {
		case 1:
			m.ID, err = f.varint()
		case 2:
			m.Result, err = f.bytes(maxVerbParams)
		case 3:
			m.Error, err = f.str(maxText)
		}
		return err
	})
}

// Ping is a heartbeat. The peer answers with a Pong that echoes Seq and Time.
type Ping struct {
	Seq  uint64
	Time uint64
}

// Append encodes m.
func (m *Ping) Append(b []byte) []byte {
	b = appendVarintField(b, 1, m.Seq)
	return appendVarintField(b, 2, m.Time)
}

// Decode reads m from a frame body.
func (m *Ping) Decode(b []byte) error {
	*m = Ping{}
	return walk(b, func(f field) (err error) {
		switch f.num {
		case 1:
			m.Seq, err = f.varint()
		case 2:
			m.Time, err = f.varint()
		}
		return err
	})
}

// PaneOutputHeader is the first frame after StreamOpen on a pane output
// stream. Seq is the pane offset of the first byte that follows. Gap is true
// when the server no longer holds the bytes the client asked for, so the
// stream starts later than asked. Replay, when set, draws the screen at Seq
// on a reset terminal, and the client hands it on before the output.
type PaneOutputHeader struct {
	Pane   string
	Seq    uint64
	Gap    bool
	Replay []byte
}

// Append encodes m.
func (m *PaneOutputHeader) Append(b []byte) []byte {
	b = appendStringField(b, 1, m.Pane)
	b = appendVarintField(b, 2, m.Seq)
	b = appendBoolField(b, 3, m.Gap)
	return appendBytesField(b, 4, m.Replay)
}

// Decode reads m from a frame body.
func (m *PaneOutputHeader) Decode(b []byte) error {
	*m = PaneOutputHeader{}
	return walk(b, func(f field) (err error) {
		switch f.num {
		case 1:
			m.Pane, err = f.str(maxPaneID)
		case 2:
			m.Seq, err = f.varint()
		case 3:
			var v uint64
			v, err = f.varint()
			m.Gap = v != 0
		case 4:
			m.Replay, err = f.bytes(frame.MaxSize)
		}
		return err
	})
}

// Input carries bytes for a pane. Seq counts inputs from 1 per pane and
// session, so the server can drop one it already wrote.
type Input struct {
	Seq  uint64
	Data []byte
}

// Append encodes m.
func (m *Input) Append(b []byte) []byte {
	b = appendVarintField(b, 1, m.Seq)
	return appendBytesField(b, 2, m.Data)
}

// Decode reads m from a frame body.
func (m *Input) Decode(b []byte) error {
	*m = Input{}
	return walk(b, func(f field) (err error) {
		switch f.num {
		case 1:
			m.Seq, err = f.varint()
		case 2:
			m.Data, err = f.bytes(maxInput)
		}
		return err
	})
}

// InputAck is the highest input seq the server wrote to the pane.
type InputAck struct {
	Seq uint64
}

// Append encodes m.
func (m *InputAck) Append(b []byte) []byte { return appendVarintField(b, 1, m.Seq) }

// Decode reads m from a frame body.
func (m *InputAck) Decode(b []byte) error {
	*m = InputAck{}
	return walk(b, func(f field) (err error) {
		if f.num == 1 {
			m.Seq, err = f.varint()
		}
		return err
	})
}

// ImageBegin starts an image on a graphics stream. ImageChunk frames with the
// bytes follow. Hash is the SHA-256 of the whole image bytes. Size is the
// number of bytes the chunks carry. With Encoding set, the chunks carry the
// image in that encoding, and RawSize is the length of the decoded image.
type ImageBegin struct {
	Image    uint64
	Hash     []byte
	Size     uint64
	Format   string
	Width    uint32
	Height   uint32
	Preview  bool
	Encoding string
	RawSize  uint64
}

// Append encodes m.
func (m *ImageBegin) Append(b []byte) []byte {
	b = appendVarintField(b, 1, m.Image)
	b = appendBytesField(b, 2, m.Hash)
	b = appendVarintField(b, 3, m.Size)
	b = appendStringField(b, 4, m.Format)
	b = appendVarintField(b, 5, uint64(m.Width))
	b = appendVarintField(b, 6, uint64(m.Height))
	b = appendBoolField(b, 7, m.Preview)
	b = appendStringField(b, 8, m.Encoding)
	return appendVarintField(b, 9, m.RawSize)
}

// Decode reads m from a frame body.
func (m *ImageBegin) Decode(b []byte) error {
	*m = ImageBegin{}
	return walk(b, func(f field) (err error) {
		var v uint64
		switch f.num {
		case 1:
			m.Image, err = f.varint()
		case 2:
			m.Hash, err = f.bytes(maxHash)
		case 3:
			m.Size, err = f.varint()
		case 4:
			m.Format, err = f.str(maxText)
		case 5:
			v, err = f.varint()
			m.Width = uint32(v)
		case 6:
			v, err = f.varint()
			m.Height = uint32(v)
		case 7:
			v, err = f.varint()
			m.Preview = v != 0
		case 8:
			m.Encoding, err = f.str(maxText)
		case 9:
			m.RawSize, err = f.varint()
		}
		return err
	})
}

// ImageChunk carries image bytes at an offset.
type ImageChunk struct {
	Image  uint64
	Offset uint64
	Data   []byte
}

// Append encodes m.
func (m *ImageChunk) Append(b []byte) []byte {
	b = appendVarintField(b, 1, m.Image)
	b = appendVarintField(b, 2, m.Offset)
	return appendBytesField(b, 3, m.Data)
}

// Decode reads m from a frame body.
func (m *ImageChunk) Decode(b []byte) error {
	*m = ImageChunk{}
	return walk(b, func(f field) (err error) {
		switch f.num {
		case 1:
			m.Image, err = f.varint()
		case 2:
			m.Offset, err = f.varint()
		case 3:
			m.Data, err = f.bytes(frame.MaxSize)
		}
		return err
	})
}

// ImageRef places an image by hash in pane output. Seq is the output offset
// where it goes. Keys is the control data of the kitty graphics transmission
// it replaces, without the payload and the m key.
type ImageRef struct {
	Pane        string
	Hash        []byte
	Seq         uint64
	ImageID     uint32
	PlacementID uint32
	Cols        uint32
	Rows        uint32
	Keys        string
	mark        bool
}

// Append encodes m.
func (m *ImageRef) Append(b []byte) []byte {
	b = appendStringField(b, 1, m.Pane)
	b = appendBytesField(b, 2, m.Hash)
	b = appendVarintField(b, 3, m.Seq)
	b = appendVarintField(b, 4, uint64(m.ImageID))
	b = appendVarintField(b, 5, uint64(m.PlacementID))
	b = appendVarintField(b, 6, uint64(m.Cols))
	b = appendVarintField(b, 7, uint64(m.Rows))
	return appendStringField(b, 8, m.Keys)
}

// Decode reads m from a frame body.
func (m *ImageRef) Decode(b []byte) error {
	*m = ImageRef{}
	return walk(b, func(f field) (err error) {
		var v uint64
		switch f.num {
		case 1:
			m.Pane, err = f.str(maxPaneID)
		case 2:
			m.Hash, err = f.bytes(maxHash)
		case 3:
			m.Seq, err = f.varint()
		case 4:
			v, err = f.varint()
			m.ImageID = uint32(v)
		case 5:
			v, err = f.varint()
			m.PlacementID = uint32(v)
		case 6:
			v, err = f.varint()
			m.Cols = uint32(v)
		case 7:
			v, err = f.varint()
			m.Rows = uint32(v)
		case 8:
			m.Keys, err = f.str(maxText)
		}
		return err
	})
}

// ImageHave lists image hashes the client holds.
type ImageHave struct {
	Hashes [][]byte
}

// Append encodes m.
func (m *ImageHave) Append(b []byte) []byte {
	for _, h := range m.Hashes {
		b = binary.AppendUvarint(appendTag(b, 1, wireBytes), uint64(len(h)))
		b = append(b, h...)
	}
	return b
}

// Decode reads m from a frame body.
func (m *ImageHave) Decode(b []byte) error {
	*m = ImageHave{}
	return walk(b, func(f field) error {
		if f.num != 1 {
			return nil
		}
		if len(m.Hashes) >= maxHashes {
			return ErrMalformed
		}
		h, err := f.bytes(maxHash)
		m.Hashes = append(m.Hashes, h)
		return err
	})
}

// ForwardOpen names the loopback port of a forward stream.
type ForwardOpen struct {
	Port uint32
}

// Append encodes m.
func (m *ForwardOpen) Append(b []byte) []byte {
	return appendVarintField(b, 1, uint64(m.Port))
}

// Decode reads m from a frame body.
func (m *ForwardOpen) Decode(b []byte) error {
	*m = ForwardOpen{}
	return walk(b, func(f field) error {
		if f.num != 1 {
			return nil
		}
		v, err := f.varint()
		if v > 65535 {
			return ErrMalformed
		}
		m.Port = uint32(v)
		return err
	})
}

// ForwardData carries bytes of a forwarded connection.
type ForwardData struct {
	Data []byte
}

// Append encodes m.
func (m *ForwardData) Append(b []byte) []byte {
	return appendBytesField(b, 1, m.Data)
}

// Decode reads m from a frame body.
func (m *ForwardData) Decode(b []byte) error {
	*m = ForwardData{}
	return walk(b, func(f field) (err error) {
		if f.num == 1 {
			m.Data, err = f.bytes(frame.MaxSize)
		}
		return err
	})
}
