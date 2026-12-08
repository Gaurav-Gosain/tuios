package app

import "github.com/Gaurav-Gosain/tuios/internal/multicopy"

// MultiCopyPane is one pane's share of a multi copy mode yank. See
// multicopy.Pane.
type MultiCopyPane = multicopy.Pane

// FormatMultiCopy renders the panes' selections as one block of text. See
// multicopy.Format.
func FormatMultiCopy(format string, panes []MultiCopyPane) string {
	return multicopy.Format(format, panes)
}

func multiCopyFormatExt(format string) string { return multicopy.Ext(format) }

func nextMultiCopyFormat(f string) string { return multicopy.Next(f) }
