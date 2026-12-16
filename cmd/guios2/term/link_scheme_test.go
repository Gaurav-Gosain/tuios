package term

import (
	"strings"
	"testing"
)

func TestPaneLinkSchemes(t *testing.T) {
	for _, tc := range []struct {
		link    string
		browser bool
		toast   string
	}{
		{link: "pocscheme://pwned", toast: "pocscheme"},
		{link: "vscode://file/etc/passwd", toast: "vscode"},
		{link: "file:///etc/hostname", toast: "file"},
		{link: "ms-settings:privacy", toast: "ms-settings"},
		{link: "no-scheme-here"},
		{link: "https://example.com/docs", browser: true},
		{link: "HTTP://example.com", browser: true},
		{link: "mailto:a@example.com", browser: true},
	} {
		var toast string
		p := &Pane{ID: "p1", hooks: &Hooks{Notify: func(s string) { toast = s }}}
		if handled := p.openLink(tc.link); handled == tc.browser {
			t.Errorf("%s: handled=%v, want the browser to open it: %v", tc.link, handled, tc.browser)
		}
		if !strings.Contains(toast, tc.toast) || (tc.toast == "") != (toast == "") {
			t.Errorf("%s: toast %q, want one naming %q", tc.link, toast, tc.toast)
		}
	}
}
