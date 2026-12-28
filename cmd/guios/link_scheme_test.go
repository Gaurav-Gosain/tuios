package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestALinkToAnotherMachineIsNotAFile: on Windows, the look at such a path
// already logs in on the machine that the link names.
func TestALinkToAnotherMachineIsNotAFile(t *testing.T) {
	for path, want := range map[string]bool{
		"//evil.example/share": true, `\\evil.example\share`: true, `/\evil.example\share`: true,
		`C:\notes.txt`: false, "/notes.txt": false, "notes.txt": false, "": false,
	} {
		if got := networkPath("windows", path); got != want {
			t.Errorf("networkPath(%q) = %v, want %v", path, got, want)
		}
		if networkPath("linux", path) {
			t.Errorf("%q names another machine on Linux", path)
		}
	}
}

func TestLocalPaneLinkSchemes(t *testing.T) {
	log := filepath.Join(t.TempDir(), "open.log")
	old := openLog
	openLog = log
	t.Cleanup(func() { openLog = old })
	dir := t.TempDir()
	file := filepath.Join(dir, "notes.txt")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		link, opened, toast string
	}{
		{link: "t10probe://run-me", toast: "t10probe"},
		{link: "vscode://file/etc/passwd", toast: "vscode"},
		{link: "ms-settings:privacy", toast: "ms-settings"},
		{link: "pocscheme:123", toast: "pocscheme"},
		{link: "pocscheme:1:2", toast: "pocscheme"},
		{link: "pocscheme:pwned#%zz", toast: "pocscheme"},
		{link: "pocscheme:any/payload?a=1&b=two%20words#%", toast: "pocscheme"},
		{link: "pocscheme:pwned-del\x7f", toast: "pocscheme"},
		{link: "v:pwned-oneletter", toast: "not v ones"},
		{link: "//evil.example/share/payload", toast: "."},
		{link: `\\evil.example\share\payload`, toast: "."},
		{link: "foo/bar:baz", toast: "."},
		{link: `foo\bar:baz`, toast: "."},
		{link: "no-such-file.txt", toast: "."},
		{link: "https://example.com/docs", opened: "url https://example.com/docs"},
		{link: "mailto:a@example.com", opened: "url mailto:a@example.com"},
		{link: "file://" + file, opened: "path " + file},
		{link: file, opened: "path " + file},
		{link: file + ":12", opened: "path " + file},
	} {
		_ = os.Remove(log)
		a := &App{hosts: []*host{{conn: connConnecting}}}
		if !a.openPaneLink("p1", tc.link) {
			t.Errorf("%s: openLink left the link to the platform opener", tc.link)
			continue
		}
		got, _ := os.ReadFile(log)
		if strings.TrimSpace(string(got)) != tc.opened {
			t.Errorf("%s: opened %q, want %q", tc.link, got, tc.opened)
		}
		if tc.toast != "" && !strings.Contains(a.lastToast, tc.toast) {
			t.Errorf("%s: toast %q does not name the scheme", tc.link, a.lastToast)
		}
	}
}
