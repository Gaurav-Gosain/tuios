package cli

import (
	"path/filepath"
	"testing"
	"testing/synctest"
)

func TestSaveWaitsForLock(t *testing.T) {
	path := filepath.Join(t.TempDir(), "shop.tml")
	synctest.Test(t, func(t *testing.T) {
		if err := locked(path, func() error {
			wrote := false
			err := locked(path, func() error {
				wrote = true
				return nil
			})
			if wrote || err == nil {
				t.Fatalf("second save entered = %v, error = %v", wrote, err)
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		if err := locked(path, func() error { return nil }); err != nil {
			t.Fatal(err)
		}
	})
}
