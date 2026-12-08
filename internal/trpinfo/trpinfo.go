// Package trpinfo holds the files of the TRP server of tuios, under the
// state directory: the server key, the resume token key, and the record of
// the server that runs. The daemon reads the record to give the pin of the
// server to a host link, for the first contact of a client.
package trpinfo

import (
	"crypto/rand"
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/adrg/xdg"

	"github.com/Gaurav-Gosain/tuios/internal/atomicfile"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
)

// Info is the record of a TRP server that runs.
type Info struct {
	// Pin is the pin of the server key, as transport.Pin.String gives it.
	Pin string `json:"pin"`
	// Node is the node id of the server key, as transport.NodeID.String
	// gives it.
	Node string `json:"node,omitempty"`
	// Addr is the address the server listens on, as the listener gives it.
	Addr string `json:"addr"`
	// Port is the port of Addr.
	Port int `json:"port"`
	// PID is the process of the server.
	PID int `json:"pid"`
}

// Dir is the directory of the TRP files.
func Dir() string {
	return filepath.Join(xdg.StateHome, "tuios", "trp")
}

const infoName = "server.json"

// WriteInfo records the server that runs.
func WriteInfo(in Info) error {
	data, err := jsonx.Marshal(in)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(Dir(), 0o700); err != nil {
		return err
	}
	return atomicfile.WritePrivate(filepath.Join(Dir(), infoName), data, false)
}

// RelayInfo is the record of a relay that runs (tuios relay).
type RelayInfo struct {
	// URL is the public URL of the relay, in its normal form.
	URL string `json:"url"`
	// Pin is the pin of the relay's TLS key, for a self-signed key.
	Pin string `json:"pin"`
	// Addr is the address the relay listens on.
	Addr string `json:"addr"`
	// Port is the port of Addr.
	Port int `json:"port"`
	// PID is the process of the relay.
	PID int `json:"pid"`
}

const relayInfoName = "relay.json"

// WriteRelayInfo records the relay that runs.
func WriteRelayInfo(in RelayInfo) error {
	data, err := jsonx.Marshal(in)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(Dir(), 0o700); err != nil {
		return err
	}
	return atomicfile.WritePrivate(filepath.Join(Dir(), relayInfoName), data, false)
}

// RemoveRelayInfo removes the record of the relay, when it stops.
func RemoveRelayInfo() {
	_ = os.Remove(filepath.Join(Dir(), relayInfoName))
}

// RemoveInfo removes the record, when the server stops.
func RemoveInfo() {
	_ = os.Remove(filepath.Join(Dir(), infoName))
}

// ErrNotRunning reports that no TRP server runs here.
var ErrNotRunning = errors.New("no TRP server runs on this machine. Start one with 'tuios server --listen :PORT'")

// ReadInfo reads the record of the server that runs.
func ReadInfo() (Info, error) {
	var in Info
	data, err := os.ReadFile(filepath.Join(Dir(), infoName))
	if errors.Is(err, fs.ErrNotExist) {
		return in, ErrNotRunning
	}
	if err != nil {
		return in, err
	}
	if err := jsonx.Unmarshal(data, &in); err != nil {
		return in, err
	}
	if !processAlive(in.PID) {
		return in, ErrNotRunning
	}
	return in, nil
}

// Secret reads the n random bytes kept in the file name, and makes them on
// the first use. Only the owner can read the file.
func Secret(name string, n int) ([]byte, error) {
	path := filepath.Join(Dir(), name)
	data, err := os.ReadFile(path)
	if err == nil && len(data) == n {
		return data, nil
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	data = make([]byte, n)
	if _, err := rand.Read(data); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(Dir(), 0o700); err != nil {
		return nil, err
	}
	if err := atomicfile.WritePrivate(path, data, true); err != nil {
		return nil, err
	}
	return data, nil
}
