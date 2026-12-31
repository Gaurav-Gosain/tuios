// Package cli is kit, a command line for shell scripts on the tuios.dev/ui
// component kit. Each verb asks one thing or shows one thing: confirm,
// choose, table, spin and chart. The answer goes to standard output and the
// exit status says yes, no or cancel. The frame draws on the terminal, so
// standard input and standard output stay free for data.
//
// The standalone kit binary and tuios kit both call Main.
package cli

import (
	"fmt"
	"io"
	"os"
	"strings"
)

// Exit statuses.
const (
	// OK is a yes or an answer.
	OK = 0
	// No is a no, or no row chosen.
	No = 1
	// Usage is a command line kit cannot read.
	Usage = 2
	// Cancel is esc or ctrl+c, as a shell reports an interrupt.
	Cancel = 130
)

// IO is where a verb reads data and writes its answer and its errors.
type IO struct {
	In       io.Reader
	Out, Err io.Writer
	// Builder lets the editor make a finished app. Nil hides that button.
	Builder Builder
	prog    string
}

// Std is the process's standard input, output and error.
func Std() IO { return IO{In: os.Stdin, Out: os.Stdout, Err: os.Stderr} }

type verb struct {
	name, short string
	run         func(args []string, io IO) int
}

var verbs []verb

func init() {
	verbs = []verb{
		{"confirm", "Ask a yes or no question", runConfirm},
		{"choose", "Choose one or more items from a list", runChoose},
		{"filter", "Type to find a line, then choose it", runFilter},
		{"input", "Ask for one line of text", runInput},
		{"write", "Ask for text on several lines", runWrite},
		{"table", "Show a table from CSV, TSV or JSON and choose a row", runTable},
		{"spin", "Show a spinner while a command runs", runSpin},
		{"chart", "Draw a chart from numbers", runChart},
		{"run", "Run a TML file as an app", runRun},
		{"edit", "Build an app by dragging parts onto a page", runEdit},
	}
}

// Main runs kit with args, the words after the program name, and returns
// the exit status. name is how the help text calls the program, such as
// "kit" or "tuios kit".
func Main(name string, args []string, io IO) int {
	io.prog = name
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		if len(args) > 1 && args[1] != "help" && args[1] != "--help" && args[1] != "-h" {
			return Main(name, []string{args[1], "--help"}, io)
		}
		usage(name, io.Out)
		if len(args) == 0 {
			return Usage
		}
		return OK
	}
	for _, v := range verbs {
		if v.name == args[0] {
			return v.run(args[1:], io)
		}
	}
	fmt.Fprintf(io.Err, "%s: %q is not a command. Run %s --help to see the commands.\n", name, args[0], name)
	return Usage
}

func usage(name string, w io.Writer) {
	var b strings.Builder
	fmt.Fprintf(&b, "Ask questions and show data in a terminal, from a shell script.\n\n")
	fmt.Fprintf(&b, "Usage:\n  %s COMMAND [FLAGS] [ARGS]\n\nCommands:\n", name)
	for _, v := range verbs {
		fmt.Fprintf(&b, "  %-9s %s\n", v.name, v.short)
	}
	fmt.Fprintf(&b, "\nThe answer goes to standard output. The exit status is 0 for yes or an\n")
	fmt.Fprintf(&b, "answer, 1 for no, 2 for a bad command line and 130 for esc or ctrl+c.\n")
	fmt.Fprintf(&b, "Set KIT_ACCENT to a color such as #e0af68 to change the accent.\n\n")
	fmt.Fprintf(&b, "Examples:\n")
	fmt.Fprintf(&b, "  %s confirm 'Deploy to production?' && make deploy\n", name)
	fmt.Fprintf(&b, "  git branch --format='%%(refname:short)' | %s choose | xargs git switch\n", name)
	fmt.Fprintf(&b, "  %s spin --title 'Running tests' -- go test ./...\n", name)
	fmt.Fprintf(&b, "\nRun %s COMMAND --help for the flags of a command.\n", name)
	_, _ = io.WriteString(w, b.String())
}

func (sio IO) answer(value string) int {
	_, err := fmt.Fprintln(sio.Out, value)
	return sio.writeStatus(err)
}

func (sio IO) writeStatus(err error) int {
	if err != nil {
		fmt.Fprintf(sio.Err, "Kit cannot write the answer (%v). Check the output file and try again.\n", err)
		return No
	}
	return OK
}
