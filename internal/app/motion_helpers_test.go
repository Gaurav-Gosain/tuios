package app

import "time"

func motionEvery(m *OS) time.Duration {
	var every time.Duration
	for i := range effects {
		d, ok := m.effectEvery(i)
		if !ok || !m.effectLive(i) {
			continue
		}
		if every == 0 || d < every {
			every = d
		}
	}
	return every
}

func effectIndex(name string) int {
	for i := range effects {
		if effects[i].name == name {
			return i
		}
	}
	panic("no effect named " + name)
}

func dueNow(m *OS) {
	for i := range m.motion.due {
		if !m.motion.due[i].IsZero() {
			m.motion.due[i] = time.Now()
		}
	}
}
