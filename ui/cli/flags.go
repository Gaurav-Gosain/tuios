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
	fs.accent = fs.String("accent", "", "the accent color, such as #e0af68 (default: KIT_ACCENT, else blue)")
	fs.Usage = func() {
		var b strings.Builder
		fmt.Fprintf(&b, "%s\n\nUsage:\n  %s %s\n\nFlags:\n", about, io.prog, use)
		fs.SetOutput(&b)
		fs.PrintDefaults()
		fs.SetOutput(io.Err)
		fmt.Fprint(io.Out, b.String())
	}
	return fs
}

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

func (fs *flags) parseFiles(args []string) (files []string, code int, ok bool) {
	for {
		if code, ok = fs.parse(args); !ok || fs.NArg() == 0 {
			return files, code, ok
		}
		files, args = append(files, fs.Arg(0)), fs.Args()[1:]
	}
}

func (fs *flags) open(h int) (*term.Host, int, bool) {
	host, err := term.Open(term.Options{Height: h, Theme: themer(*fs.accent), Mouse: true})
	if err != nil {
		fmt.Fprintf(fs.io.Err, "%s %s: %v\n", fs.io.prog, fs.Name(), err)
		return nil, Usage, false
	}
	return host, 0, true
}
