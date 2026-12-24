//go:build !unix

package main

import (
	"github.com/Gaurav-Gosain/tuios/internal/daemonsock"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

func liveDaemonSockets() ([]string, error) {
	sock, err := session.GetSocketPath()
	if err != nil {
		return nil, err
	}
	if conn, err := daemonsock.Dial(sock); err == nil {
		_ = conn.Close()
		return []string{sock}, nil
	} else if !daemonsock.Absent(err) {
		return nil, err
	}
	return nil, nil
}
