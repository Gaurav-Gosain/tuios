package main

import (
	"errors"
	"os"
	"path/filepath"

	"github.com/Gaurav-Gosain/mygo/v2"

	"github.com/Gaurav-Gosain/tuios/internal/dial"
)

const deviceKeyName = "device-key"

type secretStore interface {
	Get(name string) ([]byte, error)
	Set(name string, value []byte, options ...mygo.SecretOptions) error
}

type secretKey struct {
	store secretStore
	file  dial.KeyFile
}

func (k secretKey) Load() ([]byte, error) {
	data, err := k.store.Get(deviceKeyName)
	if errors.Is(err, mygo.ErrSecretNotFound) {
		if data, err = k.file.Load(); err == nil {
			err = k.Save(data)
		}
	}
	if err != nil {
		return nil, err
	}
	if err := os.Remove(string(k.file)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	return data, nil
}

func (k secretKey) Save(pem []byte) error {
	return k.store.Set(deviceKeyName, pem, mygo.SecretOptions{ThisDeviceOnly: true})
}

func deviceKey(goos, dir string, secrets secretStore) dial.KeyStore {
	file := dial.KeyFile(filepath.Join(dir, "id_ed25519"))
	if goos == "ios" {
		return secretKey{store: secrets, file: file}
	}
	return file
}
