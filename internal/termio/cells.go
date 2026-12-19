package termio

import (
	"runtime"
	"strings"
	"unsafe"

	"github.com/charmbracelet/colorprofile"
	"tuios.dev/cell"

	"github.com/Gaurav-Gosain/tuios/internal/cellconv"
)

type cellFrame struct {
	tab  *cell.Table
	gen  uint32
	buf  *cell.Buffer
	enc  *cell.Encoder
	prof []uint16
	out  []byte
	redo bool
}

func newCellFrame(caps cell.Caps) *cellFrame {
	enc := cell.NewEncoder(caps)
	enc.CallerCursor = true
	return &cellFrame{enc: enc}
}

func (f *cellFrame) use(tab *cell.Table) {
	if f.tab == tab && f.gen == tab.Gen() {
		return
	}
	f.tab, f.gen = tab, tab.Gen()
	clear(f.prof)
	if f.buf != nil {
		f.buf.Tab = tab
	}
	f.enc.Invalidate()
	f.redo = true
}

func (f *cellFrame) stale() bool {
	redo := f.redo
	f.redo = false
	return redo
}

func (f *cellFrame) size(w, h int) {
	if f.buf == nil {
		f.buf = cell.NewBuffer(w, h, f.tab)
		return
	}
	if f.buf.W != w || f.buf.H != h {
		f.buf.Resize(w, h)
	}
}

func (f *cellFrame) row(y int, line []cell.Cell, p colorprofile.Profile) {
	dst := f.buf.Row(y)
	n := min(len(line), len(dst))
	if p == colorprofile.TrueColor {
		copy(dst, line[:n])
	} else {
		for x, c := range line[:n] {
			c.Style = f.style(c.Style, p)
			dst[x] = c
		}
	}
	for x := n; x < len(dst); x++ {
		dst[x] = cell.Blank
	}
	f.buf.Touch(y)
}

func (f *cellFrame) style(id uint16, p colorprofile.Profile) uint16 {
	if id == 0 {
		return 0
	}
	if int(id) < len(f.prof) {
		if v := f.prof[id]; v != 0 {
			return v - 1
		}
	} else {
		f.prof = append(f.prof, make([]uint16, int(id)+64-len(f.prof))...)
	}
	v := f.tab.Style(cellconv.Profile(f.tab.StyleOf(id), p))
	f.prof[id] = v + 1
	return v
}

func (f *cellFrame) forget() {
	clear(f.prof)
	f.enc.Invalidate()
	f.redo = true
}

func sameRow(a, b []cell.Cell) bool {
	if len(a) != len(b) {
		return false
	}
	if len(a) == 0 {
		return true
	}
	wa := unsafe.Slice((*uint64)(unsafe.Pointer(&a[0])), len(a))
	wb := unsafe.Slice((*uint64)(unsafe.Pointer(&b[0])), len(b))
	for i := range wa {
		if wa[i] != wb[i] {
			return false
		}
	}
	return true
}

// SameRow reports whether two rows hold the same cells. Both must use the
// same table.
func SameRow(a, b []cell.Cell) bool { return sameRow(a, b) }

func getenv(environ []string, key string) (string, bool) {
	for i := len(environ) - 1; i >= 0; i-- {
		if k, v, ok := strings.Cut(environ[i], "="); ok && k == key {
			return v, true
		}
	}
	return "", false
}

func encoderCaps(environ []string, o Output, p colorprofile.Profile) cell.Caps {
	caps := cell.CapUnderlineStyles
	if p != colorprofile.NoTTY {
		caps |= cell.CapHyperlinks
	}
	if o.Raw && runtime.GOOS == "linux" {
		caps |= cell.CapBackspace
	}
	all := cell.CapECH | cell.CapREP | cell.CapScroll
	term, _ := getenv(environ, "TERM")
	first, rest, _ := strings.Cut(term, "-")
	switch first {
	case "contour", "foot", "ghostty", "kitty", "rio", "st", "tmux", "wezterm", "alacritty":
		caps |= all
	case "xterm":
		if second, _, _ := strings.Cut(rest, "-"); second == "ghostty" || second == "kitty" || second == "rio" {
			caps |= all
		} else {
			caps |= all &^ cell.CapREP
		}
	case "screen":
		caps |= all &^ cell.CapREP
	case "linux":
		caps |= cell.CapECH
	}
	return caps
}
