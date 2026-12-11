package x11fwd

import (
	"bufio"
	"encoding/hex"
	"errors"
	"io"

	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
)

// Offer is what the hub sends the far side on the offer stream: the
// authorization protocol and the fake cookie. One JSON line.
type Offer struct {
	Proto  string
	Cookie []byte
}

// Answer is the far side's reply on the offer stream. One JSON line.
type Answer struct {
	// Display is the DISPLAY value far programs get, such as "localhost:10.0".
	Display string `json:"display,omitempty"`
	// Error says why the far side refused, for the person to read.
	Error string `json:"error,omitempty"`
}

type offerWire struct {
	Proto  string `json:"proto"`
	Cookie string `json:"cookie"`
}

const maxLine = 1 << 10

// WriteOffer sends o as one line.
func WriteOffer(w io.Writer, o Offer) error {
	b, err := jsonx.Marshal(offerWire{Proto: o.Proto, Cookie: hex.EncodeToString(o.Cookie)})
	if err != nil {
		return err
	}
	_, err = w.Write(append(b, '\n'))
	return err
}

// ReadOffer reads one offer line.
func ReadOffer(br *bufio.Reader) (Offer, error) {
	line, err := readLine(br)
	if err != nil {
		return Offer{}, err
	}
	var w offerWire
	if err := jsonx.Unmarshal(line, &w); err != nil {
		return Offer{}, err
	}
	c, err := hex.DecodeString(w.Cookie)
	if err != nil || w.Proto != MagicCookie || len(c) != 16 {
		return Offer{}, errors.New("the X11 offer names no usable cookie")
	}
	return Offer{Proto: w.Proto, Cookie: c}, nil
}

// WriteAnswer sends a as one line.
func WriteAnswer(w io.Writer, a Answer) error {
	b, err := jsonx.Marshal(a)
	if err != nil {
		return err
	}
	_, err = w.Write(append(b, '\n'))
	return err
}

// ReadAnswer reads one answer line.
func ReadAnswer(br *bufio.Reader) (Answer, error) {
	line, err := readLine(br)
	if err != nil {
		return Answer{}, err
	}
	var a Answer
	if err := jsonx.Unmarshal(line, &a); err != nil {
		return Answer{}, err
	}
	if a.Display == "" && a.Error == "" {
		return Answer{}, errors.New("the X11 answer is empty")
	}
	return a, nil
}

func readLine(br *bufio.Reader) ([]byte, error) {
	var out []byte
	for {
		chunk, isPrefix, err := br.ReadLine()
		if err != nil {
			return nil, err
		}
		out = append(out, chunk...)
		if len(out) > maxLine {
			return nil, errors.New("the X11 offer line is too long")
		}
		if !isPrefix {
			return out, nil
		}
	}
}
