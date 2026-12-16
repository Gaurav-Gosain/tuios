package app

import "github.com/Gaurav-Gosain/tuios/internal/pastequote"

type pasteDialect = pastequote.Dialect

const (
	dialectPOSIX   = pastequote.POSIX
	dialectUnknown = pastequote.Unknown
	dialectFish    = pastequote.Fish
	dialectNu      = pastequote.Nu
	dialectDoubled = pastequote.Doubled
	dialectCmd     = pastequote.Cmd
	dialectCsh     = pastequote.Csh
)

func pasteDialectOf(program string) pasteDialect { return pastequote.DialectOf(program) }

func quoteDropPath(d pasteDialect, path string) (text, refusal string) {
	return pastequote.Path(d, path)
}

func pastePathText(path string) string { return pastequote.Text(path) }
