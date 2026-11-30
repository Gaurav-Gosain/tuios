//go:build unix

package main

import (
	"os"
	"syscall"
)

func run(bin string, args []string) error {
	return syscall.Exec(bin, args, os.Environ())
}
