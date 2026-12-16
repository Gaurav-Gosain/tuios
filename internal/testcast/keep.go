package testcast

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// DirEnv names the directory a failed test writes its cast to. It wins over
// the directory a harness passes to Keep.
const DirEnv = "TUIOS_TEST_CAST_DIR"

// Keep writes the timeline to a new file when tb has failed, and logs where it
// is and how to play it from the failure. It does nothing for a test that
// passed. Call it from a cleanup, after anything that should still reach the
// timeline, such as the last frame.
//
// The file goes to DirEnv when it is set, else to dir, else to
// tuios-test-casts in the temporary directory. name tells apart the casts of
// one test, such as two clients; it may be empty.
func Keep(tb testing.TB, r *Recorder, dir, name string) {
	tb.Helper()
	if !tb.Failed() {
		return
	}
	r.result(tb.Name(), true)
	if env := os.Getenv(DirEnv); env != "" {
		dir = env
	}
	if dir == "" {
		dir = filepath.Join(os.TempDir(), "tuios-test-casts")
	}
	if err := os.MkdirAll(dir, 0o750); err != nil {
		tb.Logf("testcast: cannot write the recording: %v", err)
		return
	}
	base := fileName(tb.Name())
	if name != "" {
		base += "-" + fileName(name)
	}
	f, err := os.CreateTemp(dir, base+"-*.cast")
	if err != nil {
		tb.Logf("testcast: cannot write the recording: %v", err)
		return
	}
	failure, werr := r.WriteTo(f, tb.Name())
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	if werr != nil {
		tb.Logf("testcast: cannot write the recording %s: %v", f.Name(), werr)
		return
	}
	msg := fmt.Sprintf("testcast: the recording of this run is in %s.", f.Name())
	if failure >= 0 {
		msg += fmt.Sprintf(" Play it from the failure with: reel play --between=%s, %s. The steep inspector opens it at the failure with #e=%d.", FailureMark, f.Name(), failure)
	} else {
		msg += fmt.Sprintf(" Play it with: reel play %s.", f.Name())
	}
	tb.Log(msg)
}

func fileName(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '.', r == '_', r == '-':
			return r
		}
		return '_'
	}, s)
}
