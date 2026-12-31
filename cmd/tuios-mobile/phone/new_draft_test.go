package phone

import (
	"testing"
	"testing/synctest"
)

func TestPendingNewDraftWhenAppLeaves(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a := newSendRig(t, nil).a
		var saved []byte
		a.Hooks.Keep = func(k string, b []byte) error {
			if k == keptNew {
				saved = b
			}
			return nil
		}
		a.Hooks.Kept = func(k string) []byte {
			if k == keptNew {
				return saved
			}
			return nil
		}
		a.form.text.Set("Find the missing invoices")
		a.keepForm()
		a.SetAway(true)
		a.step()
		synctest.Wait()
		if got := newFormOf(a.Hooks).text.Peek(); got != "Find the missing invoices" {
			t.Fatalf("The new agent draft after restart is %q.", got)
		}
	})
}
