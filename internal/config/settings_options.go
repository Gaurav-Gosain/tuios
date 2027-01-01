package config

//go:generate go run ./gensettings settings_options_gen.go

import (
	"strconv"
	"strings"
)

type optIntSpec struct {
	def, lo, hi int32
	zero        ZeroRule
}

type optEnumSpec struct {
	def      string
	accepted string
	keep     bool
}

func inPackedList(packed, v string) bool {
	for {
		i := strings.IndexByte(packed, 0)
		if i < 0 {
			return packed == v
		}
		if packed[:i] == v {
			return true
		}
		packed = packed[i+1:]
	}
}

//go:noinline
func applyOptEnum(dst *string, v string, spec *optEnumSpec) {
	if spec.keep && v == "" {
		return
	}
	if inPackedList(spec.accepted, v) {
		*dst = v
		return
	}
	*dst = spec.def
}

//go:noinline
func applyOptInt(dst *int, v int, spec *optIntSpec) {
	if v == 0 && spec.zero == ZeroIsDefault {
		v = int(spec.def)
	}
	if spec.hi > 0 {
		v = min(max(v, int(spec.lo)), int(spec.hi))
	}
	*dst = v
}

func (o Option) resolveInt(text string) int {
	n, err := strconv.Atoi(text)
	if err != nil || (n == 0 && o.Zero == ZeroIsDefault) {
		n, _ = strconv.Atoi(o.Default)
	}
	if o.Max > 0 {
		n = min(max(n, o.Min), o.Max)
	}
	return n
}
