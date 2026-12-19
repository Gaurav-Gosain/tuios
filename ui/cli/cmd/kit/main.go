// Command kit asks questions and shows data in a terminal, for shell
// scripts: confirm, choose, table, spin and chart. Run kit --help.
package main

import (
	"os"

	"tuios.dev/ui/cli"
)

func main() { os.Exit(cli.Main("kit", os.Args[1:], cli.Std())) }
