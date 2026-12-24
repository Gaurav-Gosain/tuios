package config

import "sync"

var configEdit sync.Mutex

func holdConfig(string) (func(), error) {
	configEdit.Lock()
	return configEdit.Unlock, nil
}
