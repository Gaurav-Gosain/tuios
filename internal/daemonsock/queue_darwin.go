package daemonsock

func queueMayBeFull(path string, locked bool) bool { return darwinQueueMayBeFull(path, locked) }
