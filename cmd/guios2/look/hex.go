package look

import (
	"fmt"
	"os"
	"strings"
	"sync"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
)

const (
	hexBlock = 64 << 10
	hexPer   = 16
	hexRow   = 19
)

type hexView struct {
	mu      sync.Mutex
	f       *os.File
	size    int64
	data    map[int64][]byte
	order   []int64
	asked   map[int64]bool
	version *ui.Signal[int]
	scroll  *ui.ScrollState
}

func (h *hexView) close() {
	if h.f != nil {
		_ = h.f.Close()
	}
}

func (l *Look) hexState() *hexView {
	if l.hex != nil {
		return l.hex
	}
	h := &hexView{size: l.size, data: map[int64][]byte{}, asked: map[int64]bool{}, version: ui.NewSignal(0), scroll: ui.NewScrollState()}
	if f, err := os.Open(l.Path); err == nil {
		h.f = f
	}
	l.hex = h
	return h
}

func (h *hexView) row(c *ui.Context, i int64) ([]byte, bool) {
	off := i * hexPer
	blk := off / hexBlock * hexBlock
	h.mu.Lock()
	b, ok := h.data[blk]
	if !ok && !h.asked[blk] && h.f != nil {
		h.asked[blk] = true
		go func() {
			buf := make([]byte, hexBlock)
			n, _ := h.f.ReadAt(buf, blk)
			h.mu.Lock()
			h.data[blk] = buf[:n]
			delete(h.asked, blk)
			h.order = append(h.order, blk)
			if len(h.order) > 32 {
				delete(h.data, h.order[0])
				h.order = h.order[1:]
			}
			h.mu.Unlock()
			c.Post(func() { h.version.Update(func(v int) int { return v + 1 }) })
		}()
	}
	h.mu.Unlock()
	if !ok {
		return nil, false
	}
	lo := off - blk
	if lo >= int64(len(b)) {
		return nil, true
	}
	return b[lo:min(lo+hexPer, int64(len(b)))], true
}

func hexLine(b []byte) (hex, text string) {
	var hb, tb strings.Builder
	for k := range hexPer {
		if k == 8 {
			hb.WriteByte(' ')
		}
		if k < len(b) {
			fmt.Fprintf(&hb, "%02x ", b[k])
			if b[k] >= 0x20 && b[k] < 0x7f {
				tb.WriteByte(b[k])
			} else {
				tb.WriteString("·")
			}
		} else {
			hb.WriteString("   ")
		}
	}
	return hb.String(), tb.String()
}

func (l *Look) hexBody() {
	h := l.hexState()
	if h.f == nil {
		Failed("The file could not be read.")
		return
	}
	c, mono := ui.Current(), l.o.Mono
	mono12 := s.Of(s.Font(mono), s.FontSize(12), s.SingleLine(true), s.NoShrink(true))
	count := func() int64 { return (h.size + hexPer - 1) / hexPer }
	rows(h.scroll, count, hexRow, func(i int64) {
		line := ui.NewMemo(func() [2]string {
			h.version.Get()
			b, ok := h.row(c, i)
			if !ok {
				return [2]string{}
			}
			x, t := hexLine(b)
			return [2]string{x, t}
		})
		ui.Row().Style(s.Gap(16), s.PaddingX(16), s.Height(s.Fill), s.Align(s.Center)).Children(func() {
			ui.Text(fmt.Sprintf("%08x", i*hexPer)).Style(mono12, s.TextColor(theme.Text4))
			ui.Text(func() string { return line.Get()[0] }).Style(mono12, s.TextColor(theme.Text))
			ui.Text(func() string { return line.Get()[1] }).Style(mono12, s.TextColor(theme.Text3))
		})
	})
}
