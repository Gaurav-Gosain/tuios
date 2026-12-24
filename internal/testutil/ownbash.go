package testutil

import (
	"os"
	"os/exec"
	"runtime"
	"testing"
)

// CopyBash writes a copy of /bin/bash to dst, so a test can run bash by the
// name of another program. macOS kills a copy of a system program that still
// has the signature of the system, so there the copy gets one of its own.
func CopyBash(t testing.TB, dst string) {
	t.Helper()
	b, err := os.ReadFile("/bin/bash")
	if err != nil {
		t.Skip("needs /bin/bash")
	}
	if err := os.WriteFile(dst, b, 0o700); err != nil { //nolint:gosec // an executable, owner only
		t.Fatal(err)
	}
	if runtime.GOOS != "darwin" {
		return
	}
	if out, err := exec.Command("/usr/bin/codesign", "--force", "--sign", "-", dst).CombinedOutput(); err != nil {
		t.Fatalf("sign the copy of bash: %v\n%s", err, out)
	}
}
