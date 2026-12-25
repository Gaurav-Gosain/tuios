package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
)

const testFolder = "tuios-test"

func takeOver(dir string) error {
	from := filepath.Join(filepath.Dir(dir), testFolder)
	if from == dir || !hasMachines(from, false) || hasMachines(dir, true) {
		return nil
	}
	if _, err := os.Lstat(dir); err == nil {
		aside := dir + ".before"
		for i := 2; ; i++ {
			if _, err := os.Lstat(aside); errors.Is(err, fs.ErrNotExist) {
				break
			}
			aside = fmt.Sprintf("%s.before%d", dir, i)
		}
		if err := os.Rename(dir, aside); err != nil {
			return err
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err := os.Rename(from, dir); err != nil {
		return err
	}
	log.Printf("the folder of the test app is the folder of this app now")
	return nil
}

func hasMachines(dir string, unsure bool) bool {
	data, err := os.ReadFile(filepath.Join(dir, "machines.json"))
	if errors.Is(err, fs.ErrNotExist) || err == nil && len(bytes.TrimSpace(data)) == 0 {
		return false
	}
	var list []json.RawMessage
	if err != nil || json.Unmarshal(data, &list) != nil {
		return unsure
	}
	return len(list) > 0
}
