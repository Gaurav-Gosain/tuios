//go:build unix

// Command frameloop stands in for a graphics app that fills its pane, in the
// way that matters to the passthrough: it asks the kernel how big its terminal
// is in pixels, renders a bitmap of exactly that size, and streams it through
// shared memory at a steady rate, reusing one image id.
//
// Guessing the pixel size instead is what makes a harness test something other
// than the reported scenario. A real app renders to the size it was given, so
// the image's pixels-per-cell agrees with the host's by construction, and any
// disagreement seen downstream is tuios's own.
package main

import (
	"encoding/base64"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"syscall"
	"time"
	"unsafe"
)

type winsize struct {
	rows, cols, xpixel, ypixel uint16
}

func size() (cols, rows, xpx, ypx int, err error) {
	var ws winsize
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, os.Stdout.Fd(),
		syscall.TIOCGWINSZ, uintptr(unsafe.Pointer(&ws)))
	if errno != 0 {
		return 0, 0, 0, 0, errno
	}
	return int(ws.cols), int(ws.rows), int(ws.xpixel), int(ws.ypixel), nil
}

func main() {
	var geomFile string
	if len(os.Args) > 1 {
		geomFile = os.Args[1]
	}
	fps := 20
	if len(os.Args) > 2 {
		if n, err := strconv.Atoi(os.Args[2]); err == nil && n > 0 {
			fps = n
		}
	}
	var repaint time.Duration
	if len(os.Args) > 3 {
		if ms, err := strconv.Atoi(os.Args[3]); err == nil && ms > 0 {
			repaint = time.Duration(ms) * time.Millisecond
		}
	}
	transport := "shm"
	if len(os.Args) > 4 && os.Args[4] != "" {
		transport = os.Args[4]
	}
	var countFile string
	if len(os.Args) > 5 {
		countFile = os.Args[5]
	}
	if countFile != "" {
		if err := os.WriteFile(countFile+".pid", []byte(strconv.Itoa(os.Getpid())), 0o600); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	}
	written := 0
	wrote := func() {
		written++
		if countFile != "" {
			tmp := countFile + ".tmp"
			if os.WriteFile(tmp, []byte(strconv.Itoa(written)), 0o644) == nil {
				_ = os.Rename(tmp, countFile)
			}
		}
	}

	var made []string
	var shmFile *os.File
	var ring, madeFiles []string
	defer func() {
		if shmFile != nil {
			_ = shmFile.Close()
		}
		for _, n := range made {
			_ = os.Remove("/dev/shm/" + n)
		}
		for _, p := range madeFiles {
			_ = os.Remove(p)
		}
	}()
	gen := 0
	var encoded string
	var pix []byte
	var pixW, pixH int
	allocate := func(w, h int) error {
		gen++
		pix = make([]byte, w*h*4)
		for i := range pix {
			pix[i] = byte((i + gen*37) * 7)
		}
		pixW, pixH = w, h
		if transport == "b64" || transport == "mpv" || transport == "text" {
			return nil
		}
		if transport == "file" {
			ring = ring[:0]
			for slot := range 3 {
				path := filepath.Join(os.TempDir(), fmt.Sprintf("tuios-frameloop-%d-%d-%d", os.Getpid(), gen, slot))
				if err := os.WriteFile(path, pix, 0o600); err != nil {
					return err
				}
				ring = append(ring, path)
				madeFiles = append(madeFiles, path)
			}
			return nil
		}
		prefix := os.Getenv("TUIOS_E2E_SHM_PREFIX")
		if prefix == "" {
			prefix = "tuios-frameloop-"
		}
		name := fmt.Sprintf("%s%d-%d", prefix, os.Getpid(), gen)
		path := "/dev/shm/" + name
		if err := os.WriteFile(path, pix, 0o600); err != nil {
			return err
		}
		if shmFile != nil {
			_ = shmFile.Close()
		}
		f, err := os.OpenFile(path, os.O_WRONLY, 0o600)
		if err != nil {
			return err
		}
		shmFile = f
		made = append(made, name)
		encoded = base64.StdEncoding.EncodeToString([]byte(name))
		return nil
	}

	cols, rows, xpx, ypx, err := size()
	if err != nil {
		fmt.Printf("FRAMELOOP-ERR %v\n", err)
		return
	}
	report := func(c, r, x, y int) {
		if geomFile == "" {
			return
		}
		f, err := os.OpenFile(geomFile, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
		if err != nil {
			return
		}
		defer func() { _ = f.Close() }()
		_, _ = fmt.Fprintf(f, "%d %d %d %d\n", c, r, x, y)
	}
	if xpx == 0 || ypx == 0 {
		fmt.Printf("FRAMELOOP-ERR no pixel size\n")
		return
	}
	report(cols, rows, xpx, ypx)

	resized := make(chan os.Signal, 1)
	signal.Notify(resized, syscall.SIGWINCH)

	if err := allocate(xpx, ypx); err != nil {
		fmt.Printf("FRAMELOOP-ERR %v\n", err)
		return
	}

	_, _ = os.Stdout.WriteString("\x1b[?1049h")
	defer func() { _, _ = os.Stdout.WriteString("\x1b[?1049l") }()

	seq := 0
	if transport == "text" {
		for {
			seq++
			_, _ = os.Stdout.Write(buildTextFrame(seq, cols, rows))
			wrote()
		}
	}
	tick := time.NewTicker(time.Second / time.Duration(fps))
	defer tick.Stop()
	relayout := time.NewTimer(time.Hour)
	defer relayout.Stop()
	if !relayout.Stop() {
		<-relayout.C
	}
	for {
		select {
		case <-resized:
			if repaint == 0 {
				relayout.Reset(0)
				continue
			}
			relayout.Reset(repaint)
		case <-relayout.C:
			if c, r, x, y, err := size(); err == nil && x > 0 && y > 0 {
				cols, rows, xpx, ypx = c, r, x, y
				if err := allocate(xpx, ypx); err != nil {
					return
				}
				report(cols, rows, xpx, ypx)
			}
		case <-tick.C:
			seq++
			for i := 0; i < len(pix); i += 4099 {
				pix[i] = byte(seq)
			}
			if transport == "b64" {
				_, _ = os.Stdout.Write(buildB64Frame(pix, pixW, pixH))
				wrote()
				continue
			}
			if transport == "mpv" {
				_, _ = os.Stdout.Write(buildMpvFrame(pix, pixW, pixH))
				wrote()
				continue
			}
			if transport == "file" {
				path := ring[seq%len(ring)]
				if err := os.WriteFile(path, pix, 0o600); err != nil {
					return
				}
				fmt.Printf("\x1b[?2026h\x1b[H\x1b_Ga=T,f=32,t=f,s=%d,v=%d,i=1,p=1,q=2,C=1;%s\x1b\\\x1b[?2026l",
					xpx, ypx, base64.StdEncoding.EncodeToString([]byte(path)))
				wrote()
				continue
			}
			if shmFile != nil {
				if _, err := shmFile.WriteAt(pix, 0); err != nil {
					return
				}
			}
			fmt.Printf("\x1b[H\x1b_Ga=T,f=32,t=s,s=%d,v=%d,i=1,q=2,C=1;%s\x1b\\",
				xpx, ypx, encoded)
			wrote()
		}
	}
}

func buildB64Frame(pix []byte, w, h int) []byte {
	enc := base64.StdEncoding.EncodeToString(pix)
	b := []byte("\x1b[H")
	first := true
	for len(enc) > 0 {
		chunk := enc
		if len(chunk) > 4096 {
			chunk = chunk[:4096]
		}
		enc = enc[len(chunk):]
		m := 0
		if len(enc) > 0 {
			m = 1
		}
		if first {
			b = append(b, fmt.Sprintf(
				"\x1b_Ga=T,f=32,t=d,s=%d,v=%d,i=1,q=2,C=1,m=%d;", w, h, m)...)
			first = false
		} else {
			b = append(b, fmt.Sprintf("\x1b_Gm=%d;", m)...)
		}
		b = append(b, chunk...)
		b = append(b, "\x1b\\"...)
	}
	return b
}

func buildTextFrame(seq, cols, rows int) []byte {
	b := []byte("\x1b[H")
	for r := 0; r < rows-1; r++ {
		b = append(b, fmt.Sprintf("\x1b[3%dm", (seq+r)%8)...)
		for c := 0; c < cols-1; c++ {
			b = append(b, byte('a'+(seq+r+c)%26))
		}
		b = append(b, "\x1b[0m\r\n"...)
	}
	return b
}

func buildMpvFrame(pix []byte, w, h int) []byte {
	rgb := make([]byte, 0, w*h*3)
	for i := 0; i+3 < len(pix); i += 4 {
		rgb = append(rgb, pix[i], pix[i+1], pix[i+2])
	}
	enc := base64.StdEncoding.EncodeToString(rgb)
	b := []byte("\x1b[1;1f")
	first := true
	for len(enc) > 0 {
		chunk := enc[:min(len(enc), 4096)]
		enc = enc[len(chunk):]
		m := 0
		if len(enc) > 0 {
			m = 1
		}
		if first {
			b = append(b, fmt.Sprintf("\x1b_Ga=T,f=24,s=%d,v=%d,C=1,q=2,m=%d;", w, h, m)...)
			first = false
		} else {
			b = append(b, fmt.Sprintf("\x1b_Gm=%d;", m)...)
		}
		b = append(b, chunk...)
		b = append(b, "\x1b\\"...)
	}
	return b
}
