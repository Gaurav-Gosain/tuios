package app

import (
	"os"
	"testing"
	"testing/synctest"

	"github.com/Gaurav-Gosain/tuios/internal/framecache"
	"github.com/adrg/xdg"
)

func TestSwitchFrameSweepUsesOriginalCache(t *testing.T) {
	m := frameTestOS(t)
	framecache.Save(framecache.Dir(), "local", "old", []byte("old"), func() bool { return true })
	original := framecache.Path("local", "old")
	if _, err := os.Stat(original); err != nil {
		t.Fatal(err)
	}
	next := t.TempDir()
	t.Cleanup(xdg.Reload)
	t.Setenv("XDG_CACHE_HOME", next)
	synctest.Test(t, func(t *testing.T) {
		m.keepSwitchFrames("local", []string{"current"})
		xdg.Reload()
		synctest.Wait()
	})
	if _, err := os.Stat(original); !os.IsNotExist(err) {
		t.Errorf("the old frame is still in the original cache: %v", err)
	}
}
