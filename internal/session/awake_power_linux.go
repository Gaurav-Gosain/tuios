//go:build linux

package session

import (
	"os"
	"path/filepath"
	"strings"
)

func awakePowerSource() string {
	return powerSourceIn("/sys/class/power_supply")
}

func powerSourceIn(root string) string {
	entries, err := os.ReadDir(root)
	if err != nil {
		return ""
	}
	battery, mains := false, false
	for _, e := range entries {
		dir := filepath.Join(root, e.Name())
		switch readTrim(filepath.Join(dir, "type")) {
		case "Mains", "USB":
			if readTrim(filepath.Join(dir, "online")) == "1" {
				mains = true
			}
		case "Battery":
			if readTrim(filepath.Join(dir, "scope")) != "Device" {
				battery = true
			}
		}
	}
	switch {
	case mains:
		return "ac"
	case battery:
		return "battery"
	}
	return ""
}

func readTrim(path string) string {
	b, err := os.ReadFile(path) //nolint:gosec // a sysfs path built from a fixed root
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

func watchPowerSource(chan string) func() { return func() {} }
