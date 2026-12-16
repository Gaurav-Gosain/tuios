package preview

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestHugePNMSizesAreRefused(t *testing.T) {
	for _, head := range []string{
		"P5 7 2000000000000000000 255\n",
		"P1 7 2000000000000000000",
		"P6 3037000500 3037000500 255\n",
		"P6 4611686018427387904 4 255\n",
	} {
		path := filepath.Join(t.TempDir(), "logo.png")
		if err := os.WriteFile(path, []byte(head), 0o600); err != nil {
			t.Fatal(err)
		}
		func() {
			defer func() {
				if r := recover(); r != nil {
					t.Errorf("%q: DecodeImage panicked: %v", head, r)
				}
			}()
			if _, err := DecodeImage(context.Background(), path, 0); err == nil {
				t.Errorf("%q: DecodeImage read it, want an error", head)
			}
		}()
		func() {
			defer func() {
				if r := recover(); r != nil {
					t.Errorf("%q: decodePPM panicked: %v", head, r)
				}
			}()
			_, _ = decodePPM([]byte(head))
		}()
	}
	path := filepath.Join(t.TempDir(), "ok.pnm")
	if err := os.WriteFile(path, []byte("P6\n2 1\n255\n\x00\x00\x00\xff\xff\xff"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := DecodeImage(context.Background(), path, 0); err != nil {
		t.Errorf("a 2x1 picture: %v", err)
	}
}
