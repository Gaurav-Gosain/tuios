// Package tmlapp runs an embedded TML document.
package tmlapp

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"tuios.dev/tml"
	"tuios.dev/ui/cli"
)

func writeAnswer(out, diagnostic io.Writer, value json.RawMessage) int {
	if _, err := fmt.Fprintln(out, string(value)); err != nil {
		fmt.Fprintln(diagnostic, "Could not write the answer. Check the output file.", err)
		return 1
	}
	return 0
}

// Run sends the value from close(value) to onClose after restoring the terminal.
func Run(src []byte, onClose func(json.RawMessage)) int {
	flags := flag.NewFlagSet(os.Args[0], flag.ContinueOnError)
	list := flags.Bool("commands", false, "List the commands and exit")
	allow := flags.Bool("allow-commands", false, "Run the commands in this design")
	quiet := flags.Bool("no-commands", false, "Open the design with commands off")
	if err := flags.Parse(os.Args[1:]); err != nil {
		if err == flag.ErrHelp {
			return cli.OK
		}
		return cli.Usage
	}
	if flags.NArg() != 0 || (*quiet && *allow) {
		flags.Usage()
		return cli.Usage
	}
	limits := tml.PersonLimits()
	doc, _, err := tml.Check(src, &tml.ValidateOptions{Limits: &limits})
	if err != nil {
		fmt.Fprintf(os.Stderr, "Invalid design. Check the TML file and rebuild the app. %v\n", err)
		return cli.Usage
	}
	if *list {
		if err := Commands(os.Stdout, doc); err != nil {
			fmt.Fprintln(os.Stderr, "Could not write the command list. Check the output file.", err)
			return cli.Usage
		}
		return cli.OK
	}
	if !*allow && !*quiet && tml.HasCommands(doc) {
		_ = Commands(os.Stderr, doc)
		fmt.Fprintln(os.Stderr, "This design requests commands. Use --no-commands to preview it. Use --allow-commands only if you trust it.")
		return cli.Usage
	}

	return runEmbedded(src, *allow, onClose, cli.RunApp)
}

func runEmbedded(src []byte, allow bool, onClose func(json.RawMessage), run func(string, []byte, []string, cli.IO) int) int {
	path, err := os.Executable()
	if err != nil {
		fmt.Fprintln(os.Stderr, "Could not find this app. Check its path and start it again.", err)
		return cli.Usage
	}
	mode := "--no-commands"
	if allow {
		mode = "--allow-commands"
	}
	var answer bytes.Buffer
	status := run(path, src, []string{mode}, cli.IO{In: os.Stdin, Out: &answer, Err: os.Stderr})
	if status == cli.OK {
		onClose(bytes.TrimSpace(answer.Bytes()))
	}
	return status
}

// Commands lists the commands of doc. A run argument can depend on state or user input. Show its whole expression
// without evaluating it. Quote control characters to keep each entry on one line.
func Commands(w io.Writer, doc *tml.Node) error {
	var err error
	write := func(format string, args ...any) {
		if err == nil {
			_, err = fmt.Fprintf(w, format, args...)
		}
	}
	doc.Walk(func(n *tml.Node, _ string) bool {
		if n.Type == "data" {
			if name := n.AttrString("file"); name != "" {
				write("file %q\n", name)
			} else {
				write("data %q\n", n.AttrString("cmd"))
			}
		}
		for _, attr := range n.Attrs {
			if !strings.HasPrefix(attr.Name, "on-") {
				continue
			}
			actions, _ := tml.ParseActions(attr.Value.Text())
			for _, a := range actions {
				if a.Name == "run" {
					write("%s %q\n", attr.Name, strings.TrimSpace(a.Args[1].Source()))
				}
			}
		}
		return err == nil
	})
	return err
}
