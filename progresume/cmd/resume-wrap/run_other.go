//go:build !unix && !windows

package main

import "errors"

func run(string, []string) error {
	return errors.New("this system cannot start a command")
}
