package tuie2e

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuitest"
)

// TestKittyImageGoesToALocalTerminalInAFile shows a large raw image in a pane
// on a host terminal that reads images from shared memory or a temporary
// file, the way kitty and ghostty do on the same machine.
//
// What it must do, and how each check could pass wrongly:
//   - The client asks the host terminal if it reads the medium, with a query
//     of its own. A client that trusts the t=f probe would send files to a
//     terminal that never said it reads them.
//   - The image reaches the host terminal in the medium: one short command
//     that names the file, and no base64 of the pixels. The fake terminal
//     reads the file and removes it, as kitty does, and the picture must
//     have the source pixels.
//
// NEGATIVE CONTROLS (e2e/tui/NEGATIVE_CONTROLS.md, "Kitty temp medium").
func TestKittyImageGoesToALocalTerminalInAFile(t *testing.T) {
	host := &mediumHost{kittyHost: newKittyHost()}
	term, _ := start(t, startOpts{cols: 120, rows: 40, env: []string{"TUIOS_SIXEL_GRAPHICS=0", "TUIOS_KITTY_MEDIUM="}, out: host})
	host.answerProbe(t, term)
	waitBoot(t, term)
	if !bytes.Contains(host.raw(), []byte("i=5,a=q,t=")) {
		t.Fatalf("ASSERTION: the client never asked if the host terminal reads the medium:\n%q", host.raw())
	}
	newWindow(t, term)
	clickToType(t, term, 60, 20)

	pic := blockRGBA(200, 160, 7)
	file := filepath.Join(t.TempDir(), "img.chafa")
	if err := os.WriteFile(file, chafaSequence(pic, 20, 8), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := term.Type("clear; cat " + file + "; echo IMG-$((1+1))\r"); err != nil {
		t.Fatal(err)
	}
	if err := term.WaitForText("IMG-2", shellTimeout); err != nil {
		t.Fatalf("the shell never printed the image: %v\n%s", err, term.Snapshot())
	}
	waitUntil(t, "the image never reached the host terminal in a file", uiTimeout, func() (bool, string) {
		read, inline, errs := host.counts()
		for _, p := range hostPictures(t, host.bytes()) {
			if read > 0 && samePixels(p.Pixels, pic) {
				return true, ""
			}
		}
		return false, fmt.Sprintf("files read %d, base64 payload %d bytes, errors %v", read, inline, errs)
	})
	if _, inline, errs := host.counts(); inline > 4096 || len(errs) > 0 {
		t.Fatalf("ASSERTION: the host terminal got %d bytes of base64 payload and these errors: %v", inline, errs)
	}
	saveScreenPNG(t, term.Screen(), "kitty-temp-medium", hostPictures(t, host.bytes())...)
}

var anyAPC = regexp.MustCompile(`\x1b_G([^;\x1b]*)(?:;([^\x1b]*))?\x1b\\`)

type mediumHost struct {
	*kittyHost
	mu     sync.Mutex
	carry  []byte
	orig   bytes.Buffer
	read   int
	inline int
	errs   []string
}

func (h *mediumHost) Write(p []byte) (int, error) {
	h.mu.Lock()
	h.orig.Write(p)
	data := append(h.carry, p...)
	h.carry = nil
	if i := bytes.LastIndex(data, []byte("\x1b_G")); i >= 0 && !bytes.Contains(data[i:], []byte("\x1b\\")) {
		h.carry = append([]byte(nil), data[i:]...)
		data = data[:i]
	}
	out := anyAPC.ReplaceAllFunc(data, h.resolve)
	h.mu.Unlock()
	if _, err := h.kittyHost.Write(out); err != nil {
		return 0, err
	}
	return len(p), nil
}

func (h *mediumHost) resolve(apc []byte) []byte {
	m := anyAPC.FindSubmatch(apc)
	keys := kittyParams(string(m[1]))
	medium := keys["t"]
	if medium != "s" && medium != "t" {
		h.inline += len(m[2])
		return apc
	}
	name, err := base64.StdEncoding.DecodeString(string(m[2]))
	if err != nil {
		h.errs = append(h.errs, "a file name that is not base64")
		return nil
	}
	path := string(name)
	if medium == "s" {
		path = filepath.Join("/dev/shm", strings.TrimPrefix(path, "/"))
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if keys["a"] != "q" {
			h.errs = append(h.errs, err.Error())
		}
		return nil
	}
	_ = os.Remove(path)
	if keys["a"] != "q" {
		h.read++
	}
	var kept []string
	for _, kv := range strings.Split(string(m[1]), ",") {
		if !strings.HasPrefix(kv, "t=") && !strings.HasPrefix(kv, "S=") {
			kept = append(kept, kv)
		}
	}
	return []byte("\x1b_G" + strings.Join(kept, ",") + ";" + base64.StdEncoding.EncodeToString(data) + "\x1b\\")
}

func (h *mediumHost) raw() []byte {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]byte(nil), h.orig.Bytes()...)
}

func (h *mediumHost) counts() (read, inline int, errs []string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.read, h.inline, append([]string(nil), h.errs...)
}

func (h *mediumHost) answerProbe(t *testing.T, term *tuitest.Terminal) {
	t.Helper()
	go func() {
		for {
			select {
			case <-h.probe:
				reply := fmt.Sprintf("\x1b[4;%d;%dt\x1b[6;%d;%dt", 40*cellH, 120*cellW, cellH, cellW) +
					"\x1b_Gi=1;OK\x1b\\\x1b_Gi=2;OK\x1b\\\x1b_Gi=3;OK\x1b\\\x1b_Gi=5;OK\x1b\\" + da1Reply
				_ = term.Type(reply)
			case <-time.After(bootTimeout):
				return
			}
		}
	}()
}
