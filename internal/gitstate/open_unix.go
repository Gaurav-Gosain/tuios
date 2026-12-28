//go:build unix

package gitstate

import "syscall"

const openNoWait = syscall.O_NONBLOCK
