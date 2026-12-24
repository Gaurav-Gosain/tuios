package phone

// tailscaleWay is the way to add a machine by a sign-in with Tailscale: its
// name, a line about it, and what opens it. It is not ok on a device without
// it.
func (a *App) tailscaleWay() (name, line string, open func(), ok bool) { return "", "", nil, false }
