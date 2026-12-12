// Package look shows a file as what it is: a picture, a document, a page
// of text, its bytes. Open makes a Look of a path. Its Bar picks the view and
// says what the file is, and its Body shows the view. Panel shows a Look in
// a card beside the panes, as quick look.
package look

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
	"github.com/Gaurav-Gosain/tuios/internal/guios/preview"
)

var editMax int64 = 16 << 20

// Options are what a Look needs of the app.
type Options struct {
	// Mono is the font of text and code. Empty is the system's monospaced
	// font.
	Mono string
	// OnOpen opens a file that a document links to.
	OnOpen func(path string)
}

type viewKind int

const (
	viewOwn viewKind = iota
	viewText
	viewHex
	viewDetails
)

// Look is one file as it shows. Make it with Open and let it go with Close.
type Look struct {
	// Path is the file's path, Name its base name.
	Path, Name string

	o      Options
	ctx    context.Context
	cancel context.CancelFunc
	since  time.Time

	detected *ui.Signal[bool]
	kind     preview.Kind
	size     int64
	mod      time.Time
	mode     os.FileMode
	err      *ui.Signal[string]
	view     *ui.Signal[int]
	waited   *ui.Signal[bool]

	img  *imageView
	text *textView
	big  *bigView
	hex  *hexView
	md   *mdView
	pd   *pdfView
	fm   *filmView
}

// Open starts to read the file at path and returns its Look. Call it in a
// view or a handler of the window that shows it.
func Open(path string, o Options) *Look { return openIn(ui.Current(), path, o) }

func openIn(c *ui.Context, path string, o Options) *Look {
	ctx, cancel := context.WithCancel(context.Background())
	l := &Look{
		Path: path, Name: filepath.Base(path), o: o, ctx: ctx, cancel: cancel, since: time.Now(),
		detected: ui.NewSignal(false), err: ui.NewSignal(""), view: ui.NewSignal(0), waited: ui.NewSignal(false),
	}
	c.After(150*time.Millisecond, func() { l.waited.Set(true) })
	go func() {
		fi, err := os.Stat(path)
		var head []byte
		if err == nil && !fi.IsDir() {
			head = readHead(path, 8192)
		}
		c.Post(func() {
			if ctx.Err() != nil {
				return
			}
			if err != nil {
				l.err.Set("The file is gone")
				l.detected.Set(true)
				return
			}
			l.size, l.mod, l.mode = fi.Size(), fi.ModTime(), fi.Mode()
			l.kind = preview.Detect(l.Name, head)
			l.start()
			l.detected.Set(true)
		})
	}()
	return l
}

// Close stops what the Look reads and lets its files go.
func (l *Look) Close() {
	if l == nil {
		return
	}
	l.cancel()
	if l.big != nil {
		l.big.close()
	}
	if l.hex != nil {
		l.hex.close()
	}
	if l.img != nil {
		l.img.close()
	}
	if l.pd != nil {
		l.pd.close()
	}
}

// Kind is what the file is. It is Unknown until the Look has read the
// file's head.
func (l *Look) Kind() preview.Kind { return l.kind }

func (l *Look) start() {
	switch {
	case l.kind == preview.Text && l.size > editMax:
		l.bigState()
	case l.kind == preview.Image, l.kind == preview.Animation, l.kind == preview.SVG:
		l.image()
	case l.kind == preview.PDF:
		l.pdf()
	case l.kind == preview.Video, l.kind == preview.Audio:
		l.film()
	}
}

func readHead(path string, n int) []byte {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer func() { _ = f.Close() }()
	b := make([]byte, n)
	k, _ := io.ReadFull(f, b)
	return b[:k]
}

func (l *Look) views() []viewKind {
	switch l.kind {
	case preview.Text:
		return []viewKind{viewText, viewDetails}
	case preview.Markdown, preview.HTML, preview.SVG, preview.JSON, preview.Table:
		if l.size <= editMax {
			return []viewKind{viewOwn, viewText, viewDetails}
		}
		return []viewKind{viewOwn, viewDetails}
	case preview.Binary, preview.Unknown:
		return []viewKind{viewHex, viewDetails}
	}
	return []viewKind{viewOwn, viewHex, viewDetails}
}

func (l *Look) current(i int) viewKind {
	vs := l.views()
	return vs[min(max(i, 0), len(vs)-1)]
}

// NextView shows the next view of the file, or the one before when dir
// is negative.
func (l *Look) NextView(dir int) {
	if !l.detected.Peek() {
		return
	}
	n := len(l.views())
	l.view.Set(((l.view.Peek()+dir)%n + n) % n)
}

func (l *Look) viewName(v viewKind) string {
	switch v {
	case viewText:
		if l.kind == preview.Text {
			return "Text"
		}
		return "Source"
	case viewHex:
		return "Hex"
	case viewDetails:
		return "Details"
	}
	switch l.kind {
	case preview.HTML:
		return "Page"
	case preview.SVG:
		return "Drawing"
	case preview.JSON:
		return "Tree"
	case preview.Table:
		return "Table"
	case preview.PDF:
		return "Pages"
	case preview.Video:
		return "Film"
	case preview.Font:
		return "Specimen"
	case preview.Archive:
		return "Contents"
	}
	return "Preview"
}

var (
	barRow    = s.Of(s.Direction(s.Horizontal), s.Height(32), s.NoShrink(true), s.Padding(0, 12), s.Gap(2), s.Align(s.Center))
	viewChip  = s.Of(s.Height(24), s.Padding(0, 8), s.Radius(6), s.Justify(s.Center), s.Align(s.Center), s.NoShrink(true))
	chipText  = s.Of(s.FontSize(12), s.FontWeight(s.Medium), s.SingleLine(true))
	metaText  = s.Of(s.FontSize(12), s.SingleLine(true), s.Shrink(1), s.MinWidth(0))
	centered  = s.Of(s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Gap(10), s.Padding(24))
	smallText = s.Of(s.FontSize(12), s.SingleLine(true))
)

// Bar shows the views of the file as chips, and what the view shows of it.
func (l *Look) Bar() {
	ui.Show(l.detected.Get, func() {
		ui.Row().Style(barRow).Children(func() {
			for i, v := range l.views() {
				name := l.viewName(v)
				chosen := func() bool { return l.view.Get() == i }
				b := ui.Row().Style(viewChip, s.Cursor(s.CursorPointer),
					s.Background(func() s.Color {
						if chosen() {
							return theme.Sel()
						}
						return s.Color{}
					}),
					s.Hover(s.Background(s.Palette.Surface)))
				b.Label(name).Tooltip(name + " (v)").Role(ui.RoleTab).KeepFocus().OnClick(func() { l.view.Set(i) })
				b.Children(func() {
					ui.Text(name).Style(chipText, s.TextColor(func() s.Color {
						if chosen() {
							return theme.Text()
						}
						return theme.Text3()
					}))
				})
			}
			ui.Box().Style(s.Grow(1), s.MinWidth(8))
			ui.Text(l.meta).Style(metaText, s.TextColor(theme.Text3))
		})
	})
}

func (l *Look) meta() string {
	var parts []string
	switch l.current(l.view.Get()) {
	case viewOwn:
		if l.img != nil {
			parts = append(parts, l.img.meta()...)
		}
	case viewText:
		if l.big != nil {
			parts = append(parts, l.big.meta())
		}
	}
	parts = append(parts, SizeText(l.size))
	return strings.Join(parts, " · ")
}

// Body shows the chosen view of the file. It fills its parent.
func (l *Look) Body() {
	ui.Column().Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill)).Children(func() {
		ui.DynamicOn(l.bodyKey, func(k bodyKey) {
			switch {
			case !k.detected:
				if k.waited {
					waiting(l.Name)
				}
			case k.err != "" && k.view == viewOwn:
				Failed(k.err)
			default:
				l.body(k.view)
			}
		})
	})
}

type bodyKey struct {
	detected, waited bool
	view             viewKind
	err              string
}

func (l *Look) bodyKey() bodyKey {
	if !l.detected.Get() {
		return bodyKey{waited: l.waited.Get()}
	}
	return bodyKey{detected: true, view: l.current(l.view.Get()), err: l.err.Get()}
}

func (l *Look) body(v viewKind) {
	switch v {
	case viewHex:
		l.hexBody()
		return
	case viewDetails:
		l.detailsBody()
		return
	case viewText:
		l.textBody()
		return
	}
	switch l.kind {
	case preview.Image, preview.Animation, preview.SVG:
		l.imageBody()
	case preview.Markdown, preview.HTML:
		l.mdBody()
	case preview.PDF:
		l.pdfBody()
	case preview.Video, preview.Audio:
		l.filmBody()
	default:
		l.hexBody()
	}
}

func waiting(name string) {
	ui.Column().Style(centered).Children(func() {
		ui.Spinner()
		ui.Text("Reading "+name).Style(smallText, s.TextColor(theme.Text3))
	})
}

// Failed shows a message in place of a view that could not show.
func Failed(msg string) {
	ui.Column().Style(centered).Children(func() {
		ui.Text(msg).Style(s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(theme.Text2), s.TextAlign(s.Center), s.MaxWidth(360), s.LineHeight(1.4))
	})
}

// ErrText says what went wrong as the user reads it.
func ErrText(err error) string {
	var nt preview.ErrNoTool
	switch {
	case errors.As(err, &nt):
		return "This machine has no " + string(nt) + "."
	case errors.Is(err, preview.ErrTooLarge):
		return "The file is too large to show."
	case errors.Is(err, preview.ErrNoDecoder):
		return "This machine cannot read this picture. Install ImageMagick or ffmpeg."
	case errors.Is(err, preview.ErrLocked):
		return "The PDF is locked with a password."
	case errors.Is(err, preview.ErrNoPages):
		return "The PDF has no pages."
	case errors.Is(err, preview.ErrPageFailed):
		return "This page could not be drawn."
	case errors.Is(err, preview.ErrNoFrame):
		return "No frame could be read here."
	case errors.Is(err, preview.ErrEmpty):
		return "The file is empty."
	case errors.Is(err, preview.ErrNotJSON):
		return "The file is not valid JSON."
	case errors.Is(err, preview.ErrCounting):
		return "The lines are still being counted. Try again in a moment."
	case errors.Is(err, os.ErrNotExist):
		return "The file is gone"
	}
	return "The file could not be read."
}

// KindName names a kind of file.
func KindName(k preview.Kind) string {
	switch k {
	case preview.Text:
		return "Text"
	case preview.Markdown:
		return "Markdown"
	case preview.HTML:
		return "HTML page"
	case preview.Image:
		return "Picture"
	case preview.Animation:
		return "Animation"
	case preview.SVG:
		return "SVG drawing"
	case preview.PDF:
		return "PDF document"
	case preview.Video:
		return "Film"
	case preview.Audio:
		return "Sound"
	case preview.Table:
		return "Table"
	case preview.JSON:
		return "JSON"
	case preview.Archive:
		return "Archive"
	case preview.Font:
		return "Font"
	case preview.Binary:
		return "Binary file"
	}
	return "File"
}

// SizeText says a size in bytes, as 1.5 MB.
func SizeText(n int64) string {
	const k = 1024
	switch {
	case n < k:
		return strconv.FormatInt(n, 10) + " B"
	case n < k*k:
		return oneDecimal(float64(n)/k) + " KB"
	case n < k*k*k:
		return oneDecimal(float64(n)/(k*k)) + " MB"
	}
	return oneDecimal(float64(n)/(k*k*k)) + " GB"
}

func oneDecimal(f float64) string {
	if f >= 100 {
		return strconv.Itoa(int(f + 0.5))
	}
	t := int(f*10 + 0.5)
	if t%10 == 0 {
		return strconv.Itoa(t / 10)
	}
	return strconv.Itoa(t/10) + "." + strconv.Itoa(t%10)
}

// GroupDigits writes n with commas between groups of three digits.
func GroupDigits(n int64) string {
	str := strconv.FormatInt(n, 10)
	if len(str) <= 3 {
		return str
	}
	var b strings.Builder
	pre := len(str) % 3
	if pre > 0 {
		b.WriteString(str[:pre])
	}
	for i := pre; i < len(str); i += 3 {
		if b.Len() > 0 {
			b.WriteByte(',')
		}
		b.WriteString(str[i : i+3])
	}
	return b.String()
}
