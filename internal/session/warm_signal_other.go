//go:build windows || js

package session

func hangUpWarm(int) {}

func signalWinch(int) {}
