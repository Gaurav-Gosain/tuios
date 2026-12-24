package phone

// paneKeys and tightTyping stand for the key bar until it is on MyGo 1.0. No
// release has them.
func (a *App) paneKeys(func() (Route, bool)) {}

func (a *App) tightTyping() bool { return false }
