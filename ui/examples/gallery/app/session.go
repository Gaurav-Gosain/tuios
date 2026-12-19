package app

import (
	"bytes"
	"context"
	"io"

	bt "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"

	uitea "tuios.dev/ui/tea"
)

// Option changes how NewProgram starts the gallery.
type Option func(*Model)

// WithPage starts the gallery on the page called name. An unknown name
// leaves the gallery on its first page.
func WithPage(name string) Option {
	return func(m *Model) {
		if i := PageIndex(name); i >= 0 {
			m.page = i
		}
	}
}

// WithTheme starts the gallery in the theme called name, and keeps it when
// the terminal reports its background. An unknown name changes nothing.
func WithTheme(name string) Option {
	return func(m *Model) {
		for i, t := range themes {
			if t.Name == name {
				m.Show(m.page, i, m.depth)
				return
			}
		}
	}
}

// NewProgram makes a Bubble Tea program that runs the gallery on in and
// out, a terminal of w by h cells that the program does not own, such as
// a WebSocket or a terminal in a web page. Send it a tea.WindowSizeMsg when
// the size changes. It ends when ctx ends or the user quits.
func NewProgram(ctx context.Context, in io.Reader, out io.Writer, w, h int, opts ...Option) *bt.Program {
	m := New(w, h)
	for _, o := range opts {
		o(m)
	}
	return bt.NewProgram(m,
		bt.WithContext(ctx),
		bt.WithInput(in),
		bt.WithOutput(onlcr{out}),
		bt.WithWindowSize(w, h),
		bt.WithEnvironment([]string{"TERM=xterm-256color", "COLORTERM=truecolor"}),
		bt.WithColorProfile(colorprofile.TrueColor),
		bt.WithImageProtocol(bt.ImageProtocolHalfBlocks),
		bt.WithoutSignalHandler(),
	)
}

type onlcr struct{ w io.Writer }

func (o onlcr) Write(p []byte) (int, error) {
	if bytes.IndexByte(p, '\n') < 0 {
		return o.w.Write(p)
	}
	b := make([]byte, 0, len(p)+32)
	for _, c := range p {
		if c == '\n' {
			b = append(b, '\r')
		}
		b = append(b, c)
	}
	if _, err := o.w.Write(b); err != nil {
		return 0, err
	}
	return len(p), nil
}

// TourFooter is the last row of the curl tour.
const TourFooter = "Open https://ui.tuios.dev to use it."

// TourPage is one page of the gallery as a still ANSI frame.
type TourPage struct {
	Name string
	// ANSI is the frame as lines of styled text, joined by CR LF, with no
	// cursor moves.
	ANSI []byte
}

// Tour draws every page at w by h cells in the theme called theme, at
// true colour, for a terminal that only prints, such as curl. The footer
// takes the place of the key hints, which do nothing there.
func Tour(w, h int, theme, footer string) []TourPage {
	m := New(w, h)
	m.footer = footer
	ti := ThemeIndex(theme)
	out := make([]TourPage, len(pages))
	for i, p := range pages {
		m.Show(i, ti, 0)
		f := m.Frame()
		f.Buf.TouchAll()
		for range 2 {
			f.Begin(ShotTime)
			m.Draw(f)
			f.End()
		}
		b := uitea.Encode(nil, f.Buf)
		out[i] = TourPage{Name: p.Name, ANSI: crlf(b)}
	}
	return out
}

func crlf(b []byte) []byte {
	out := make([]byte, 0, len(b)+len(b)/64)
	for _, c := range b {
		if c == '\n' {
			out = append(out, '\r')
		}
		out = append(out, c)
	}
	return out
}
