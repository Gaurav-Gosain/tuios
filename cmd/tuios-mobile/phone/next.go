package phone

func (a *App) nextNeed(cur Route) *Row {
	b := BuildInbox(a.snap.Machines, "")
	var rows []Row
	if b.Decision != nil {
		rows = append(rows, *b.Decision)
	}
	rows = append(rows, b.Waiting...)
	rows = append(rows, b.Failed...)
	var panes []Row
	at := -1
	for _, r := range rows {
		if r.Window() == "" {
			continue
		}
		k := Route{Machine: r.Machine, Session: r.Session(), Window: r.Window()}.key()
		if k == cur.key() {
			at = len(panes)
			continue
		}
		if !hasPane(panes, k) {
			panes = append(panes, r)
		}
	}
	if len(panes) == 0 {
		return nil
	}
	if at < 0 || at >= len(panes) {
		return &panes[0]
	}
	return &panes[at]
}

func hasPane(rows []Row, key string) bool {
	for _, r := range rows {
		if (Route{Machine: r.Machine, Session: r.Session(), Window: r.Window()}).key() == key {
			return true
		}
	}
	return false
}
