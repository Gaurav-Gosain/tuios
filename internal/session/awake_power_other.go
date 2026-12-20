//go:build !linux && !darwin

package session

func awakePowerSource() string { return "" }

func watchPowerSource(chan string) func() { return func() {} }
