//go:build !linux

package session

func installDirectSend(*connState, *ptySubscriber) {}

func detachDirectSend(*ptySubscriber) {}
