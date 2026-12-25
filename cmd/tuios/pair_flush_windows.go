package main

import (
	"os"

	"golang.org/x/sys/windows"
)

func dropTypedInput(f *os.File) error {
	return windows.FlushConsoleInputBuffer(windows.Handle(f.Fd()))
}
