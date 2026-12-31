package app

import (
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

func TestQuickLookFolderAgeExpiresOnTheNextVisibleChange(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := &OS{Width: 160, Height: 45, Settings: config.Global, KeybindRegistry: config.NewKeybindRegistry(config.DefaultConfig())}
		target := quickLookTarget{path: "/work", name: "work", dir: true}
		res := &quickLookResult{target: target, kind: "dir", folder: fileListing{Entries: []fileEntry{{Name: "older"}, {Name: "newer"}}}}
		m.quickLook = quickLookState{open: true, target: target, res: res, dirStatsFor: res, dirStats: map[string]quickLookStat{
			"older": {known: true, mtime: time.Now().Add(-time.Hour).UnixMilli()},
			"newer": {known: true, mtime: time.Now().Add(-59 * time.Second).UnixMilli()},
		}}
		check := func(want string) {
			t.Helper()
			body, _, _ := m.renderQuickLook()
			if !strings.Contains(ansi.Strip(body), want) {
				t.Fatalf("Missing age %q in %q.", want, ansi.Strip(body))
			}
		}
		check("<1m")
		time.Sleep(time.Second)
		check("1m")
		time.Sleep(time.Minute)
		check("2m")
	})
}
