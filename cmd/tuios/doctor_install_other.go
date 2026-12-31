//go:build !darwin

package main

import "io"

func checkPlatformInstall(io.Writer, string, bool) {}
