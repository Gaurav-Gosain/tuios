//go:build !linux && !darwin

package session

const usageSupported = false

func procUsage(roots map[int]paneProc) (map[int]paneProc, map[int]*procStat) { return roots, nil }
