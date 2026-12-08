package tuie2e

import (
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuitest"
)

// kittyFileReadError is the one answer the kitty graphics protocol allows for
// any failure to read an image file, since 2026-09-14.
const kittyFileReadError = "EBADF:Failed to read image file"

var kittyReplyRE = regexp.MustCompile("\x1b_Gi=(\\d+);([^\x1b]*)\x1b\\\\")

// TestKittyFileMediumGivesOneAnswerAndReadsNothing sends kitty graphics
// queries and uploads that name files a pane program must not get read for
// it: a FIFO, a folder, a missing file, a relative path, a link into /proc and
// /etc/shadow. The spec asks for one identical error for every failure to read
// an image file, and for the path to be checked before anything opens it.
//
// How this could pass wrongly, written down first:
//   - Every query could be answered with the error, files that work too. The
//     good file must be answered OK, and its upload must reach the host.
//   - The FIFO could be opened and closed again before the test looks. A
//     writer waits on the FIFO the whole time, and any open for reading lets
//     it through.
//   - The answers could go missing instead of being the one error. Each id
//     must be answered, and the run must end with the DSR 5 answer.
//   - A refused upload could still reach the host. The host stream after the
//     phase mark must hold no upload until the good one.
//
// The replies and the host's graphics commands are saved under artifactDir.
func TestKittyFileMediumGivesOneAnswerAndReadsNothing(t *testing.T) {
	for _, daemon := range []bool{false, true} {
		mode := "standalone"
		if daemon {
			mode = "daemon"
		}
		t.Run(mode, func(t *testing.T) {
			dir, err := os.MkdirTemp("/tmp", "kitty-spec-")
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.RemoveAll(dir) })
			good := filepath.Join(dir, "good-tty-graphics-protocol.rgb")
			if err := os.WriteFile(good, []byte{1, 2, 3}, 0o600); err != nil {
				t.Fatal(err)
			}
			fifo := filepath.Join(dir, "pipe-tty-graphics-protocol.rgb")
			if err := syscall.Mkfifo(fifo, 0o600); err != nil {
				t.Skipf("mkfifo: %v", err)
			}
			folder := filepath.Join(dir, "folder")
			if err := os.Mkdir(folder, 0o700); err != nil {
				t.Fatal(err)
			}
			link := filepath.Join(dir, "environ-tty-graphics-protocol.rgb")
			if err := os.Symlink("/proc/self/environ", link); err != nil {
				t.Fatal(err)
			}

			opened := make(chan struct{})
			go func() {
				f, err := os.OpenFile(fifo, os.O_WRONLY, 0)
				if err == nil {
					close(opened)
					_ = f.Close()
				}
			}()
			t.Cleanup(func() {
				if r, err := os.OpenFile(fifo, os.O_RDONLY|syscall.O_NONBLOCK, 0); err == nil {
					time.Sleep(50 * time.Millisecond)
					_ = r.Close()
				}
			})

			term, host := startGraphicsPane(t, daemon)

			b64 := func(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }
			bad := map[int]string{
				41: fifo, 42: folder, 43: filepath.Join(dir, "missing.rgb"), 44: "relative.rgb", 45: link, 46: "/etc/shadow",
			}
			var q strings.Builder
			q.WriteString(fmt.Sprintf("\\033_Ga=q,i=40,t=f,f=24,s=1,v=1;%s\\033\\\\", b64(good)))
			for id := 41; id <= 46; id++ {
				q.WriteString(fmt.Sprintf("\\033_Ga=q,i=%d,t=f,f=24,s=1,v=1;%s\\033\\\\", id, b64(bad[id])))
			}
			q.WriteString("\\033_Ga=q,i=47,f=8,s=1,v=1;AA==\\033\\\\")
			// tuios checks at most a few uploads at once and answers EBUSY
			// past that, so the uploads go in two groups of three.
			upload := func(from, to int) string {
				var u strings.Builder
				for id := from; id <= to; id++ {
					u.WriteString(fmt.Sprintf("\\033_Ga=T,i=%d,t=f,f=24,s=1,v=1;%s\\033\\\\", id+10, b64(bad[id])))
				}
				return u.String()
			}
			q.WriteString(upload(41, 43))
			q.WriteString("\\033[c\\033[5n")

			host.mark("refused")
			got := probeMarked(t, term, q.String(), "PROBE-ONE")
			got += probeMarked(t, term, upload(44, 46)+"\\033[5n", "PROBE-TWO")
			host.mark("good")
			goodUpload := fmt.Sprintf("\\033_Ga=T,i=60,t=f,f=24,s=1,v=1;%s\\033\\\\\\033[5n", b64(good))
			gotGood := probeMarked(t, term, goodUpload, "PROBE-THREE")
			time.Sleep(500 * time.Millisecond)

			stream := host.bytes()
			art := artifactDir(t)
			_ = os.WriteFile(filepath.Join(art, "replies.txt"), []byte(fmt.Sprintf("%q\n%q\n", got, gotGood)), 0o644)
			_ = os.WriteFile(filepath.Join(art, "host-graphics.txt"), []byte(strings.Join(hostGraphicsHeads(stream), "\n")), 0o644)

			// The upload answers come after the file check, so they can
			// follow the DSR 5 answer.
			if strings.Count(got, "\x1b[0n") != 2 {
				t.Fatalf("the replies do not hold both DSR 5 answers: %q", got)
			}
			replies := map[string]string{}
			for _, m := range kittyReplyRE.FindAllStringSubmatch(got+gotGood, -1) {
				replies[m[1]] = m[2]
			}
			if replies["40"] != "OK" {
				t.Errorf("a query for a good file was answered %q, want OK", replies["40"])
			}
			for id := 41; id <= 46; id++ {
				for _, n := range []int{id, id + 10} {
					if r := replies[fmt.Sprint(n)]; r != kittyFileReadError {
						t.Errorf("i=%d (%s) was answered %q, want %q", n, bad[id], r, kittyFileReadError)
					}
				}
			}
			if r := replies["47"]; !strings.HasPrefix(r, "EINVAL:") {
				t.Errorf("a query for f=8, which tuios does not draw, was answered %q", r)
			}

			select {
			case <-opened:
				t.Errorf("tuios opened the FIFO a pane program named")
			default:
			}

			refused := phaseSlice(stream, "refused", "good")
			for _, head := range hostGraphicsHeads(refused) {
				if strings.Contains(head, "a=T") || strings.Contains(head, "a=t") {
					t.Errorf("a refused file reached the host terminal: %s", head)
				}
			}
			uploaded := false
			for _, head := range hostGraphicsHeads(phaseSlice(stream, "good", "")) {
				if strings.Contains(head, "a=T") || strings.Contains(head, "a=t") {
					uploaded = true
				}
			}
			if !uploaded {
				t.Errorf("the good file never reached the host terminal, so the refusals prove nothing")
			}
		})
	}
}

// probeMarked is probePane with its own end marker. probePane always waits
// for PROBE-DONE, which a probe before it left on the screen.
func probeMarked(t *testing.T, term *tuitest.Terminal, query, marker string) string {
	t.Helper()
	dir := t.TempDir()
	out := filepath.Join(dir, "reply")
	script := filepath.Join(dir, "probe.sh")
	body := "stty raw -echo min 0 time 10\n" +
		"printf '" + query + "'\n" +
		"cat > " + out + "\n" +
		"stty sane\n" +
		"echo " + splitMarker(marker) + "\n"
	if err := os.WriteFile(script, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	runInShell(t, term, "sh "+script, marker, 15*time.Second)
	raw, err := os.ReadFile(out)
	if err != nil {
		t.Fatalf("read reply: %v", err)
	}
	return string(raw)
}

func phaseSlice(stream []byte, from, to string) []byte {
	s := string(stream)
	if i := strings.Index(s, phaseMark+from); i >= 0 {
		s = s[i:]
	}
	if to != "" {
		if i := strings.Index(s, phaseMark+to); i >= 0 {
			s = s[:i]
		}
	}
	return []byte(s)
}

func hostGraphicsHeads(stream []byte) []string {
	var heads []string
	for _, m := range graphicsRE.FindAllSubmatch(stream, -1) {
		heads = append(heads, string(m[1]))
	}
	return heads
}
