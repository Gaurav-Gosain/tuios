// Command tml-runner runs the document that tuios tml build adds to it.
package main

import (
	"fmt"
	"io"
	"os"
	"runtime"
	"slices"

	"github.com/Gaurav-Gosain/tuios/internal/tmlapp"
	"github.com/Gaurav-Gosain/tuios/internal/tmlpack"
	"tuios.dev/tml"
	"tuios.dev/ui/cli"
)

func main() {
	path, src, err := design()
	if err != nil {
		fmt.Fprintln(os.Stderr, tmlpack.Marker+runtime.GOOS+"/"+runtime.GOARCH+".", err)
		os.Exit(2)
	}
	if slices.Equal(os.Args[1:], []string{"--commands"}) {
		if err := listCommands(os.Stdout, src); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
		return
	}
	os.Exit(cli.RunApp(path, src, os.Args[1:], cli.Std()))
}

func design() (string, []byte, error) {
	path, err := os.Executable()
	if err != nil {
		return "", nil, err
	}
	src, err := tmlpack.ReadFile(path)
	return path, src, err
}

func listCommands(out io.Writer, src []byte) error {
	lim := tml.PersonLimits()
	doc, err := tml.Parse(src, &tml.ParseOptions{Limits: &lim})
	if err != nil {
		return err
	}
	return tmlapp.Commands(out, doc)
}
