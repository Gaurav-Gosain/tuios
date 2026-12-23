package hostsync

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/testutil"
)

func TestMain(m *testing.M) { os.Exit(testutil.RunIsolated(m)) }

func TestUpgradeWithoutJSON(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "fake")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nif [ \"$3\" = --help ]; then echo --or-restart; exit 0; fi\nexit 1\n"), 0700); err != nil {
		t.Fatal(err)
	}
	out, _ := exec.Command("sh", "-c", RestartScript(), "sh", bin, "1").Output()
	var target Target
	restartResult(&target, ParseFacts(string(out)))
	if !target.Failed {
		t.Fatalf("failed upgrade reported success with %q", out)
	}
}
