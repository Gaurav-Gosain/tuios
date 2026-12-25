package config

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

var unsetEnvNeeded = []string{"PATH", "HOME", "USER", "LOGNAME", "SHELL", "PWD", "TERM", "TMPDIR"}

// CheckUnsetEnvName says why a name in daemon.unset_env does nothing: it is not
// the name of a variable, or tuios and the programs in its panes need it.
func CheckUnsetEnvName(name string) error {
	switch {
	case name == "" || strings.ContainsAny(name, "= \t\r\n\x00"):
		return errors.New("is not the name of an environment variable. Write the name only, such as OPENAI_API_KEY")
	case slices.Contains(unsetEnvNeeded, name), strings.HasPrefix(name, "TUIOS_"), strings.HasPrefix(name, "XDG_"):
		return errors.New("is a variable that tuios needs. tuios keeps it")
	}
	return nil
}

// UnsetEnvNames returns the names of daemon.unset_env that tuios removes.
func UnsetEnvNames(names []string) []string {
	return slices.DeleteFunc(slices.Clone(names), func(name string) bool { return CheckUnsetEnvName(name) != nil })
}

func validateUnsetEnv(cfg *UserConfig, result *ValidationResult) {
	for _, name := range cfg.Daemon.UnsetEnv {
		if err := CheckUnsetEnvName(name); err != nil {
			result.Warnings = append(result.Warnings, ValidationError{Field: "daemon", Key: "unset_env", Message: fmt.Sprintf("%q %v", name, err)})
		}
	}
}
