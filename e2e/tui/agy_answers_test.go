package tuie2e

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuitest"
)

func TestCockpitAntigravityAnswers(t *testing.T) {
	base, term := approvalsClientWith(t, "\n[daemon]\nrespond_from_shell = true\n")
	bin := filepath.Join(base, "bin")
	if err := os.MkdirAll(bin, 0o700); err != nil {
		t.Fatal(err)
	}
	bash, err := os.ReadFile("/bin/bash")
	if err != nil {
		t.Skip("needs bash")
	}
	agy := filepath.Join(bin, "agy")
	if err = os.WriteFile(agy, bash, 0o700); err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(base, "dialogs")
	got := filepath.Join(base, "keys")
	var body strings.Builder
	body.WriteString("stty raw -echo\n")
	for _, name := range []string{"command", "question", "edit-reject", "create", "outside-edit", "read", "question", "write-in", "wrapped"} {
		b, err := os.ReadFile("../../harness/testdata/screens/antigravity-" + name + ".txt")
		if err != nil {
			t.Fatal(err)
		}
		_, dialog, _ := strings.Cut(string(b), "\n---\n")
		fmt.Fprintf(&body, "printf '\\033[2J\\033[H'\nsed 's/$/\\r/' <<'END'\n%sEND\n", dialog)
		if name == "write-in" {
			body.WriteString("IFS= read -rN6 k\n")
		} else {
			body.WriteString("IFS= read -rn1 k\n")
		}
		body.WriteString("printf '%s' \"$k\" >>\"$1\"\n")
	}
	body.WriteString("IFS= read -rn1 k\n")
	if err = os.WriteFile(script, []byte(body.String()), 0o700); err != nil {
		t.Fatal(err)
	}
	mustCLI(t, base, "new-window", "-s", "e2e-agent", "colors", "--", agy, script, got)
	waitForCapture(t, base, nil, []string{"-s", "e2e-agent", "-w", "colors"}, "Run this command?")
	waitUntil(t, "the command offers approval", uiTimeout, func() (bool, string) {
		out, _ := tuiosCLI(t, base, "peek-prompt", "-s", "e2e-agent", "-w", "colors")
		return strings.Contains(out, "approve_always"), out
	})
	sendKeys(t, term, tuitest.Ctrl('b'), "i")
	waitText(t, term, "command choices", "Allow once")
	saveCockpitFrames(t, term, "agy-command")
	sendKeys(t, term, "a")
	waitText(t, term, "question choices", "Green")
	saveCockpitFrames(t, term, "agy-question")
	sendKeys(t, term, "2")
	waitUntil(t, "the pane received both digits", uiTimeout, func() (bool, string) { b, _ := os.ReadFile(got); return string(b) == "12", string(b) })
	waitText(t, term, "the file edit", "sample.txt", "Allow once")
	saveCockpitFrames(t, term, "agy-edit")
	sendKeys(t, term, "a")
	waitText(t, term, "create outside the workspace", "Create file", "Allow once")
	sendKeys(t, term, "a")
	waitText(t, term, "edit outside the workspace", "alpha", "Reject")
	sendKeys(t, term, "X")
	waitText(t, term, "read outside the workspace", "Read:", "Allow once")
	sendKeys(t, term, "a")
	waitText(t, term, "the next question", "Write in", "Green")
	if out, err := tuiosCLI(t, base, "respond", "-s", "e2e-agent", "-w", "colors", "text", "amber"); err != nil {
		t.Fatalf("write in: %v %s", err, out)
	}
	waitForCapture(t, base, nil, []string{"-s", "e2e-agent", "-w", "colors"}, "lazy dog")
	out, err := tuiosCLI(t, base, "respond", "-s", "e2e-agent", "-w", "colors", "deny", "--timeout", "700")
	if err == nil || !strings.Contains(out, "still on the screen") {
		t.Fatalf("unchanged prompt: %v %s", err, out)
	}
	if b, _ := os.ReadFile(got); string(b) != "1211314amber\r4" && string(b) != "1211314amber\n4" {
		t.Fatalf("keys %q", b)
	}
}
