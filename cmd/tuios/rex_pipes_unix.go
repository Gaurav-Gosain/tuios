//go:build unix

package main

import "syscall"

func protectRexPipes(i, o int) {
	syscall.CloseOnExec(i)
	syscall.CloseOnExec(o)
}
