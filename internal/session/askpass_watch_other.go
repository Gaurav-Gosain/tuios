//go:build !unix

package session

func askpassWatch(int, <-chan struct{}) <-chan struct{} { return make(chan struct{}) }
