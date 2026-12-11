package federation

// Disconnect closes the link to host and keeps it closed until Connect. The
// host stays in the table, so its windows, mail and listings still name it,
// but nothing dials it. ok is false for a name that is not in the table.
func (m *Manager) Disconnect(host string) bool {
	if _, err := m.Table().Lookup(host); err != nil {
		return false
	}
	m.mu.Lock()
	if m.off == nil {
		m.off = map[string]bool{}
	}
	m.off[host] = true
	s := m.links[host]
	delete(m.links, host)
	m.mu.Unlock()
	if s != nil {
		s.stop()
		s.link.mu.Lock()
		down := s.link.tearDown
		s.link.mu.Unlock()
		if down != nil {
			down()
		}
		<-s.done
	}
	if m.opts.OnStatus != nil {
		m.opts.OnStatus(host, StatusDisconnected)
	}
	return true
}

// Connect lets the manager dial host again after Disconnect. ok is false for a
// name that is not in the table.
func (m *Manager) Connect(host string) bool {
	h, err := m.Table().Lookup(host)
	if err != nil {
		return false
	}
	m.mu.Lock()
	delete(m.off, host)
	if m.started && !m.stopped && m.links[host] == nil {
		m.startLink(h)
	}
	m.mu.Unlock()
	return true
}

// SetDisconnected marks hosts as disconnected before Start, so a daemon that
// restarts does not dial a host the person disconnected.
func (m *Manager) SetDisconnected(hosts []string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.off == nil {
		m.off = map[string]bool{}
	}
	for _, h := range hosts {
		m.off[h] = true
	}
}

// Disconnected reports whether host is disconnected with Disconnect.
func (m *Manager) Disconnected(host string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.off[host]
}

func (m *Manager) unlinkedReport(name string) HostReport {
	if m.Disconnected(name) {
		r := HostReport{Host: name, Status: StatusDisconnected, Reason: "The link is closed until you connect " + name + " again."}
		if h, err := m.Table().Lookup(name); err == nil {
			r.Addr = h.Addr
		}
		return r
	}
	return HostReport{Host: name, Status: StatusConnecting, Reason: "The link is not started."}
}

func (m *Manager) unlinkedError(name string) error {
	r := m.unlinkedReport(name)
	return &UnreachableError{Host: name, Status: r.Status, Reason: r.Reason}
}
