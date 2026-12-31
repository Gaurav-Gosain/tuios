package tuie2e

import (
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/testknob"
	"github.com/Gaurav-Gosain/tuios/internal/trplink"
)

var trpResumedAt = regexp.MustCompile(`Resumed at byte (\d+) of (\d+)\.`)

func trpPartFiles(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read %s: %v", dir, err)
	}
	var out []string
	for _, e := range entries {
		if strings.Contains(e.Name(), ".tuios-trp-") {
			out = append(out, e.Name())
		}
	}
	return out
}

func resumedAt(t *testing.T, what, out string, size int64) int64 {
	t.Helper()
	m := trpResumedAt.FindStringSubmatch(out)
	if m == nil {
		t.Fatalf("ASSERTION: %s did not resume after the cut, it sent the file again from byte 0:\n%s", what, out)
	}
	at, _ := strconv.ParseInt(m[1], 10, 64)
	if total, _ := strconv.ParseInt(m[2], 10, 64); total != size || at <= 0 || at >= size {
		t.Fatalf("ASSERTION: %s resumed at byte %s of %s, want a byte inside the %d bytes:\n%s", what, m[1], m[2], size, out)
	}
	if !strings.Contains(out, "went down 1 time.") {
		t.Fatalf("ASSERTION: %s did not count the cut as one lost link:\n%s", what, out)
	}
	return at
}

// TestTRPResumesACutCopy cuts tuios cp over TRP part way, in both directions,
// and checks that the copy goes on from the bytes the receiver kept.
//
// What it must do, and how each check could pass wrongly:
//   - A cut upload and a cut download each end with the same SHA-256 as the
//     source, after a second start that resumed inside the file. A copy that
//     sent the whole file again prints no "Resumed at byte", and the check
//     reads that byte, so the line cannot come from the first start.
//   - The cut is real: the trp_cut_at knob closes the connection of the
//     client at 16 MiB, so the copy needs a second start. It counts one lost
//     link, and the planted case below counts none.
//   - The receiver leaves no file of a cut transfer beside the target after
//     the copy ends.
//   - A second copy of the same file sends nothing: the server logs that the
//     target holds the same bytes.
//   - A target of the same size with other bytes is not taken as the file:
//     the offer carries no hash, so the receiver compares the hash of the
//     target with the hash the sender makes, and the copy sends every byte.
//     The target keeps its bytes. The copy gets the name "up (2).bin", and
//     the sender prints that name.
//   - A kept file with wrong bytes for the hash cannot make a wrong copy: the
//     receiver finds the mismatch at the end, removes the kept bytes, and the
//     copy starts again at byte 0 and ends with the right hash.
//   - A symbolic link planted at the kept-bytes name cannot make the receiver
//     write into, or chmod, the file it names. The victim is outside the
//     target folder and keeps its bytes and its mode, and the target is a
//     regular file with the hash of the source, so a receiver that refused
//     the copy also fails.
//
// NEGATIVE CONTROLS (e2e/tui/NEGATIVE_CONTROLS.md, "TRP transfers").
func TestTRPResumesACutCopy(t *testing.T) {
	t.Setenv("SSH_AUTH_SOCK", "")
	base := t.TempDir()
	remote := remoteMachine(t)
	killDaemon(t, base)
	trpAuthorize(t, remote, trpKey(t, base))
	srv := startTRPServer(t, remote)
	if out, err := trpCLI(t, base, nil, "connect", "--pin", srv.pin, srv.uri(""), "--call", "list-sessions"); err != nil {
		t.Fatalf("keep the pin of the server: %v: %s", err, out)
	}
	art := artifactDir(t)
	var report strings.Builder
	record := func(step, out string) {
		fmt.Fprintf(&report, "$ %s\n%s\n", step, out)
	}
	defer func() {
		fmt.Fprintf(&report, "--- the TRP server log\n%s", trpReadLog(srv.log))
		_ = os.WriteFile(filepath.Join(art, "trp-transfer.txt"), []byte(report.String()), 0o644)
	}()

	const size = 64 << 20
	cut := []string{testknob.Env + "=trp_cut_at=" + strconv.Itoa(16<<20)}
	src := filepath.Join(t.TempDir(), "big.bin")
	writeRandomFile(t, src, size)
	want := fileHash(t, src)
	farHome := xdgDir(remote, "HOME")

	out, err := trpCLI(t, base, cut, "cp", src, srv.uri("/up.bin"))
	record("cp big.bin far:/up.bin, cut at 16 MiB", out)
	if err != nil {
		t.Fatalf("ASSERTION: a cut cp to the far machine failed: %v: %s", err, out)
	}
	resumedAt(t, "the upload", out, size)
	if got := fileHash(t, filepath.Join(farHome, "up.bin")); got != want {
		t.Fatalf("ASSERTION: the resumed upload differs: %s, want %s", got, want)
	}
	if parts := trpPartFiles(t, farHome); len(parts) != 0 {
		t.Fatalf("ASSERTION: the far machine kept the bytes of a finished transfer: %v", parts)
	}
	waitUntil(t, "the server never logged that it kept the cut bytes and resumed from them", uiTimeout, func() (bool, string) {
		log := trpReadLog(srv.log)
		return strings.Contains(log, "kept for a resume") && strings.Contains(log, "resumed at byte"), log
	})

	out, err = trpCLI(t, base, nil, "cp", src, srv.uri("/up.bin"))
	record("cp big.bin far:/up.bin again", out)
	if err != nil || !strings.Contains(out, "Nothing to copy") {
		t.Fatalf("ASSERTION: a second copy of the same file sent the bytes again: %v: %s", err, out)
	}
	waitUntil(t, "the server never logged that it holds the file", uiTimeout, func() (bool, string) {
		log := trpReadLog(srv.log)
		return strings.Contains(log, "holds the same bytes"), log
	})

	writeRandomFile(t, filepath.Join(farHome, "up.bin"), size)
	other := fileHash(t, filepath.Join(farHome, "up.bin"))
	out, err = trpCLI(t, base, nil, "cp", src, srv.uri("/up.bin"))
	record("cp big.bin far:/up.bin over a target of the same size with other bytes", out)
	if err != nil || strings.Contains(out, "Nothing to copy") || strings.Contains(out, "Resumed at byte") {
		t.Fatalf("ASSERTION: a target of the same size with other bytes was taken as the file, or as kept bytes: %v: %s", err, out)
	}
	if got := fileHash(t, filepath.Join(farHome, "up.bin")); got != other {
		t.Fatalf("ASSERTION: the copy changed the different file that had its name: %s, want %s", got, other)
	}
	second := filepath.Join(farHome, "up (2).bin")
	if got := fileHash(t, second); got != want {
		t.Fatalf("ASSERTION: the copy beside a target of the same size differs: %s, want %s", got, want)
	}
	if !strings.Contains(out, `The new copy is "up (2).bin".`) {
		t.Fatalf("ASSERTION: the sender was not told the new name of the copy:\n%s", out)
	}
	out, err = trpCLI(t, base, nil, "cp", "--conflict", "replace", src, srv.uri("/up.bin"))
	record("cp --conflict replace big.bin far:/up.bin", out)
	if err == nil || !strings.Contains(out, "cannot replace files") || fileHash(t, filepath.Join(farHome, "up.bin")) != other {
		t.Fatalf("ASSERTION: a replace that TRP cannot do was not refused: %v: %s", err, out)
	}
	if err := os.Rename(second, filepath.Join(farHome, "up.bin")); err != nil {
		t.Fatal(err)
	}

	downDir := t.TempDir()
	down := filepath.Join(downDir, "down.bin")
	out, err = trpCLI(t, base, cut, "cp", srv.uri("/up.bin"), down)
	record("cp far:/up.bin down.bin, cut at 16 MiB", out)
	if err != nil {
		t.Fatalf("ASSERTION: a cut cp from the far machine failed: %v: %s", err, out)
	}
	resumedAt(t, "the download", out, size)
	if got := fileHash(t, down); got != want {
		t.Fatalf("ASSERTION: the resumed download differs: %s, want %s", got, want)
	}
	if parts := trpPartFiles(t, downDir); len(parts) != 0 {
		t.Fatalf("ASSERTION: this machine kept the bytes of a finished transfer: %v", parts)
	}
	waitUntil(t, "the server never logged the end of the resumed download", uiTimeout, func() (bool, string) {
		log := trpReadLog(srv.log)
		return strings.Contains(log, "up.bin to the client, resumed at byte"), log
	})
	if log := trpReadLog(srv.log); strings.Count(log, "was not sent") != 1 {
		t.Fatalf("ASSERTION: the server saw a lost link after the download ended, so the last TransferEnd did not reach it:\n%s", log)
	}

	key, err := trplink.KeyOf(src)
	if err != nil {
		t.Fatal(err)
	}
	planted := filepath.Join(farHome, ".planted.bin.tuios-trp-"+hex.EncodeToString(key[:8])+".part")
	if err := os.WriteFile(planted, make([]byte, 8<<20), 0o600); err != nil {
		t.Fatal(err)
	}
	out, err = trpCLI(t, base, nil, "cp", src, srv.uri("/planted.bin"))
	record("cp big.bin far:/planted.bin over 8 MiB of wrong kept bytes", out)
	if err != nil {
		t.Fatalf("ASSERTION: a copy over wrong kept bytes failed: %v: %s", err, out)
	}
	if !strings.Contains(out, "started again at byte 0") || strings.Contains(out, "went down") {
		t.Fatalf("ASSERTION: the copy did not report that it threw the wrong kept bytes away, with no lost link:\n%s", out)
	}
	if got := fileHash(t, filepath.Join(farHome, "planted.bin")); got != want {
		t.Fatalf("ASSERTION: wrong kept bytes made a wrong copy: %s, want %s", got, want)
	}
	if parts := trpPartFiles(t, farHome); len(parts) != 0 {
		t.Fatalf("ASSERTION: the wrong kept bytes stayed on the far machine: %v", parts)
	}

	victim := filepath.Join(t.TempDir(), "victim")
	if err := os.WriteFile(victim, []byte("do not touch\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	victimHash := fileHash(t, victim)
	link := filepath.Join(farHome, ".linked.bin.tuios-trp-"+hex.EncodeToString(key[:8])+".part")
	if err := os.Symlink(victim, link); err != nil {
		t.Fatal(err)
	}
	out, err = trpCLI(t, base, nil, "cp", src, srv.uri("/linked.bin"))
	record("cp big.bin far:/linked.bin over a symbolic link at the kept-bytes name", out)
	if err != nil {
		t.Fatalf("ASSERTION: a copy beside a planted link failed: %v: %s", err, out)
	}
	if got := fileHash(t, victim); got != victimHash {
		t.Fatalf("ASSERTION: the receiver wrote through the planted link into the file it names")
	}
	if fi, err := os.Stat(victim); err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("ASSERTION: the receiver changed the mode of the file the planted link names: %v %v", fi, err)
	}
	if fi, err := os.Lstat(filepath.Join(farHome, "linked.bin")); err != nil || !fi.Mode().IsRegular() {
		t.Fatalf("ASSERTION: the target is not a regular file after a copy beside a planted link: %v %v", fi, err)
	}
	if got := fileHash(t, filepath.Join(farHome, "linked.bin")); got != want {
		t.Fatalf("ASSERTION: the copy beside a planted link differs: %s, want %s", got, want)
	}
	if fi, err := os.Lstat(link); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("ASSERTION: the planted link is gone or changed, so the receiver used it: %v %v", fi, err)
	}
}
