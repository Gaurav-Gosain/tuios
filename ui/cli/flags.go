package cli

import (
	"errors"
	"flag"
	"fmt"
	"strings"

	"tuios.dev/ui/cli/term"
)

type flags struct {
	*flag.FlagSet
	use, about string
	accent     *string
	io         IO
}

func newFlags(name, use, about string, io IO) *flags {
	fs := &flags{FlagSet: flag.NewFlagSet(name, flag.ContinueOnError), use: use, about: about, io: io}
	fs.SetOutput(io.Err)
	fs.accent = fs.String("accent", "", "the accent colour, such as #e0af68 (default: KIT_ACCENT, else blue)")
	fs.Usage = func() {
		var b strings.Builder
		fmt.Fprintf(&b, "%s\n\nUsage:\n  kit %s\n\nFlags:\n", about, use)
		fs.SetOutput(&b)
		fs.PrintDefaults()
		fs.SetOutput(io.Err)
		fmt.Fprint(io.Out, b.String())
	}
	return fs
}

// parse reads args. It reports false with the exit status when the command
// must stop: after --help, or on a flag it cannot read.
func (fs *flags) parse(args []string) (int, bool) {
	err := fs.Parse(args)
	switch {
	case errors.Is(err, flag.ErrHelp):
		return OK, false
	case err != nil:
		return Usage, false
	}
	return 0, true
}

// open takes the terminal for an inline frame of h rows.
func (fs *flags) open(h int) (*term.Host, int, bool) {
	host, err := term.Open(term.Options{Height: h, Theme: themer(*fs.accent), Mouse: true})
	if err != nil {
		fmt.Fprintf(fs.io.Err, "kit %s: %v\n", fs.Name(), err)
		return nil, Usage, false
	}
	return host, 0, true
}
