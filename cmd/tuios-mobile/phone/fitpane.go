//go:build mygo0

package phone

import "time"

const (
	minFitCols = 20
	minFitRows = 6
	usedFor    = 10 * time.Second
)

func (a *App) fits(key string) bool {
	if on, ok := a.fitPane[key]; ok {
		return on
	}
	return a.Set.FitPanes
}

func (a *App) used() { a.usedAt = a.now() }

func (a *App) inUse() bool { return !a.usedAt.IsZero() && a.now().Sub(a.usedAt) < usedFor }

func fitTo(p Pane, ps *paneState) {
	switch {
	case ps.fitCols <= 0 || ps.fitRows <= 0:
	case ps.fitCols < minFitCols:
		p.Fit(0, 0)
	default:
		p.Fit(ps.fitCols, max(ps.fitRows, minFitRows))
	}
}

func (a *App) letHiddenGo() {
	for k, p := range a.panes {
		if !a.litPanes[k] && (a.move == nil || a.move.to.key() != k) {
			p.Fit(0, 0)
		}
	}
}
