package x11fwd

import (
	"bufio"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"path/filepath"
)

// MagicCookie is the one authorization protocol this package forwards.
const MagicCookie = "MIT-MAGIC-COOKIE-1"

const (
	familyInternet  = 0
	familyInternet6 = 6
	familyLocal     = 256
	familyWild      = 65535
)

// AuthEntry is one record of an Xauthority file.
type AuthEntry struct {
	Family  uint16
	Address string
	Number  string
	Name    string
	Data    []byte
}

const maxAuthField = 1 << 12

// ReadAuthority parses an Xauthority file.
func ReadAuthority(r io.Reader) ([]AuthEntry, error) {
	br := bufio.NewReader(r)
	var out []AuthEntry
	for {
		var fam uint16
		if err := binary.Read(br, binary.BigEndian, &fam); err != nil {
			if errors.Is(err, io.EOF) {
				return out, nil
			}
			return out, err
		}
		e := AuthEntry{Family: fam}
		fields := make([][]byte, 4)
		for i := range fields {
			var n uint16
			if err := binary.Read(br, binary.BigEndian, &n); err != nil {
				return out, io.ErrUnexpectedEOF
			}
			if n > maxAuthField {
				return out, errors.New("an Xauthority field is too long")
			}
			b := make([]byte, n)
			if _, err := io.ReadFull(br, b); err != nil {
				return out, io.ErrUnexpectedEOF
			}
			fields[i] = b
		}
		e.Address, e.Number, e.Name, e.Data = string(fields[0]), string(fields[1]), string(fields[2]), fields[3]
		out = append(out, e)
	}
}

// WriteAuthority writes entries in the Xauthority format.
func WriteAuthority(w io.Writer, entries []AuthEntry) error {
	bw := bufio.NewWriter(w)
	for _, e := range entries {
		_ = binary.Write(bw, binary.BigEndian, e.Family)
		for _, f := range [][]byte{[]byte(e.Address), []byte(e.Number), []byte(e.Name), e.Data} {
			_ = binary.Write(bw, binary.BigEndian, uint16(len(f)))
			_, _ = bw.Write(f)
		}
	}
	return bw.Flush()
}

// AuthorityPath is the Xauthority file Xlib reads: $XAUTHORITY, else
// ~/.Xauthority.
func AuthorityPath() string {
	if p := os.Getenv("XAUTHORITY"); p != "" {
		return p
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".Xauthority")
}

func findCookie(entries []AuthEntry, t Target, hostname string) ([]byte, bool) {
	var wild, any []byte
	for _, e := range entries {
		if e.Name != MagicCookie || e.Number != t.Number {
			continue
		}
		switch {
		case e.Family == familyLocal && e.Address == hostname:
			return e.Data, true
		case e.Family == familyWild:
			wild = e.Data
		case any == nil:
			any = e.Data
		}
	}
	if wild != nil {
		return wild, true
	}
	return any, any != nil
}
