package phone_test

import (
	"context"
	"testing"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phonetest"
)

func TestPairShowsTheCommandBeforeScanning(t *testing.T) {
	for _, d := range []device{aPhone, {name: "short", w: 320, h: 568, top: 20}} {
		r := pairRig(t, d, newLens("").hooks(), &pairing{})
		for _, scale := range []float32{1, 2} {
			r.SetPreferences(ui.Preferences{TextScale: scale})
			r.settle()
			cmd, ok := r.AccessNamed("tuios pair")
			camera, has := r.AccessNamed("Camera")
			aim, found := r.AccessNamed("Aim here")
			box := aim.UnclippedBounds
			if !found || box.W < 120 || box.W != box.H || box.X < 0 || box.X+box.W > d.w {
				t.Errorf("%s at %g, aim frame %v", d.name, scale, box)
			}
			b := cmd.UnclippedBounds
			if !ok || !has || b.W <= 0 || b.X < 0 || b.X+b.W > d.w || b.Y+b.H > camera.UnclippedBounds.Y || b.H > 25*scale {
				t.Errorf("%s at %g, command %v, camera %v", d.name, scale, b, camera.UnclippedBounds)
			}
		}
	}
}

func TestPairShowsMachineAndCodeAfterScrolling(t *testing.T) {
	const host = "render-farm-controller-eu-west-1.internal"
	lens := newLens("")
	r := openWith(t, aSmallPhone, lens.hooks(), func(b *phonetest.Backend) {
		b.OnPair = func(ctx context.Context, _, _ string, step func(phone.PairStep)) (phone.Paired, error) {
			step(phone.PairStep{Machine: host, Check: "482913"})
			<-ctx.Done()
			return phone.Paired{}, ctx.Err()
		}
	})
	r.tap("More")
	r.tap("Add a machine")
	r.SetPreferences(ui.Preferences{TextScale: 2})
	r.settle()
	r.Scroll(ui.Point{X: 160, Y: 289}, 0, 192)
	r.settle()
	aim, ok := r.AccessNamed("Aim here")
	if !ok || aim.Bounds.H < 120 || aim.Bounds.H != aim.UnclippedBounds.H {
		t.Fatalf("The scan target is at %v", aim.Bounds)
	}
	lens.code.Set("tuios://pair?test")
	r.waits("482 913")
	r.settle()
	title, ok := r.AccessByRole(ui.RoleHeading, "Add a machine")
	if !ok || title.Bounds.H <= 0 {
		t.Fatal("No pairing title")
	}
	top := title.Bounds
	cancel := r.starts("Cancel").Bounds
	y := top.Y + top.H
	for _, name := range []string{host, "482 913"} {
		info, ok := r.AccessNamed(name)
		b := info.UnclippedBounds
		if !ok || b.H <= 0 || b.Y < y || b.Y+b.H > cancel.Y-8 || info.Bounds.H < b.H-0.5 {
			t.Errorf("%q at %v must fit between %g and Cancel at %v", name, b, y, cancel)
		}
		y = b.Y + b.H
	}
	overTabs(t, r, "Cancel", aSmallPhone.h)
	r.tap("Cancel")
	r.settle()
	if lens.on != 1 || len(r.called("pair")) != 1 {
		t.Errorf("Cancel left %d cameras and %d requests", lens.on, len(r.called("pair")))
	}
}
