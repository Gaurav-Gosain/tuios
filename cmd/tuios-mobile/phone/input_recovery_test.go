package phone_test

import (
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phonetest"
)

func TestInputWarning(t *testing.T) {
	for _, d := range []device{{"small", 320, 640, 24, 0, 16, 0}, {"landscape", 1024, 768, 24, 0, 20, 0}, aTablet} {
		for _, scale := range []float32{1, 1.8} {
			name := fmt.Sprintf("%s-%g", d.name, scale)
			t.Run(name, func(t *testing.T) {
				r := openPane(t, d, "w1", func(b *phonetest.Backend) { b.PaneLate, b.PaneLateIn = 5120, "w1" })
				r.SetClipboard("test")
				r.SetPreferences(ui.Preferences{TextScale: scale})
				r.pass(time.Second)
				r.press("Keyboard")
				r.keyboard(true)
				if on, _ := r.TextInputActive(); !on {
					t.Fatal("keyboard closed")
				}
				if dir := os.Getenv("SHOTS"); dir != "" {
					f, err := os.Create(filepath.Join(dir, name+".png"))
					if err != nil {
						t.Fatal(err)
					}
					defer f.Close()
					if err := png.Encode(f, r.Image()); err != nil {
						t.Fatal(err)
					}
				}
				if !strings.Contains(strings.Join(r.Texts(), " "), "5 KB") {
					t.Error("missing size")
				}
				if pane := r.box("Terminal auth-refresh"); pane.H < 24 {
					t.Errorf("no room for the pane: %v", pane)
				}
				if !r.named("Discard") {
					r.press("Your typing waits for you (5 KB). Check the pane before you send.")
					r.pass(time.Second)
				}
				r.sees("Send now")
				r.press("Discard")
				r.pass(time.Second)
				if on, _ := r.TextInputActive(); !on || r.b.PaneLate != 0 || strings.Contains(strings.Join(r.Texts(), " "), "5 KB") {
					t.Errorf("after discard, keyboard %v, held %d", on, r.b.PaneLate)
				}
			})
		}
	}
}

func TestInputSwitchPane(t *testing.T) {
	r := openPane(t, aPhone, "w1", func(b *phonetest.Backend) { b.PaneLate, b.PaneLateIn = 1, "w1" })
	r.SetClipboard("test")
	r.sees("Your typing waits for you. Check the pane before you send.")
	r.press("shell")
	r.pass(time.Second)
	r.hides("Discard")
	r.hides("Send now")
	r.Type("B")
	r.pass(time.Second)
	if got := r.b.Pane("w2").Got(); got != "B" || r.b.PaneLate != 1 {
		t.Fatalf("second pane got %q, first holds %d", got, r.b.PaneLate)
	}
	r.press("auth-refresh")
	r.pass(time.Second)
	r.sees("Your typing waits for you. Check the pane before you send.")
	r.press("Discard")
	r.pass(time.Second)
	r.hides("Discard")
	if got := r.b.Pane("w2").Got(); got != "B" || r.b.PaneLate != 0 {
		t.Fatalf("second pane got %q, first holds %d", got, r.b.PaneLate)
	}
}
