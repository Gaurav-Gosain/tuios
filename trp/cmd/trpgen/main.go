// Command trpgen generates a Go codec for the messages of a proto3 file. The
// codec reads and writes the protobuf wire format with no reflection and,
// on a reused message, no allocation.
//
// Usage:
//
//	trpgen -o msg/tuios.trp.go proto/tuios.proto
//
// trpgen reads a subset of proto3: messages, enums, scalar, string, bytes,
// enum and message fields, repeated fields and reserved numbers. It refuses
// oneof, map, optional, nested declarations, imports, field options and
// recursive messages, and names the line.
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
)

func main() {
	out := flag.String("o", "", "write the Go file to this path (default: standard output)")
	flag.Parse()
	if flag.NArg() != 1 {
		fmt.Fprintln(os.Stderr, "usage: trpgen [-o file.go] file.proto")
		os.Exit(2)
	}
	if err := run(flag.Arg(0), *out); err != nil {
		fmt.Fprintln(os.Stderr, "trpgen:", err)
		os.Exit(1)
	}
}

func run(in, out string) error {
	src, err := os.ReadFile(in)
	if err != nil {
		return err
	}
	f, err := parse(string(src))
	if err != nil {
		return fmt.Errorf("%s: %w", in, err)
	}
	code, err := generate(f, filepath.ToSlash(filepath.Base(in)))
	if err != nil {
		return err
	}
	if out == "" {
		_, err = os.Stdout.Write(code)
		return err
	}
	return os.WriteFile(out, code, 0o644) //nolint:gosec // generated Go source is a public file of the repository
}
