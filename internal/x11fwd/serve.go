package x11fwd

import (
	"bufio"
	"io"
	"net"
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
	// Reserve, when set, asks a long-lived process for a display number it
	// keeps bound across link drops. release ends the loan. On an error the
	// display takes the first free number for this offer only.
	Reserve func() (number int, listeners []net.Listener, release func(), err error)
}

func listenFor(cfg FarConfig, cookie []byte) (*Display, func(), error) {
	if cfg.Reserve != nil {
		if n, ls, release, err := cfg.Reserve(); err == nil {
			d, err := ListenOn(n, ls, cfg.AuthPath, cookie, cfg.Open)
			if err != nil {
				release()
				return nil, nil, err
			}
			return d, release, nil
		}
	}
	d, err := Listen(cfg.AuthPath, cookie, cfg.Open)
	return d, func() {}, err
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
	d, release, err := listenFor(cfg, o.Cookie)
	if err != nil {
		_ = WriteAnswer(offer, Answer{Error: "this machine could not open an X display: " + err.Error()})
		return
	}
	defer release()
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
