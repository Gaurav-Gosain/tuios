//go:build !unix

package main

import "os"

func readFont(path string) ([]byte, error) { return os.ReadFile(path) }
