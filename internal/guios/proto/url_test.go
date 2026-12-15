package proto

import "testing"

func TestBrowserURLRefusesLocalFiles(t *testing.T) {
	for _, in := range []string{
		"file:///etc/passwd",
		"FILE:///home/me/.ssh/id_ed25519",
		"file://localhost/tmp/page.html",
		"view-source:file:///etc/passwd",
	} {
		if got := BrowserURL(in); got != BlankURL {
			t.Errorf("BrowserURL(%q) = %q, want %q", in, got, BlankURL)
		}
	}
	for in, want := range map[string]string{
		"https://example.com/": "https://example.com/",
		"localhost:3000":       "http://localhost:3000",
		"about:blank":          "about:blank",
	} {
		if got := BrowserURL(in); got != want {
			t.Errorf("BrowserURL(%q) = %q, want %q", in, got, want)
		}
	}
}
