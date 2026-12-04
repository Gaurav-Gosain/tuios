// Command trpconform runs the TRP conformance suite against an SDK adapter.
//
// Usage:
//
//	trpconform [-vectors dir] [-v] -- adapter-command [args...]
//	trpconform -adapter
//
// The first form starts the adapter command, sends it every test vector over
// its standard input and checks its answers on its standard output. It exits
// 1 when a check fails. The second form is the adapter of the Go codec in
// this module, so "trpconform -- trpconform -adapter" checks the Go codec.
// docs/protocol/TRP.md describes the adapter protocol.
package main

import (
	"flag"
	"fmt"
	"os"
	"os/exec"

	"tuios.dev/trp/conform"
)

func main() {
	adapter := flag.Bool("adapter", false, "serve the Go codec as an adapter on standard input and output")
	dir := flag.String("vectors", "testdata/vectors", "the folder that holds index.json")
	verbose := flag.Bool("v", false, "print every check, not only the failed ones")
	flag.Parse()
	if *adapter {
		if err := conform.ServeGo(os.Stdin, os.Stdout); err != nil {
			fmt.Fprintln(os.Stderr, "trpconform:", err)
			os.Exit(1)
		}
		return
	}
	if flag.NArg() == 0 {
		fmt.Fprintln(os.Stderr, "usage: trpconform [-vectors dir] [-v] -- adapter-command [args...]")
		os.Exit(2)
	}
	os.Exit(run(*dir, *verbose, flag.Args()))
}

func run(dir string, verbose bool, command []string) int {
	vectors, err := conform.Load(dir)
	if err != nil {
		fmt.Fprintln(os.Stderr, "trpconform: cannot read the vectors:", err)
		return 2
	}
	cmd := exec.Command(command[0], command[1:]...) //tuios:allow-exec the runner starts the SDK adapter the person names
	cmd.Stderr = os.Stderr
	stdin, err := cmd.StdinPipe()
	if err != nil {
		fmt.Fprintln(os.Stderr, "trpconform:", err)
		return 2
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		fmt.Fprintln(os.Stderr, "trpconform:", err)
		return 2
	}
	if err := cmd.Start(); err != nil {
		fmt.Fprintln(os.Stderr, "trpconform: cannot start the adapter:", err)
		return 2
	}
	rep, runErr := conform.Run(conform.NewConn(stdin, stdout), vectors)
	_ = stdin.Close()
	waitErr := cmd.Wait()
	if runErr != nil {
		fmt.Fprintln(os.Stderr, "trpconform: the link to the adapter failed:", runErr)
		return 2
	}
	failed := rep.Failed()
	for _, r := range rep.Results {
		if r.Failure != "" {
			fmt.Printf("FAIL %s %s: %s\n", r.Vector, r.Op, r.Failure)
		} else if verbose {
			fmt.Printf("ok   %s %s\n", r.Vector, r.Op)
		}
	}
	fmt.Printf("%s: %d checks, %d failed, %d skipped\n", rep.SDK, len(rep.Results), len(failed), rep.Skipped)
	if waitErr != nil {
		fmt.Fprintln(os.Stderr, "trpconform: the adapter exited with an error:", waitErr)
	}
	if len(failed) > 0 || waitErr != nil {
		return 1
	}
	return 0
}
