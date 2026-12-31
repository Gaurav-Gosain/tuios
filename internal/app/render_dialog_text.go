package app

import (
	"image/color"

	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/overlay"
	"tuios.dev/cellstr"
)

func dialogTitleLine(text string, limit, width int, ink, bg color.Color) string {
	return chromekit.Fill(overlay.PlainText(bg, " ")+
		overlay.BoldText(bg, ink, true, overlay.Truncate(text, limit)), width, bg)
}

func dialogBodyLine(text string, width int, ink, bg color.Color) string {
	return chromekit.Fill(overlay.PlainText(bg, " ")+
		overlay.Text(bg, ink, overlay.Truncate(text, max(width-1, 1))), width, bg)
}

func fieldTail(buf string, width int) string {
	return cellstr.CutLeft(buf, width, "")
}
