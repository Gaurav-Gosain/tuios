package service

import (
	"os"
	"strconv"
	"strings"

	"github.com/Gaurav-Gosain/tuios/internal/childproc"
	"github.com/Gaurav-Gosain/tuios/internal/logingroups"
)

// GroupsMissing names the groups the caller has that the user's service
// manager lacks. A daemon the service starts gets the manager's groups, which
// are those of the login that started the manager, at boot with linger or at
// the first login. It returns nil when it cannot tell.
func GroupsMissing() []string {
	unit := "user@" + strconv.Itoa(os.Getuid()) + ".service"
	out, err := childproc.Command("systemctl", "show", "--property=MainPID", "--value", unit).Output()
	if err != nil {
		return nil
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(out)))
	if err != nil || pid <= 0 {
		return nil
	}
	return logingroups.MissingFrom(pid)
}
