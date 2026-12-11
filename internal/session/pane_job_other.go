//go:build !windows

package session

func holdChildrenInJob() *paneJob { return nil }
