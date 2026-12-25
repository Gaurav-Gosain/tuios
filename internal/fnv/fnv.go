// Package fnv provides fast deterministic 64-bit hash helpers for hot cache
// signatures.
package fnv

const (
	Offset64 uint64 = 1469598103934665603
	Prime64  uint64 = 1099511628211
)

// MixU folds a 64-bit unsigned integer into h.
func MixU(h, v uint64) uint64 {
	h = (h ^ v) * Prime64
	return h ^ (h >> 33)
}

// MixI folds an integer into h.
func MixI(h uint64, v int) uint64 {
	h = (h ^ uint64(v)) * Prime64
	return h ^ (h >> 33)
}

// MixB folds a boolean into h.
func MixB(h uint64, b bool) uint64 {
	if b {
		h = (h ^ 1) * Prime64
	} else {
		h = (h ^ 2) * Prime64
	}
	return h ^ (h >> 33)
}

// MixS folds a length-delimited string into h.
func MixS(h uint64, s string) uint64 {
	h = (h ^ uint64(len(s))) * Prime64
	if len(s) == 0 {
		return h ^ (h >> 33)
	}
	i := 0
	for ; i+8 <= len(s); i += 8 {
		v := uint64(s[i]) | uint64(s[i+1])<<8 | uint64(s[i+2])<<16 | uint64(s[i+3])<<24 |
			uint64(s[i+4])<<32 | uint64(s[i+5])<<40 | uint64(s[i+6])<<48 | uint64(s[i+7])<<56
		h = (h ^ v) * Prime64
	}
	if i < len(s) {
		var v uint64
		for shift := uint(0); i < len(s); i, shift = i+1, shift+8 {
			v |= uint64(s[i]) << shift
		}
		h = (h ^ v) * Prime64
	}
	return h ^ (h >> 33)
}
