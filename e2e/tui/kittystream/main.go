// Command kittystream stands in for a game that draws with kitty graphics, the
// way doom-term and terminal-doom do: one image id, a whole RGB frame sent
// inline (t=d) in 4096-byte chunks and placed where the cursor is, each frame
// inside a synchronized update, as fast as the terminal takes them.
//
//	kittystream WIDTH HEIGHT REGION COUNT [FRAMES]
//
// Every frame has the same background. The rectangle at the top left that
// REGION names (WxH in pixels) is one solid colour, a different one each
// frame, so a picture that shows two colours there is a torn one. COUNT is a
// file the frame count is written to after each frame's write returns: a test
// reads from it whether the terminal held the program back. FRAMES stops the
// program after that many frames; 0 or none runs until it is killed.
package main

import (
	"encoding/base64"
	"fmt"
	"os"
	"strconv"
	"strings"
)

func main() {
	if len(os.Args) < 5 {
		fmt.Fprintln(os.Stderr, "usage: kittystream WIDTH HEIGHT REGION COUNT [FRAMES]")
		os.Exit(2)
	}
	width, _ := strconv.Atoi(os.Args[1])
	height, _ := strconv.Atoi(os.Args[2])
	rw, rh := 0, 0
	if a, b, ok := strings.Cut(os.Args[3], "x"); ok {
		rw, _ = strconv.Atoi(a)
		rh, _ = strconv.Atoi(b)
	}
	count := os.Args[4]
	limit := 0
	if len(os.Args) > 5 {
		limit, _ = strconv.Atoi(os.Args[5])
	}
	if width <= 0 || height <= 0 || rw <= 0 || rh <= 0 || rw > width || rh > height {
		fmt.Fprintln(os.Stderr, "kittystream: bad geometry")
		os.Exit(2)
	}

	pix := make([]byte, width*height*3)
	for y := range height {
		for x := range width {
			o := (y*width + x) * 3
			pix[o], pix[o+1], pix[o+2] = byte(x*7), byte(y*5), byte(x^y)
		}
	}
	// The alternate screen and no cursor, as a game takes the terminal.
	_, _ = os.Stdout.WriteString("\x1b[?1049h\x1b[?25l\x1b[H")
	var b strings.Builder
	for n := 1; limit == 0 || n <= limit; n++ {
		r, g, bl := RegionColour(n)
		for y := range rh {
			for x := range rw {
				o := (y*width + x) * 3
				pix[o], pix[o+1], pix[o+2] = r, g, bl
			}
		}
		data := base64.StdEncoding.EncodeToString(pix)
		b.Reset()
		b.WriteString("\x1b[?2026h\x1b[H")
		for off := 0; off < len(data); off += 4096 {
			end := min(off+4096, len(data))
			more := 0
			if end < len(data) {
				more = 1
			}
			if off == 0 {
				fmt.Fprintf(&b, "\x1b_Ga=T,i=1,f=24,s=%d,v=%d,C=1,q=2,m=%d;", width, height, more)
			} else {
				fmt.Fprintf(&b, "\x1b_Gm=%d;", more)
			}
			b.WriteString(data[off:end])
			b.WriteString("\x1b\\")
		}
		b.WriteString("\x1b[?2026l")
		if _, err := os.Stdout.WriteString(b.String()); err != nil {
			return
		}
		tmp := count + ".tmp"
		if os.WriteFile(tmp, []byte(strconv.Itoa(n)), 0o644) == nil {
			_ = os.Rename(tmp, count)
		}
	}
	_, _ = os.Stdout.WriteString("\x1b[?25h\x1b[?1049l")
}

// RegionColour is the colour of the region in frame n. No two frames in a
// row share it, and no channel is ever equal to the background's there.
func RegionColour(n int) (r, g, b byte) {
	return byte(n * 37), byte(n*91 + 13), 255 - byte(n)
}
