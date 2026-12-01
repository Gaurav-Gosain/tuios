//go:build !unix

package main

import (
	"errors"
	"os"
)

func foregroundTerminal() (*os.File, bool) { return nil, false }

func readHidden(*os.File) ([]byte, error) { return nil, errors.ErrUnsupported }
