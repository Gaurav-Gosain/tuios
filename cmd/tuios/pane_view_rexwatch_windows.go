package main

import "github.com/Gaurav-Gosain/tuios/internal/errfmt"

func (v *paneView) rexViewPath() string { return "" }

func (v *paneView) watchRexClose(func()) {}

func (v *paneView) dropRexView() {}

func runRexWatch() error {
	return errfmt.Errorf("pane-view --rex-watch runs on Linux, macOS and BSD only")
}

func runRexDetach(string) error {
	return errfmt.Errorf("pane-view --rex-detach runs on Linux, macOS and BSD only")
}
