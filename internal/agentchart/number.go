package agentchart

import (
	"math"
	"strconv"
	"strings"
	"unicode"

	"tuios.dev/tml/rows"
)

const (
	currencies = "$€£¥₹"
	unread     = "?"
)

func number(s string) (v float64, unit string, ok bool) {
	s = strings.Replace(strings.TrimSpace(s), "−", "-", 1)
	end := strings.LastIndexAny(s, "0123456789") + 1
	unit = strings.TrimSpace(s[end:])
	for _, r := range unit {
		if !unicode.IsLetter(r) && !strings.ContainsRune("%‰°/²³", r) {
			return 0, "", false
		}
	}
	if i := strings.IndexAny(s, currencies); i >= 0 {
		if unit != "" {
			return 0, "", false
		}
		for _, r := range s[i:] {
			unit = string(r)
			break
		}
	}
	v, ok = rows.Number(s[:end])
	return v, unit, ok && len(unit) <= 24
}

func (c *Chart) read(s string, first *string) (v float64, ok bool) {
	v, unit, ok := number(s)
	if v == 0 && unit == "" {
		return v, ok
	}
	if ok && *first == unread {
		*first = unit
		if c.Unit == "" {
			c.Unit = unit
		}
	}
	return v, ok && unit == *first && (unit == "" || unit == c.Unit)
}

// Write is a value of the chart as text, with its unit and at most two
// decimals.
func (c *Chart) Write(v float64) string {
	s, sign := "", ""
	if v < 0 {
		sign, v = "-", -v
	}
	if v >= 1e15 || v != 0 && v < 0.005 {
		s = strconv.FormatFloat(v, 'g', 3, 64)
	} else {
		s = strconv.FormatFloat(math.Round(v*100)/100, 'f', -1, 64)
		whole, _, _ := strings.Cut(s, ".")
		for i := len(whole) - 3; i > 0; i -= 3 {
			s = s[:i] + "," + s[i:]
		}
	}
	switch {
	case c.Unit == "":
	case strings.Contains(currencies, c.Unit):
		s = c.Unit + s
	case strings.Contains("%°‰", c.Unit):
		s += c.Unit
	default:
		s += " " + c.Unit
	}
	return sign + s
}
