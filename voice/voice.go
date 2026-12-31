// Package voice transcribes 16 kHz mono PCM without audio device or UI dependencies.
package voice

import (
	"encoding/json"
	"errors"
	"strings"
)

// Stream handles one utterance. Call its methods serially, then close it.
type Stream interface {
	Push(pcm []float32) (Text, error)
	Finish() (Text, error)
	Close()
}

// Text is a snapshot. Open includes its leading space when needed.
type Text struct{ Settled, Open string }

func (t Text) String() string { return t.Settled + t.Open }

var ErrUnavailable = errors.New("Offline speech is unavailable. Type your message.") //nolint:staticcheck // the phone shows this sentence

type word struct {
	Text string
	Join bool
}

func join(prefix string, words []word) string {
	var b strings.Builder
	b.WriteString(prefix)
	for _, w := range words {
		if b.Len() > 0 && !w.Join && !strings.HasSuffix(b.String(), "\n") {
			b.WriteByte(' ')
		}
		b.WriteString(w.Text)
	}
	return b.String()
}

func (t *Text) apply(raw string) (Text, error) {
	var events []struct {
		Type              string
		Words, Open, Tail []word
	}
	if raw == "[]" {
		return *t, nil
	}
	if err := json.Unmarshal([]byte(raw), &events); err != nil {
		return *t, err
	}
	for _, e := range events {
		switch e.Type {
		case "commit":
			t.Settled = join(t.Settled, e.Words)
			t.Open = ""
		case "replace":
			t.Settled = join("", e.Words)
			t.Open = ""
		case "partial":
			t.Open = join(t.Settled, append(e.Open, e.Tail...))[len(t.Settled):]
		}
	}
	return *t, nil
}
