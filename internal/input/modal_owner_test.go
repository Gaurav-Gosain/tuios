package input

import (
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/Gaurav-Gosain/tuios/internal/app"
	"github.com/Gaurav-Gosain/tuios/internal/testutil"
)

// TestAnyModalKeyOwnerCoversTheRoute sets each field of the client state
// alone. The key handler asks routeModalKeyOwner only while AnyModalKeyOwner
// is true, so a dialog that is missing there never gets a key.
func TestAnyModalKeyOwnerCoversTheRoute(t *testing.T) {
	taken := 0
	for _, key := range []tea.KeyPressMsg{{Code: 'x', Text: "x"}, {Code: 'v', Mod: tea.ModCtrl}, {Code: tea.KeyEscape}} {
		testutil.EachFieldSet(func(name string, o *app.OS) {
			owner := o.AnyModalKeyOwner()
			if !routeTakes(key, o) {
				return
			}
			taken++
			if !owner {
				t.Errorf("with %s set, a dialog takes %q and AnyModalKeyOwner is false", name, key.String())
			}
		})
	}
	if taken < 50 {
		t.Errorf("dialogs took %d keys, so this test checks almost nothing", taken)
	}
}

func routeTakes(key tea.KeyPressMsg, o *app.OS) (ok bool) {
	defer func() {
		if recover() != nil {
			ok = true
		}
	}()
	_, _, ok = routeModalKeyOwner(key, o)
	return ok
}
