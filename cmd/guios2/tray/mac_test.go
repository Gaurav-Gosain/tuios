package tray

import (
	"bytes"
	"image/png"
	"testing"

	"github.com/Gaurav-Gosain/mygo/v2"
	"github.com/Gaurav-Gosain/tuios/internal/guios/settings"
)

func TestMacTrayPlacement(t *testing.T) {
	for _, placement := range settings.AppIcons {
		opts, show := trayOptions("darwin", placement)
		if show != (placement != "dock") {
			t.Errorf("show=%v for %q", show, placement)
		}
		icon, err := png.Decode(bytes.NewReader(opts.Icon))
		if err != nil {
			t.Fatal(err)
		}
		if !opts.IconIsTemplate || icon.Bounds().Dx() < 32 || icon.Bounds().Dx() != icon.Bounds().Dy() {
			t.Error("expected a square Retina template")
		}
	}
}

func TestNotificationDenied(t *testing.T) {
	cfg := settings.Default()
	cfg.NotifyWaiting = true
	ctrl := New(Options{Settings: func() settings.Settings { return cfg }, Send: func(mygo.NotificationOptions) error { return mygo.ErrNotificationsDenied }})
	if ctrl.Ingest(Event{Kind: EventNeedsYou, ID: "test"}) || ctrl.NeedsCount() != 1 {
		t.Fatal("A denied notification must stay in the tray without reporting delivery.")
	}
}
