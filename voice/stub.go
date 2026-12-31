//go:build !tinyasr || !cgo

package voice

const Available = false

func New(model, vad, language string) (Stream, error) { return nil, ErrUnavailable }
