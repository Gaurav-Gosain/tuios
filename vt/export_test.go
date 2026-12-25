package vt

func NewReferenceEmulatorForTest(w, h int) *Emulator {
	e := NewEmulator(w, h)
	e.refMode = true
	return e
}

func TakeRepliesForTest(e *Emulator) []byte {
	return e.pipe.take()
}
