package tuie2e

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuitest"
)

// TestTextTypedWithANewPaneReachesIt sends the key that opens a pane and a
// line of text in one write. The pane that had the keyboard must not get a
// letter of it.
func TestTextTypedWithANewPaneReachesIt(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, key string }{{"new window", "c"}, {"scratch", "g"}} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			base := t.TempDir()
			term := startScratchOuter(t, base)
			typeUntil(t, term, "echo READY-$((6*7))", "READY-42")
			panes := func() []string {
				out, err := tuiosCLI(t, base, "list-windows", "--json", "--session", "work")
				if err != nil {
					return nil
				}
				var res struct {
					Windows []scratchRow `json:"windows"`
				}
				if json.Unmarshal([]byte(out), &res) != nil {
					return nil
				}
				var ids []string
				for _, w := range res.Windows {
					ids = append(ids, w.ID)
				}
				return ids
			}
			old := panes()
			if len(old) == 0 {
				t.Fatal("the session lists no pane")
			}
			if err := term.SendKeys(tuitest.Ctrl('b'), tc.key+"echo typed-early", tuitest.Enter); err != nil {
				t.Fatal(err)
			}
			read := func(id string) string {
				out, _ := tuiosCLI(t, base, "capture-pane", "-s", "work", "-w", id)
				return out
			}
			waitUntil(t, "the text in the new pane", bootTimeout, func() (bool, string) {
				state := "panes before: " + strings.Join(old, " ")
				for _, id := range panes() {
					if slices.Contains(old, id) {
						continue
					}
					text := read(id)
					state += "\nnew pane:\n" + text
					if strings.Contains(text, "typed-early") {
						return true, state
					}
				}
				return false, state
			})
			for _, id := range old {
				if text := read(id); strings.Contains(text, "typed") {
					t.Errorf("a pane that was open before got the text:\n%s", text)
				}
			}
		})
	}
}
