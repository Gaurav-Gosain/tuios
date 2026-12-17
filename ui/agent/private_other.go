//go:build !unix

package agent

func private(string) error { return nil }
