//go:build !linux && !darwin && !windows

package session

const foregroundIsGroup = false

func readForegroundPGID(int) (int, bool) { return 0, false }

func freshForegroundPGID(int) (int, bool) { return 0, false }

func readProcessInfo(int) foregroundInfo { return foregroundInfo{} }

func foregroundGroup(int, int, int) func(yield func(foregroundInfo) bool) { return nil }

func readExe(int) string { return "" }
