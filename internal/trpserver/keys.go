package trpserver

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	tuiosession "github.com/Gaurav-Gosain/tuios/internal/session"
)

var errForcedCommand = errors.New("TRP serves only the command that tuios pair writes: tuios stdio-proxy --as NAME. Use SSH for this key, or pair it again with tuios pair")

func forcedCommandPeer(command string) (string, error) {
	if strings.ContainsFunc(command, func(r rune) bool {
		return r < 0x21 && r != ' ' || r > 0x7e || strings.ContainsRune("\"'`$;&|<>(){}[]*?!#~\\", r)
	}) {
		return "", errForcedCommand
	}
	args := strings.Split(command, " ")
	if len(args) < 3 || args[1] != "stdio-proxy" || !isTuiosBinary(args[0]) {
		return "", errForcedCommand
	}
	var peer string
	switch {
	case len(args) == 4 && args[2] == "--as":
		peer = args[3]
	case len(args) == 3 && strings.HasPrefix(args[2], "--as="):
		peer = strings.TrimPrefix(args[2], "--as=")
	default:
		return "", errForcedCommand
	}
	if tuiosession.ValidLinkPeerName(peer) != nil {
		return "", errForcedCommand
	}
	return peer, nil
}

func isTuiosBinary(path string) bool {
	switch filepath.Base(path) {
	case "tuios", "tuios.exe":
		return true
	}
	self, err := os.Executable()
	if err != nil {
		return false
	}
	a, errA := os.Stat(path)
	b, errB := os.Stat(self)
	return errA == nil && errB == nil && os.SameFile(a, b)
}

func checkForcedCommand(command string) error {
	_, err := forcedCommandPeer(command)
	return err
}
