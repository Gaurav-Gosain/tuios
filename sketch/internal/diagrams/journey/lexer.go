package journey

import (
	"tuios.dev/sketch/internal/diagrams/common"
	"tuios.dev/sketch/internal/util"
)

// Token types.
const (
	T_END = iota
	T_EOF
	T_INVALID
	T_NEWLINE
	T_journey
	T_title
	T_acc_title
	T_acc_title_value
	T_acc_descr
	T_acc_descr_value
	T_acc_descr_multiline_value
	T_section
	T_taskName
	T_taskData
	T_colon
)

var TOKEN_NAMES = [...]string{
	"$end",
	"EOF",
	"INVALID",
	"NEWLINE",
	"journey",
	"title",
	"acc_title",
	"acc_title_value",
	"acc_descr",
	"acc_descr_value",
	"acc_descr_multiline_value",
	"section",
	"taskName",
	"taskData",
	":",
}

func textEnd(src string, from int, colon bool) int {
	n := len(src)
	e := from
	for ; e < n; e++ {
		c := src[e]
		if c == '#' || c == '\n' || c == ';' || (colon && c == ':') {
			break
		}
	}
	return e
}

func tokenize(src string) common.ScanTokens {
	n := len(src)
	out := common.ScanTokens{}
	p := 0

	emit := func(typ, e int) {
		out.Types = append(out.Types, typ)
		out.Texts = append(out.Texts, src[p:e])
		out.Starts = append(out.Starts, p)
		p = e
	}

	for {
		p = common.SkipTrivia(src, p)
		if p >= n {
			break
		}
		c := common.RuneAt(src, p)
		e := p + 1
		if c == 10 {
			for common.RuneAt(src, e) == 10 {
				e++
			}
			emit(T_NEWLINE, e)
			continue
		}
		if common.KeywordAt(src, p, "journey") && !util.IsWord(common.RuneAt(src, p+7)) {
			emit(T_journey, p+7)
			continue
		}
		if common.KeywordAt(src, p, "title") {
			e = p + 5
			for common.RuneAt(src, e) != 10 && util.IsSpace(common.RuneAt(src, e)) {
				e += common.SizeAt(src, e)
			}
			if e >= n || common.RuneAt(src, e) == 10 {
				p = e
				continue
			}
			if s := common.SpaceAt(src, p+5); s > 0 && common.RuneAt(src, p+5) != 13 {
				e = textEnd(src, p+5+s, false)
				if e > p+5+s {
					emit(T_title, e)
					continue
				}
			}
		}
		e = common.Accessibility(src, p, &out, T_acc_title)
		if e != p {
			p = e
			continue
		}
		if s := common.SpaceAt(src, p+7); common.KeywordAt(src, p, "section") && s > 0 {
			e = textEnd(src, p+7+s, true)
			if e > p+7+s {
				emit(T_section, e)
				continue
			}
		}
		if c == 58 {
			e = textEnd(src, p+1, false)
			if e > p+1 {
				emit(T_taskData, e)
			} else {
				emit(T_colon, p+1)
			}
		} else if c == 59 {
			emit(T_INVALID, p+1)
		} else {
			emit(T_taskName, textEnd(src, p+common.SizeAt(src, p), true))
		}
	}

	if len(out.Starts) == 0 || out.Starts[len(out.Starts)-1] < n {
		emit(T_EOF, n)
	}
	emit(T_END, n)
	return out
}
