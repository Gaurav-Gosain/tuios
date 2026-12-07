package tuie2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuitest"
)

func railScript(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "rows.sh")
	if err := os.WriteFile(path, []byte(body), 0o700); err != nil {
		t.Fatal(err)
	}
	return "sh " + path
}

func railJSONClient(t *testing.T, source, body, extra string) (*tuitest.Terminal, string) {
	t.Helper()
	custom := "title = \"Board\"\ncommand = \"" + railScript(t, body) + "\"\nsource = \"" + source + "\"\n" + extra
	return railCustomClient(t, "sessions,terminals,custom:50", custom)
}

func railFrame(t *testing.T, term *tuitest.Terminal, name string) {
	t.Helper()
	if dir := os.Getenv("TUIOS_E2E_FRAMES"); dir != "" {
		savePNG(t, term.Screen(), hostPalette(t, ""), dir, name)
	}
}

func clickRailRow(t *testing.T, term *tuitest.Terminal, needle string) {
	t.Helper()
	row := railRowOf(term.Screen(), needle)
	if row < 0 {
		t.Fatalf("no rail row shows %q\n%s", needle, term.Snapshot())
	}
	col := strings.Index(railLine(term.Screen(), row), needle)
	mouseClick(t, term, len([]rune(railLine(term.Screen(), row)[:col]))+1, row, tuitest.MouseLeft, 0)
}

const railBoardRows = `cat <<'EOF'
{"rows": [
  {"glyph": "●", "title": "build", "detail": "passed", "color": "success"},
  {"glyph": "●", "title": "deploy", "detail": "waiting", "color": "warning"},
  {"glyph": "!", "title": "lint", "detail": "3 issues", "color": "error"},
  {"title": "docs", "detail": "no action"}
]}
EOF
`

// TestRailCustomJSONDrawsRows: a json source draws one row for each row of
// the set, with its glyph, title and detail, and not the JSON text.
//
// Negative control: the same command with source = "text" draws the JSON
// text itself, and the check on the title row fails there. The subtest
// "text" holds that: it is the section as it was before the json source.
func TestRailCustomJSONDrawsRows(t *testing.T) {
	t.Run("text", func(t *testing.T) {
		term, _ := railJSONClient(t, "text", railBoardRows, "")
		waitRailShows(t, term, "\"rows\"", "a text source draws the output as it is")
		railFrame(t, term, "rail-json-before")
		if r := railRowOf(term.Screen(), "build  passed"); r >= 0 {
			t.Fatalf("a text source drew a parsed row\n%s", term.Snapshot())
		}
	})
	t.Run("json", func(t *testing.T) {
		term, base := railJSONClient(t, "json", railBoardRows, "")
		waitRailShows(t, term, "build  passed", "a json source")
		waitRailShows(t, term, "deploy  waiting", "a json source")
		waitRailShows(t, term, "lint  3 issues", "a json source")
		s := term.Screen()
		if railRowOf(s, "rows") >= 0 || railRowOf(s, "{") >= 0 {
			t.Fatalf("a json source drew the JSON text\n%s", term.Snapshot())
		}
		if line := railLine(s, railRowOf(s, "build")); !strings.Contains(line, "●") {
			t.Fatalf("the row lost its glyph: %q", line)
		}
		railFrame(t, term, "rail-json-after")
		c := waitRailComponent(t, base, "list-dock-components", func(c railComponent) bool { return c.Text != "" })
		if !strings.Contains(c.Text, "build passed") || c.LastErr != "" {
			t.Fatalf("list-dock-components shows %+v", c)
		}
	})
}

// TestRailCustomJSONActions: a click on a row with a focus action focuses
// that pane, and enter on a row with a run action runs its command.
//
// Negative control: drop the sidebarRowCustomAction case from the click
// switch in internal/app/sidebar_mouse.go. The click does nothing and the
// focus wait fails.
func TestRailCustomJSONActions(t *testing.T) {
	dir := t.TempDir()
	rows, marker := filepath.Join(dir, "rows.json"), filepath.Join(dir, "ran")
	if err := os.WriteFile(rows, []byte("[]"), 0o600); err != nil {
		t.Fatal(err)
	}
	term, base := railJSONClient(t, "json", "cat "+rows+"\n", "")
	renameWindow(t, term, "FIRST")
	if out, err := tuiosCLI(t, base, "new-window", "SECOND", "-s", "e2e", "--no-focus"); err != nil {
		t.Fatalf("new-window: %v\n%s", err, out)
	}
	waitWindowCount(t, term, 2, "opening the second pane")
	first, second := windowID(t, base, "e2e", "FIRST"), windowID(t, base, "e2e", "SECOND")
	if focusedPaneID(t, base, "e2e") != first {
		t.Fatalf("the second pane took the focus at open")
	}
	set := `[{"glyph":">","title":"GO-SECOND","action":{"focus":"` + second + `"}},` +
		`{"glyph":"$","title":"RUN-IT","action":{"run":"echo done > ` + marker + `"}}]`
	if err := os.WriteFile(rows, []byte(set), 0o600); err != nil {
		t.Fatal(err)
	}
	refreshRail(t, base)
	waitRailShows(t, term, "GO-SECOND", "after refresh-dock")

	clickRailRow(t, term, "GO-SECOND")
	deadline := time.Now().Add(uiTimeout)
	for focusedPaneID(t, base, "e2e") != second {
		if time.Now().After(deadline) {
			t.Fatalf("a click on a focus row did not focus the pane\n%s", term.Snapshot())
		}
		time.Sleep(100 * time.Millisecond)
	}

	clickRailRow(t, term, "RUN-IT")
	deadline = time.Now().Add(uiTimeout)
	for time.Now().Before(deadline) {
		if data, err := os.ReadFile(marker); err == nil && strings.TrimSpace(string(data)) == "done" {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("a click on a run row did not run its command\n%s", term.Snapshot())
}

// TestRailCustomJSONErrorRow: a source that writes no row set, or fails,
// draws one short error row in place of its rows, and a good run clears it.
//
// Negative control: in drawCustom (internal/app/render_sidebar.go) skip the
// error row. The section draws its title over nothing and the first wait
// fails.
func TestRailCustomJSONErrorRow(t *testing.T) {
	mode := filepath.Join(t.TempDir(), "mode")
	write := func(v string) {
		t.Helper()
		if err := os.WriteFile(mode, []byte(v), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("bad")
	body := "case $(cat " + mode + ") in\n" +
		"bad) echo 'not json' ;;\n" +
		"fail) exit 3 ;;\n" +
		"*) echo '[{\"title\":\"HEALTHY\"}]' ;;\n" +
		"esac\n"
	term, base := railJSONClient(t, "json", body, "")
	waitRailShows(t, term, "bad JSON", "output that is not JSON")
	railFrame(t, term, "rail-json-error")
	write("fail")
	refreshRail(t, base)
	waitRailShows(t, term, "exit status 3", "a command that fails")
	write("good")
	refreshRail(t, base)
	waitRailShows(t, term, "HEALTHY", "a good run after a failure")
	waitRailLacks(t, term, "exit status", "a good run clears the error row")
}

// TestRailCustomStream: a stream source keeps its command running and
// redraws on each row set it writes. A burst of sets ends on the last one,
// and max_rows caps a set.
//
// Negative control: in RailComponentFor (internal/dockengine/engine.go)
// leave Rows false for a stream. The section draws the JSON lines as text and
// the TICK wait fails on the row it wants.
func TestRailCustomStream(t *testing.T) {
	t.Run("live", func(t *testing.T) {
		term, base := railJSONClient(t, "stream",
			"i=0\nwhile [ $i -lt 400 ]; do i=$((i+1)); printf '[{\"glyph\":\"~\",\"title\":\"TICK-%d\"}]\\n' $i; sleep 0.3; done\n", "")
		waitRailShows(t, term, "TICK-2", "the stream writes its second set")
		waitRailShows(t, term, "TICK-5", "the section follows the stream")
		railFrame(t, term, "rail-stream")
		if r := railRowOf(term.Screen(), "title"); r >= 0 {
			t.Fatalf("the stream drew JSON text\n%s", term.Snapshot())
		}
		c := listRailComponent(t, base)
		if c.Refresh != "stream" {
			t.Fatalf("list-dock-components names the refresh %q, want stream", c.Refresh)
		}
	})
	t.Run("burst", func(t *testing.T) {
		term, base := railJSONClient(t, "stream",
			"i=0\nwhile [ $i -lt 2000 ]; do i=$((i+1)); printf '[{\"title\":\"SET-%d\"},{\"title\":\"B\"},{\"title\":\"C\"},{\"title\":\"D\"}]\\n' $i; done\nexec sleep 600\n",
			"max_rows = 3\n")
		waitRailShows(t, term, "SET-2000", "a burst ends on its last set")
		railStillShows(t, term, "SET-2000", time.Second, "the last set stays")
		c := listRailComponent(t, base)
		if n := strings.Count(c.Text, "\n") + 1; n != 3 {
			t.Fatalf("max_rows = 3 kept %d rows: %q", n, c.Text)
		}
	})
}

// TestRailCustomSourceSettingsRow: the settings page has a row for the
// source of the section, and a change there is written to the file and
// redraws the section.
//
// Negative control: give the appearance.sidebar.custom.source key in
// internal/config/file_keys.go a FileOnly reason. The settings page then has
// no row for it and the search wait fails.
func TestRailCustomSourceSettingsRow(t *testing.T) {
	term, base := railJSONClient(t, "text", railBoardRows, "")
	waitRailShows(t, term, "\"rows\"", "a text source")
	openSettings(t, term)
	if err := term.SendKeys("/", "custom source"); err != nil {
		t.Fatalf("search: %v", err)
	}
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		return selectedSettingsRow(s, "Sidebar: custom source") != ""
	}, uiTimeout); err != nil {
		t.Fatalf("the search did not land on the source row: %v\n%s", err, term.Snapshot())
	}
	railFrame(t, term, "rail-json-settings")
	if err := term.SendKeys(tuitest.Right); err != nil {
		t.Fatalf("change the source: %v", err)
	}
	waitForFileText(t, configFile(base), func(s string) bool {
		return strings.Contains(s, `source = "json"`)
	}, "the settings row did not write the source")
	if err := term.SendKeys(tuitest.Esc, tuitest.Esc); err != nil {
		t.Fatalf("close: %v", err)
	}
	waitRailShows(t, term, "build  passed", "after the source changed to json")
}
