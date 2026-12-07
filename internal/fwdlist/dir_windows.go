//go:build windows

package fwdlist

// Dir is "" on Windows: the forwards there are not listed.
func Dir() string { return "" }
