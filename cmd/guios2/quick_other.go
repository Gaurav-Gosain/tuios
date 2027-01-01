//go:build !darwin

package main

//nolint:unused // The field of app needs the type on each system.
type quickTerm struct{}

func (a *app) wireQuickTerminal() {}
