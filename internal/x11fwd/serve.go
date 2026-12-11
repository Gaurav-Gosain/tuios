package x11fwd

import (
	"bufio"
	"io"
)

// FarConfig is what the far side needs to answer an offer.
type FarConfig struct {
	// AuthPath is where the Xauthority file goes. Its directory must be
	// private to the user.
	AuthPath string
	// Allowed returns nil when this machine lets the hub forward X11, or an
	// error the person reads.
	Allowed func() error
	// Open opens a stream to the hub for one X connection.
	Open func() (io.ReadWriteCloser, error)
	// Publish is called with the display once it listens, and with nil when
	// it closes.
	Publish func(*Display)
}

// ServeOffer answers one offer stream on the far side. It holds the display
// open while the stream lives and releases it when the stream ends, which is
// when the hub stops forwarding or the link drops.
func ServeOffer(offer io.ReadWriteCloser, cfg FarConfig) {
	defer func() { _ = offer.Close() }()
	br := bufio.NewReaderSize(offer, 256)
	o, err := ReadOffer(br)
	if err != nil {
		_ = WriteAnswer(offer, Answer{Error: "this machine could not read the X11 offer"})
		return
	}
	if cfg.Allowed != nil {
		if err := cfg.Allowed(); err != nil {
			_ = WriteAnswer(offer, Answer{Error: err.Error()})
			return
		}
	}
	d, err := Listen(cfg.AuthPath, o.Cookie, cfg.Open)
	if err != nil {
		_ = WriteAnswer(offer, Answer{Error: "this machine could not open an X display: " + err.Error()})
		return
	}
	defer d.Close()
	if cfg.Publish != nil {
		cfg.Publish(d)
		defer cfg.Publish(nil)
	}
	display, _ := d.Env()
	if err := WriteAnswer(offer, Answer{Display: display}); err != nil {
		return
	}
	_, _ = io.Copy(io.Discard, br)
}
