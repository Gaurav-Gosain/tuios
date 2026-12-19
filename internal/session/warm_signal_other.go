//go:build windows || js

package session

func hangUpWarm(int) {}

func signalTake(int, string) {}
