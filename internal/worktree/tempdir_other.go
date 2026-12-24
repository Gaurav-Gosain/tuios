//go:build !unix

package worktree

import "os"

func processAlive(int) bool { return true }

func lockTemp(string) (*os.File, bool) { return nil, true }

func ownedByMe(string) bool { return true }
