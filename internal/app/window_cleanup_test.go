package app

import "testing"

func closeWindowsAtEnd(t testing.TB, m *OS) {
	t.Helper()
	t.Cleanup(func() {
		for _, w := range m.Windows {
			w.Close()
		}
	})
}
