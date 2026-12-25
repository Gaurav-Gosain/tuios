package session

import (
	"strings"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/loginenv"
)

func unsetEnv(names []string) bool {
	had := loginenv.Drop(config.UnsetEnvNames(names))
	if len(had) > 0 {
		logPrintf("[daemon] unset_env: removed %s from the environment. New panes, agents and hooks start without it.", strings.Join(had, ", "))
	}
	return len(had) > 0
}
