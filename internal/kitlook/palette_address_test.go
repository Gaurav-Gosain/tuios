package kitlook_test

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/kitlook"
	"github.com/Gaurav-Gosain/tuios/internal/theme"
	"tuios.dev/ui/token"
)

func TestReviewPaletteAddress(t *testing.T) {
	if err := theme.Initialize("nord"); err != nil {
		t.Fatal(err)
	}
	p := theme.UI()
	p.Depth = chromekit.DepthTrueColor
	kitlook.Theme(&p)
	p.Depth = chromekit.Depth16
	if got := kitlook.Theme(&p).Depth(); got != token.Color16 {
		t.Fatalf("got depth %v want %v", got, token.Color16)
	}
}
