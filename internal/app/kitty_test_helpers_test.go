package app

import "testing"

func newTestKitty(t testing.TB, opts KittyPassthroughOptions) *KittyPassthrough {
	t.Helper()
	kp := NewKittyPassthroughWithOptions(opts)
	t.Cleanup(kp.stopAsyncWriter)
	return kp
}
