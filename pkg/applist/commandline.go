package applist

import (
	"runtime"
	"strings"

	"github.com/Gaurav-Gosain/tuios/internal/pastequote"
)

// CommandLine is e written the way the user would have typed it, for a launcher
// that puts the command on a shell's prompt instead of running it. It is "" when
// no quotes keep the words of e whole in every shell.
//
// The bare name is preferred over the listed path because it is shorter, it is
// what the user recognises, and it resolves to the same file: Scan applies the
// shell's own rule, so the name that won here is the name the shell wins with.
// A name a shell would re-read (a space, a quote, a glob character) is not worth
// guessing at, so those fall back to the quoted absolute path.
//
// An entry carrying an Exec has no such short form. There is no name a shell
// would resolve to that argv, so the line is the argv itself, quoted element by
// element so the shell re-reads exactly the words the entry asked for.
func (e Entry) CommandLine() string {
	words := e.Exec
	if len(words) == 0 {
		words = []string{e.Path}
		if text, _ := quoteWord(e.Name); text == e.Name && !strings.HasPrefix(e.Name, "-") {
			return e.Name
		}
	}
	quoted := make([]string, len(words))
	for i, word := range words {
		text, why := quoteWord(word)
		if why != "" {
			return ""
		}
		quoted[i] = text
	}
	return strings.Join(quoted, " ")
}

func quoteWord(word string) (text, why string) {
	return pastequote.Word(pastequote.DialectFor(runtime.GOOS, ""), word)
}
