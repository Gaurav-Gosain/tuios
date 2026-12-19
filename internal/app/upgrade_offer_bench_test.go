package app

import "testing"

// BenchmarkDockUpgradeDot draws the dock without and with the quiet upgrade
// dot, the only part of the offer that draws on every frame.
func BenchmarkDockUpgradeDot(b *testing.B) {
	for _, tc := range []struct {
		name string
		dot  bool
	}{{"off", false}, {"dot", true}} {
		b.Run(tc.name, func(b *testing.B) {
			m := dockCrowdedOS(b, 120, 4, 4)
			if tc.dot {
				m.restartLater = true
				m.upgradeOffer.kind = offerUpgrade
			}
			if m.upgradeOfferDot() != tc.dot {
				b.Fatalf("upgradeOfferDot() = %v, want %v", !tc.dot, tc.dot)
			}
			b.ReportAllocs()
			for b.Loop() {
				_, _ = m.renderDockString()
			}
		})
	}
}
