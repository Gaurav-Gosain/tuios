package hostsync

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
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

func TestApplyPutsTheRunnerBesideTuios(t *testing.T) {
	dir := t.TempDir()
	at := filepath.Join(dir, "tuios")
	t.Setenv("SHELL", "/bin/sh")
	src := NewSource(new(bytes.Buffer))
	b := NewBinary([]byte("#!/bin/sh\necho tuios version dev+1\n"), "dev+1")
	src.built["linux/amd64"] = b
	for _, runner := range []string{"", "runner one", "runner two"} {
		if runner != "" {
			b.Runner = []byte(runner)
		}
		target := Target{Runner: LocalRunner{}, Platform: "linux/amd64", Install: true, TargetArg: at, OldArg: "-"}
		Apply(&target, src)
		if target.Failed || strings.Contains(strings.Join(target.Res.Notes, " "), "tml-runner") {
			t.Fatalf("%q: %+v", runner, target.Res)
		}
		got, err := os.ReadFile(filepath.Join(dir, "tml-runner"))
		if string(got) != runner || runner != "" && err != nil {
			t.Fatalf("beside tuios: %q, %v, want %q", got, err, runner)
		}
	}
	if err := exec.Command("test", "-x", filepath.Join(dir, "tml-runner")).Run(); err != nil {
		t.Fatal("tml-runner cannot run")
	}
	if left, _ := filepath.Glob(filepath.Join(dir, ".t*")); len(left) > 0 {
		t.Fatalf("files left: %v", left)
	}
}

func TestServiceAdvice(t *testing.T) {
	for system, when := range map[string]string{"darwin": "at login", "linux": "at boot"} {
		target := Target{Name: "desk", Res: Result{OS: system, Service: "none"}}
		Finish(&target, &Source{}, PlanOptions{})
		notes := strings.Join(target.Res.Notes, " ")
		if !strings.Contains(notes, when) || !strings.Contains(notes, "tuios hosts sync desk --service") {
			t.Fatalf("%s: %s", system, notes)
		}
	}
}
